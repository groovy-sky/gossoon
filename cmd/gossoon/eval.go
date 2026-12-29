package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/inference"
)

const evalSystemPrompt = `You implement a Go package using only the Go standard library. You have no tools.
Reply with complete files; the harness saves them and runs go test and go vet.

For each file you change, write its path on its own line, then one code block
with the whole file, for example:

### stack.go
` + "```go\npackage stack\n```" + `

Send only the files you change, and keep any explanation outside the blocks to
at most one sentence. A file you send replaces the old one entirely, so never
leave parts out or write "unchanged", and send each file only once. Never send
go.mod or examples_test.go. Match the exact package name and exported signatures
from the task description and starter files.`

type evalConfig struct {
	ID          string         `json:"id"`
	Model       string         `json:"model"`
	ServerArgs  []string       `json:"server_args"`
	Profile     config.Profile `json:"profile"`
	MaxAttempts int            `json:"max_attempts"`
}

func (c evalConfig) validate() error {
	if strings.TrimSpace(c.ID) == "" {
		return errors.New("eval config: id is required")
	}
	if strings.TrimSpace(c.Model) == "" {
		return errors.New("eval config: model is required")
	}
	if c.MaxAttempts <= 0 {
		return fmt.Errorf("eval config: max_attempts must be positive, got %d", c.MaxAttempts)
	}
	if c.Profile.MaxOutputTokens <= 0 || c.Profile.ContextTokens <= 0 {
		return errors.New("eval config: profile max_output_tokens and context_tokens must be positive")
	}
	if c.Profile.TimeoutSeconds <= 0 {
		return errors.New("eval config: profile timeout_seconds must be positive")
	}
	return nil
}

type evalSampleResult struct {
	Config            string  `json:"config"`
	Task              string  `json:"task"`
	Sample            int     `json:"sample"`
	Seed              int     `json:"seed"`
	Attempts          int     `json:"attempts"`
	Compiled          bool    `json:"compiled"`
	VetClean          bool    `json:"vet_clean"`
	HiddenPassed      int     `json:"hidden_passed"`
	HiddenTotal       int     `json:"hidden_total"`
	OutputTokens      int     `json:"output_tokens"`
	Seconds           float64 `json:"seconds"`
	FinishReason      string  `json:"finish_reason"`
	ControllerRepairs int     `json:"controller_repairs"`
	ImageDigest       string  `json:"image_digest"`
	CPUModel          string  `json:"cpu_model"`
	Error             string  `json:"error,omitempty"`

	AttemptLog  []evalAttempt `json:"attempt_log"`
	FailedCases []string      `json:"failed_cases,omitempty"`
}

type evalAttempt struct {
	FinishReason   string `json:"finish_reason"`
	OutputTokens   int    `json:"output_tokens"`
	ExamplesPassed bool   `json:"examples_passed"`
	VetClean       bool   `json:"vet_clean"`
}

type evalCheckOutcome struct {
	Compiled bool
	Passed   int
	Total    int
	AllPass  bool
	Output   string
	Failed   []string
}

type evalVerifier interface {
	RunGoTestJSON(ctx context.Context, dir string) (evalCheckOutcome, error)
	RunGoVet(ctx context.Context, dir string) (bool, string, error)
}

func runEval(args []string) error {
	if len(args) > 0 && args[0] == "report" {
		return runEvalReport(args[1:], os.Stdout)
	}
	flags := flag.NewFlagSet("eval", flag.ContinueOnError)
	configPath := flags.String("config", "", "eval config JSON path")
	tasksFlag := flags.String("tasks", "", "comma-separated task IDs or 'all'")
	samples := flags.Int("samples", 1, "samples per task")
	endpoint := flags.String("endpoint", "http://127.0.0.1:8080", "model inference endpoint")
	verifierImage := flags.String("verifier-image", "", "verifier Docker image")
	tasksDir := flags.String("tasks-dir", "eval/tasks", "directory containing eval tasks")
	outPath := flags.String("out", "results/results.jsonl", "JSONL output path")
	seedBase := flags.Int("seed-base", 1, "starting seed for sample 1")
	imageDigest := flags.String("image-digest", "", "optional model image digest override")
	checkTimeout := flags.Int("check-timeout", 60, "per-check timeout in seconds")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*configPath) == "" {
		return errors.New("--config is required")
	}
	if strings.TrimSpace(*tasksFlag) == "" {
		return errors.New("--tasks is required")
	}
	if *samples <= 0 {
		return fmt.Errorf("--samples must be positive, got %d", *samples)
	}
	if strings.TrimSpace(*verifierImage) == "" {
		return errors.New("--verifier-image is required")
	}

	var cfg evalConfig
	if err := config.DecodeFile(*configPath, &cfg); err != nil {
		return fmt.Errorf("load eval config: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return err
	}

	taskIDs, err := resolveEvalTasks(*tasksDir, *tasksFlag)
	if err != nil {
		return err
	}

	goCacheDir, err := os.MkdirTemp("", "gossoon-eval-gocache-*")
	if err != nil {
		return fmt.Errorf("create go cache dir: %w", err)
	}
	defer os.RemoveAll(goCacheDir)

	digest := strings.TrimSpace(*imageDigest)
	if digest == "" {
		digest = detectModelImageDigest("model")
	}

	verifier := dockerEvalVerifier{
		image:      *verifierImage,
		goCacheDir: goCacheDir,
		timeout:    time.Duration(*checkTimeout) * time.Second,
	}
	client := inference.Client{
		Endpoint:     *endpoint,
		MaxInput:     256 << 10,
		MaxOutput:    256 << 10,
		SafetyTokens: 512,
	}

	return executeEval(context.Background(), evalRunOptions{
		cfg:         cfg,
		tasksDir:    *tasksDir,
		taskIDs:     taskIDs,
		samples:     *samples,
		seedBase:    *seedBase,
		outPath:     *outPath,
		imageDigest: digest,
		cpuModel:    detectCPUModel(),
		client:      client,
		verifier:    verifier,
	})
}

type evalRunOptions struct {
	cfg         evalConfig
	tasksDir    string
	taskIDs     []string
	samples     int
	seedBase    int
	outPath     string
	imageDigest string
	cpuModel    string
	client      inference.Client
	verifier    evalVerifier
}

func executeEval(ctx context.Context, opts evalRunOptions) error {
	if err := os.MkdirAll(filepath.Dir(opts.outPath), 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}
	outFile, err := os.OpenFile(opts.outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("open output file: %w", err)
	}
	defer outFile.Close()

	transcriptsRoot := filepath.Join(filepath.Dir(opts.outPath), "transcripts")
	hiddenTotals := make(map[string]int, len(opts.taskIDs))
	for _, taskID := range opts.taskIDs {
		total, err := measureTaskHiddenTotal(ctx, filepath.Join(opts.tasksDir, taskID), opts.verifier)
		if err != nil {
			return fmt.Errorf("measure hidden cases for %s: %w", taskID, err)
		}
		hiddenTotals[taskID] = total
	}

	for _, taskID := range opts.taskIDs {
		taskDir := filepath.Join(opts.tasksDir, taskID)
		for sample := 1; sample <= opts.samples; sample++ {
			seed := opts.seedBase + sample - 1
			sampleTranscriptDir := filepath.Join(transcriptsRoot, taskID, fmt.Sprintf("sample-%02d", sample))
			res := runEvalSample(ctx, opts, taskID, taskDir, sample, seed, hiddenTotals[taskID], sampleTranscriptDir)
			line, err := json.Marshal(res)
			if err != nil {
				return fmt.Errorf("marshal sample result: %w", err)
			}
			if _, err := outFile.Write(append(line, '\n')); err != nil {
				return fmt.Errorf("write sample result: %w", err)
			}
			if err := outFile.Sync(); err != nil {
				return fmt.Errorf("sync sample result: %w", err)
			}
			fmt.Fprintf(os.Stderr, "gossoon eval: config=%s task=%s sample=%d/%d attempts=%d compiled=%t vet=%t hidden=%d/%d tokens=%d %.1fs\n",
				res.Config, res.Task, res.Sample, opts.samples, res.Attempts, res.Compiled, res.VetClean,
				res.HiddenPassed, res.HiddenTotal, res.OutputTokens, res.Seconds)
		}
	}
	return nil
}

func runEvalSample(ctx context.Context, opts evalRunOptions, taskID, taskDir string, sample, seed, hiddenTotal int, transcriptDir string) evalSampleResult {
	started := time.Now()
	res := evalSampleResult{
		Config:      opts.cfg.ID,
		Task:        taskID,
		Sample:      sample,
		Seed:        seed,
		HiddenTotal: hiddenTotal,
		ImageDigest: opts.imageDigest,
		CPUModel:    opts.cpuModel,
	}

	taskPromptBytes, err := os.ReadFile(filepath.Join(taskDir, "task.md"))
	if err != nil {
		res.Error = fmt.Sprintf("read task.md: %v", err)
		res.Seconds = time.Since(started).Seconds()
		return res
	}
	wsDir, err := os.MkdirTemp("", fmt.Sprintf("gossoon-eval-%s-s%d-*", taskID, sample))
	if err != nil {
		res.Error = fmt.Sprintf("create workspace: %v", err)
		res.Seconds = time.Since(started).Seconds()
		return res
	}
	defer os.RemoveAll(wsDir)

	if err := copyDirContents(filepath.Join(taskDir, "start"), wsDir); err != nil {
		res.Error = fmt.Sprintf("copy start/: %v", err)
		res.Seconds = time.Since(started).Seconds()
		return res
	}
	if err := copyFile(filepath.Join(taskDir, "examples_test.go"), filepath.Join(wsDir, "examples_test.go")); err != nil {
		res.Error = fmt.Sprintf("copy examples_test.go: %v", err)
		res.Seconds = time.Since(started).Seconds()
		return res
	}

	client := opts.client
	client.OnExchange = exchangeRecorder(transcriptDir)
	scope := mcpToolScope{
		frozenPaths: map[string]bool{
			"examples_test.go": true,
			"go.mod":           true,
		},
		autoOverwrite: true,
	}

	feedback := ""
	for attempt := 1; attempt <= opts.cfg.MaxAttempts; attempt++ {
		res.Attempts = attempt
		req, err := buildEvalRequest(string(taskPromptBytes), wsDir, feedback)
		if err != nil {
			res.Error = fmt.Sprintf("build prompt: %v", err)
			break
		}
		attemptProfile := opts.cfg.Profile
		s := seed
		attemptProfile.Seed = &s
		if attempt > 1 {
			attemptProfile.EnableThinking = attemptProfile.EnableThinking || attemptProfile.RetryThinking
		}
		saveRes, err := saveFilesWithStats(ctx, &client, attemptProfile, evalSystemPrompt, req, wsDir, scope)
		res.OutputTokens += saveRes.completionTokens
		res.ControllerRepairs += saveRes.repairs
		res.AttemptLog = append(res.AttemptLog, evalAttempt{
			FinishReason: saveRes.finishReason,
			OutputTokens: saveRes.completionTokens,
		})
		if saveRes.finishReason != "" {
			res.FinishReason = saveRes.finishReason
		}
		if err != nil {
			res.Error = fmt.Sprintf("attempt %d inference: %v", attempt, err)
			break
		}

		vis, visErr := opts.verifier.RunGoTestJSON(ctx, wsDir)
		if visErr != nil {
			res.Error = fmt.Sprintf("attempt %d verifier test: %v", attempt, visErr)
			break
		}
		vetClean, vetOut, vetErr := opts.verifier.RunGoVet(ctx, wsDir)
		if vetErr != nil {
			res.Error = fmt.Sprintf("attempt %d verifier vet: %v", attempt, vetErr)
			break
		}
		last := &res.AttemptLog[len(res.AttemptLog)-1]
		last.ExamplesPassed, last.VetClean = vis.AllPass, vetClean
		if vis.AllPass && vetClean {
			break
		}
		feedback = formatEvalFeedback(vis, vetClean, vetOut, saveRes.notes)
	}

	// Keep the final code with the transcripts, so a failure can be diagnosed.
	if err := copyDirContents(wsDir, filepath.Join(transcriptDir, "final")); err != nil {
		fmt.Fprintf(os.Stderr, "gossoon eval: keep final code: %v\n", err)
	}

	// Score once on hidden tests using a clean copy of the final code without examples_test.go.
	scoreDir, err := os.MkdirTemp("", fmt.Sprintf("gossoon-eval-score-%s-s%d-*", taskID, sample))
	if err != nil {
		if res.Error == "" {
			res.Error = fmt.Sprintf("create score dir: %v", err)
		}
		res.Seconds = time.Since(started).Seconds()
		return res
	}
	defer os.RemoveAll(scoreDir)

	if err := copyDirContents(wsDir, scoreDir); err != nil {
		if res.Error == "" {
			res.Error = fmt.Sprintf("copy score dir: %v", err)
		}
		res.Seconds = time.Since(started).Seconds()
		return res
	}
	_ = os.Remove(filepath.Join(scoreDir, "examples_test.go"))
	if err := copyFile(filepath.Join(taskDir, "hidden_test.go"), filepath.Join(scoreDir, "hidden_test.go")); err != nil {
		if res.Error == "" {
			res.Error = fmt.Sprintf("copy hidden_test.go: %v", err)
		}
		res.Seconds = time.Since(started).Seconds()
		return res
	}

	hidden, err := opts.verifier.RunGoTestJSON(ctx, scoreDir)
	if err != nil {
		if res.Error == "" {
			res.Error = fmt.Sprintf("hidden test verifier: %v", err)
		}
	} else {
		res.Compiled = hidden.Compiled
		// HiddenTotal stays as measured on the solution: a panic stops the
		// remaining cases from running, and they must still count as failed.
		res.HiddenPassed = hidden.Passed
		res.FailedCases = hidden.Failed
	}
	if res.Compiled {
		vetClean, _, err := opts.verifier.RunGoVet(ctx, scoreDir)
		if err == nil {
			res.VetClean = vetClean
		}
	}

	res.Seconds = time.Since(started).Seconds()
	return res
}

func measureTaskHiddenTotal(ctx context.Context, taskDir string, verifier evalVerifier) (int, error) {
	tmpDir, err := os.MkdirTemp("", "gossoon-eval-count-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmpDir)
	if err := copyDirContents(filepath.Join(taskDir, "solution"), tmpDir); err != nil {
		return 0, err
	}
	if err := copyFile(filepath.Join(taskDir, "hidden_test.go"), filepath.Join(tmpDir, "hidden_test.go")); err != nil {
		return 0, err
	}
	out, err := verifier.RunGoTestJSON(ctx, tmpDir)
	if err != nil {
		return 0, err
	}
	if !out.AllPass || out.Total == 0 {
		return 0, fmt.Errorf("solution did not pass hidden tests (%d/%d): %s", out.Passed, out.Total, out.Output)
	}
	return out.Total, nil
}

func buildEvalRequest(taskDoc, wsDir, feedback string) (string, error) {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(taskDoc))
	b.WriteString("\n\n## Current Files\n")

	var relPaths []string
	err := filepath.WalkDir(wsDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !d.Type().IsRegular() {
			return walkErr
		}
		rel, err := filepath.Rel(wsDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.HasSuffix(rel, ".go") || rel == "go.mod" {
			relPaths = append(relPaths, rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(relPaths)
	for _, rel := range relPaths {
		data, err := os.ReadFile(filepath.Join(wsDir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		label := rel
		if rel == "examples_test.go" || rel == "go.mod" {
			label += " (read-only)"
		}
		fmt.Fprintf(&b, "\n### %s\n```go\n%s\n```\n", label, strings.TrimRight(string(data), "\n"))
	}
	if strings.TrimSpace(feedback) != "" {
		b.WriteString("\n## Previous Attempt Failed\nFix the cause of this failure. Send only the files you change.\n\n")
		b.WriteString(strings.TrimSpace(feedback))
		b.WriteString("\n")
	}
	return b.String(), nil
}

func formatEvalFeedback(vis evalCheckOutcome, vetClean bool, vetOut, saveNotes string) string {
	var parts []string
	if strings.TrimSpace(saveNotes) != "" {
		parts = append(parts, "File saving notes:\n"+strings.TrimSpace(saveNotes))
	}
	if !vis.AllPass {
		label := "Visible example tests failed"
		if !vis.Compiled {
			label = "Compilation failed"
		}
		parts = append(parts, label+":\n"+truncateFeedback(vis.Output, 4096))
	}
	if !vetClean && strings.TrimSpace(vetOut) != "" {
		parts = append(parts, "go vet failed:\n"+truncateFeedback(vetOut, 2048))
	}
	return strings.Join(parts, "\n\n")
}

func truncateFeedback(s string, maxBytes int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes] + "\n... (truncated)"
}

func resolveEvalTasks(tasksDir, spec string) ([]string, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "all" {
		entries, err := os.ReadDir(tasksDir)
		if err != nil {
			return nil, fmt.Errorf("read tasks dir %s: %w", tasksDir, err)
		}
		var ids []string
		for _, entry := range entries {
			if entry.IsDir() {
				ids = append(ids, entry.Name())
			}
		}
		sort.Strings(ids)
		if len(ids) == 0 {
			return nil, fmt.Errorf("no tasks found in %s", tasksDir)
		}
		return ids, nil
	}
	var ids []string
	for _, part := range strings.Split(trimmed, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if strings.Contains(id, "/") || strings.Contains(id, "..") {
			return nil, fmt.Errorf("invalid task id %q", id)
		}
		info, err := os.Stat(filepath.Join(tasksDir, id, "task.md"))
		if err != nil || info.IsDir() {
			return nil, fmt.Errorf("unknown task %q in %s", id, tasksDir)
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, errors.New("no tasks selected")
	}
	return ids, nil
}

type dockerEvalVerifier struct {
	image      string
	goCacheDir string
	timeout    time.Duration
}

func (v dockerEvalVerifier) runGo(ctx context.Context, dir string, goArgs ...string) ([]byte, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	absCache, err := filepath.Abs(v.goCacheDir)
	if err != nil {
		return nil, err
	}
	cidFile := filepath.Join(os.TempDir(), fmt.Sprintf("gossoon-eval-cid-%d.txt", time.Now().UnixNano()))
	_ = os.Remove(cidFile)
	defer os.Remove(cidFile)

	timeout := v.timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	uid := fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid())
	args := []string{
		"run", "--rm",
		"--cidfile", cidFile,
		"--user", uid,
		"--env", "HOME=/tmp",
		"--network=none",
		"--read-only",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--memory=2g",
		"--pids-limit=256",
		"--tmpfs", "/tmp:rw,exec,nosuid,nodev",
		"--env", "GOCACHE=/tmp/go-cache",
		"--env", "GOMODCACHE=/tmp/go-mod",
		"--env", "GOTOOLCHAIN=local",
		"--env", "GOPROXY=off",
		"--volume", absDir + ":/src:ro",
		"--volume", absCache + ":/tmp/go-cache:rw",
		"--workdir", "/src",
		"--entrypoint", "go",
		v.image,
	}
	args = append(args, goArgs...)

	cmd := exec.CommandContext(runCtx, "docker", args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err = cmd.Run()
	if runCtx.Err() == context.DeadlineExceeded {
		if cidBytes, readErr := os.ReadFile(cidFile); readErr == nil {
			if cid := strings.TrimSpace(string(cidBytes)); cid != "" {
				_ = exec.Command("docker", "rm", "-f", cid).Run()
			}
		}
		return append(buf.Bytes(), []byte("\nverifier timed out\n")...), nil
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return buf.Bytes(), err
	}
	return buf.Bytes(), nil
}

func (v dockerEvalVerifier) RunGoTestJSON(ctx context.Context, dir string) (evalCheckOutcome, error) {
	out, err := v.runGo(ctx, dir, "test", "-json", "-count=1", "./...")
	if err != nil {
		return evalCheckOutcome{}, err
	}
	return parseGoTestJSON(out), nil
}

func (v dockerEvalVerifier) RunGoVet(ctx context.Context, dir string) (bool, string, error) {
	out, err := v.runGo(ctx, dir, "vet", "./...")
	if err != nil {
		return false, "", err
	}
	text := strings.TrimSpace(string(out))
	return text == "", text, nil
}

type goTestEvent struct {
	Action      string `json:"Action"`
	Package     string `json:"Package"`
	Test        string `json:"Test"`
	Output      string `json:"Output"`
	FailedBuild string `json:"FailedBuild"`
}

// parseGoTestJSON extracts compilation status, leaf test pass/total counts, and
// concise failure output from `go test -json` output.
func parseGoTestJSON(data []byte) evalCheckOutcome {
	statuses := make(map[string]string)
	outputs := make(map[string][]string)
	var pkgOutputs []string
	failedBuild := false
	pkgFailed := false
	pkgPassed := false
	sawJSON := false

	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev goTestEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			pkgOutputs = append(pkgOutputs, line)
			continue
		}
		sawJSON = true
		if ev.FailedBuild != "" || ev.Action == "build-fail" {
			failedBuild = true
		}
		if ev.Test != "" {
			switch ev.Action {
			case "pass", "fail", "skip":
				statuses[ev.Test] = ev.Action
			case "output":
				outputs[ev.Test] = append(outputs[ev.Test], ev.Output)
			}
		} else {
			switch ev.Action {
			case "fail":
				pkgFailed = true
			case "pass":
				pkgPassed = true
			case "output", "build-output":
				pkgOutputs = append(pkgOutputs, ev.Output)
			}
		}
	}

	// Only count leaf tests so parent table-test wrappers are not double-counted.
	hasChild := make(map[string]bool)
	for name := range statuses {
		for other := range statuses {
			if strings.HasPrefix(other, name+"/") {
				hasChild[name] = true
				break
			}
		}
	}

	var leafNames []string
	for name := range statuses {
		if !hasChild[name] {
			leafNames = append(leafNames, name)
		}
	}
	sort.Strings(leafNames)

	passed, total := 0, 0
	var failed []string
	var failDetails strings.Builder
	for _, name := range leafNames {
		total++
		if statuses[name] == "pass" {
			passed++
		} else {
			failed = append(failed, name)
			for _, line := range outputs[name] {
				failDetails.WriteString(line)
			}
		}
	}

	compiled := sawJSON && !failedBuild && (total > 0 || pkgPassed)
	if !compiled {
		failDetails.Reset()
		for _, line := range pkgOutputs {
			failDetails.WriteString(line)
		}
		if failDetails.Len() == 0 {
			failDetails.Write(data)
		}
	} else if failDetails.Len() == 0 && pkgFailed {
		for _, line := range pkgOutputs {
			failDetails.WriteString(line)
		}
	}

	return evalCheckOutcome{
		Compiled: compiled,
		Passed:   passed,
		Total:    total,
		AllPass:  compiled && !pkgFailed && total > 0 && passed == total,
		Output:   strings.TrimSpace(failDetails.String()),
		Failed:   failed,
	}
}

func copyDirContents(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(p, target)
	})
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

func detectCPUModel() string {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "model name") {
				if _, val, ok := strings.Cut(line, ":"); ok {
					if trimmed := strings.TrimSpace(val); trimmed != "" {
						return trimmed
					}
				}
			}
		}
	}
	return runtime.GOARCH
}

func detectModelImageDigest(containerName string) string {
	out, err := exec.Command("docker", "inspect", "--format", "{{.Image}}", containerName).Output()
	if err != nil {
		return ""
	}
	imageID := strings.TrimSpace(string(out))
	if imageID == "" {
		return ""
	}
	repoOut, err := exec.Command("docker", "inspect", "--format", "{{index .RepoDigests 0}}", imageID).Output()
	if err == nil {
		if digest := strings.TrimSpace(string(repoOut)); digest != "" {
			return digest
		}
	}
	return imageID
}

func runEvalReport(args []string, w io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: gossoon eval report <results-dir-or-jsonl...>")
	}
	var results []evalSampleResult
	for _, root := range args {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
				return nil
			}
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" {
					continue
				}
				var r evalSampleResult
				if err := json.Unmarshal([]byte(line), &r); err != nil {
					return fmt.Errorf("%s: decode line: %w", p, err)
				}
				results = append(results, r)
			}
			return sc.Err()
		})
		if err != nil {
			return err
		}
	}
	if len(results) == 0 {
		return errors.New("no evaluation results found")
	}

	type agg struct {
		samples      int
		pass1        int
		passN        int
		compiled     int
		vetClean     int
		hiddenPassed int
		hiddenTotal  int
		totalSeconds float64
		totalTokens  int
		repairs      int
		lostReplies  int
		byTaskPass   map[string]int
		byTaskTotal  map[string]int
	}
	byConfig := make(map[string]*agg)
	taskSet := make(map[string]bool)
	for _, r := range results {
		a, ok := byConfig[r.Config]
		if !ok {
			a = &agg{
				byTaskPass:  make(map[string]int),
				byTaskTotal: make(map[string]int),
			}
			byConfig[r.Config] = a
		}
		taskSet[r.Task] = true
		a.samples++
		a.byTaskTotal[r.Task]++
		solved := r.HiddenTotal > 0 && r.HiddenPassed == r.HiddenTotal
		if solved {
			a.passN++
			a.byTaskPass[r.Task]++
			if r.Attempts == 1 {
				a.pass1++
			}
		}
		if r.Compiled {
			a.compiled++
		}
		if r.VetClean {
			a.vetClean++
		}
		a.hiddenPassed += r.HiddenPassed
		a.hiddenTotal += r.HiddenTotal
		a.totalSeconds += r.Seconds
		a.totalTokens += r.OutputTokens
		a.repairs += r.ControllerRepairs
		for _, attempt := range r.AttemptLog {
			if attempt.FinishReason == "length" || attempt.FinishReason == "timeout" {
				a.lostReplies++
			}
		}
	}

	var configs []string
	for id := range byConfig {
		configs = append(configs, id)
	}
	sort.Strings(configs)

	var tasks []string
	for id := range taskSet {
		tasks = append(tasks, id)
	}
	sort.Strings(tasks)

	pct := func(num, den int) string {
		if den == 0 {
			return "-"
		}
		return fmt.Sprintf("%.1f%%", 100.0*float64(num)/float64(den))
	}

	fmt.Fprintln(w, "## Evaluation Summary")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "| Config | Samples | pass@1 | pass@N | Compile | Vet | Case rate | Min/solved | Avg tokens | Repairs | Cut off |")
	fmt.Fprintln(w, "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
	for _, id := range configs {
		a := byConfig[id]
		minPerSolved := "-"
		if a.passN > 0 {
			minPerSolved = fmt.Sprintf("%.2f", (a.totalSeconds/60.0)/float64(a.passN))
		}
		avgTokens := 0
		if a.samples > 0 {
			avgTokens = a.totalTokens / a.samples
		}
		fmt.Fprintf(w, "| %s | %d | %s | %s | %s | %s | %s | %s | %d | %d | %d |\n",
			id,
			a.samples,
			pct(a.pass1, a.samples),
			pct(a.passN, a.samples),
			pct(a.compiled, a.samples),
			pct(a.vetClean, a.samples),
			pct(a.hiddenPassed, a.hiddenTotal),
			minPerSolved,
			avgTokens,
			a.repairs,
			a.lostReplies,
		)
	}

	fmt.Fprintln(w)
	fmt.Fprintln(w, "### Per-Task pass@N")
	fmt.Fprintln(w)
	fmt.Fprintf(w, "| Config |")
	for _, task := range tasks {
		fmt.Fprintf(w, " %s |", task)
	}
	fmt.Fprintln(w)
	fmt.Fprintf(w, "|---|")
	for range tasks {
		fmt.Fprintf(w, "---:|")
	}
	fmt.Fprintln(w)
	for _, id := range configs {
		a := byConfig[id]
		fmt.Fprintf(w, "| %s |", id)
		for _, task := range tasks {
			if a.byTaskTotal[task] == 0 {
				fmt.Fprintf(w, " - |")
			} else {
				fmt.Fprintf(w, " %d/%d |", a.byTaskPass[task], a.byTaskTotal[task])
			}
		}
		fmt.Fprintln(w)
	}
	return nil
}
