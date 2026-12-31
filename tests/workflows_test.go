package tests

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/groovy-sky/gossoon/internal/mcpproto"
	"github.com/groovy-sky/gossoon/internal/mcpserver"
)

func TestWorkflowImageReferences(t *testing.T) {
	root := repositoryRoot(t)
	digest := strings.Repeat("a", 64)
	cases := []struct {
		image string
		valid bool
	}{
		{"ghcr.io/groovy-sky/gossoon-controller:latest", true},
		{"ghcr.io/groovy-sky/gossoon-controller", true},
		{"ghcr.io/groovy-sky/models/qwen:Q4_K_M-v1.2", true},
		{"ghcr.io/groovy-sky/gossoon-controller@sha256:" + digest, true},
		{"ghcr.io/groovy-sky/gossoon-controller:latest@sha256:" + digest, true},
		{"", false},
		{"docker.io/groovy-sky/gossoon-controller:latest", false},
		{"ghcr.io.evil.example/groovy-sky/gossoon-controller:latest", false},
		{"https://ghcr.io/groovy-sky/gossoon-controller", false},
		{"ghcr.io/gossoon-controller", false},
		{"ghcr.io/groovy-sky/gossoon-controller:", false},
		{"ghcr.io/groovy-sky/gossoon-controller@sha256:abc", false},
		{"ghcr.io/groovy-sky/gossoon-controller:latest extra", false},
		{"ghcr.io/groovy-sky/gossoon-controller\nextra", false},
	}
	validation := regexp.MustCompile(`\[\[ "\$(\w+)" =~ (\S+) \]\]`)
	for _, workflow := range []string{
		"agent.yml",
		"verify-candidate.yml", "build-model.yml", "test-coreutils.yml",
	} {
		data := read(t, filepath.Join(root, ".github", "workflows", workflow))
		matches := validation.FindAllStringSubmatch(data, -1)
		found := false
		for i, match := range matches {
			if match[1] != "RUNTIME" && !strings.HasSuffix(match[1], "_IMAGE") {
				continue
			}
			found = true
			for j, tc := range cases {
				t.Run(fmt.Sprintf("%s/%s/%d/%d", workflow, match[1], i, j), func(t *testing.T) {
					cmd := exec.Command("bash", "-c", `[[ "$1" =~ $2 ]]`,
						"validate-image", tc.image, match[2])
					output, err := cmd.CombinedOutput()
					if err != nil {
						if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
							t.Fatalf("image validation failed: %v: %s", err, output)
						}
					}
					if (err == nil) != tc.valid {
						t.Errorf("image %q: accepted=%t, want %t", tc.image, err == nil, tc.valid)
					}
				})
			}
		}
		if !found {
			t.Errorf("%s has no GHCR image validation", workflow)
		}
	}
}

func TestImageBuildsPublishLatestAliases(t *testing.T) {
	root := repositoryRoot(t)
	runtime := read(t, filepath.Join(root, ".github", "workflows", "build-runtime.yml"))
	for _, tag := range []string{"caea914e", "latest"} {
		if !strings.Contains(runtime, "gossoon-runtime:"+tag) {
			t.Errorf("build-runtime.yml must publish runtime tag %s", tag)
		}
	}
	controller := read(t, filepath.Join(root, ".github", "workflows", "build-controller.yml"))
	for _, image := range []string{"gossoon-controller", "gossoon-verifier"} {
		if !strings.Contains(controller, image+":${{ github.sha }}") ||
			!strings.Contains(controller, image+":latest") {
			t.Errorf("build-controller.yml must publish immutable and latest tags for %s", image)
		}
	}
	model := read(t, filepath.Join(root, ".github", "workflows", "build-model.yml"))
	buildTag := strings.Index(model, "gossoon-${{ inputs.model }}:${{ steps.lock.outputs.tag }}-${{ steps.source.outputs.revision_short }}-${{ github.sha }}")
	acceptance := strings.Index(model, "Model compatibility acceptance")
	promotion := strings.Index(model, "docker buildx imagetools create --tag \"$IMAGE:latest\" \"$IMAGE@$DIGEST\"")
	if buildTag < 0 || acceptance < 0 || promotion < 0 || !(buildTag < acceptance && acceptance < promotion) {
		t.Error("build-model.yml must validate the immutable image before promoting it to latest")
	}
}

func TestModelReadinessScript(t *testing.T) {
	root := repositoryRoot(t)
	script := filepath.Join(root, "scripts", "wait-for-model.sh")
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "docker"), `#!/usr/bin/env bash
case "$1" in
  inspect)
    if [ "${FAKE_DOCKER_RUNNING:-true}" = true ]; then
      printf 'true\n'
    else
      exit 1
    fi
    ;;
  logs)
    printf 'model startup diagnostic\n'
    ;;
  *) exit 1 ;;
esac
`)
	writeExecutable(t, filepath.Join(bin, "curl"), `#!/usr/bin/env bash
exit "${FAKE_CURL_EXIT:-0}"
`)

	run := func(dockerRunning, curlExit string) (string, error) {
		cmd := exec.Command("bash", script, "model-container", "http://127.0.0.1:8080/health", "0")
		cmd.Env = append(os.Environ(),
			"PATH="+bin+":"+os.Getenv("PATH"),
			"FAKE_DOCKER_RUNNING="+dockerRunning,
			"FAKE_CURL_EXIT="+curlExit,
			"GOSSOON_MODEL_POLL_INTERVAL_SECONDS=0",
		)
		output, err := cmd.CombinedOutput()
		return string(output), err
	}

	if output, err := run("true", "0"); err != nil {
		t.Fatalf("healthy model was rejected: %v: %s", err, output)
	}
	output, err := run("true", "22")
	if err == nil {
		t.Fatal("unhealthy model unexpectedly passed readiness")
	}
	for _, required := range []string{"did not become healthy", "model startup diagnostic"} {
		if !strings.Contains(output, required) {
			t.Errorf("timeout output missing %q: %s", required, output)
		}
	}
	output, err = run("false", "22")
	if err == nil {
		t.Fatal("exited model container unexpectedly passed readiness")
	}
	for _, required := range []string{"exited before becoming healthy", "model startup diagnostic"} {
		if !strings.Contains(output, required) {
			t.Errorf("exit output missing %q: %s", required, output)
		}
	}
}

func TestResourceLoggerScript(t *testing.T) {
	root := repositoryRoot(t)
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "docker"), `#!/usr/bin/env bash
case "$1" in
  logs)
    printf 'prompt processing, n_tokens = 1024, progress = 0.28, t = 116.68 s / 8.78 tokens per second\n'
    printf 'n_gen =    100, tg =   1.57 t/s, tg_3s =   1.59 t/s\n'
    ;;
  stats) printf '9.5GiB / 15.6GiB 398.00%%\n' ;;
esac
`)
	out := filepath.Join(t.TempDir(), "artifacts", "resource-usage.log")
	cmd := exec.Command("bash", filepath.Join(root, "scripts", "log-resources.sh"), "model-container", out, "0.1")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var data []byte
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		data, _ = os.ReadFile(out)
		if bytes.Count(data, []byte("\n")) >= 2 {
			break
		}
	}
	// The workflow stops the logger with TERM; it must exit cleanly.
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("logger exit: %v", err)
	}
	for _, want := range []string{"mem_total_mb=", "mem_avail_mb=", "major_faults=", "steal_pct=",
		"model_mem=9.5GiB model_cpu=398.00%", "read_tps=8.78 write_tps=1.57"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("resource log missing %q:\n%s", want, data)
		}
	}
}

func TestWorkflowsWaitForModelReadiness(t *testing.T) {
	root := repositoryRoot(t)
	for _, tc := range []struct {
		path  string
		call  string
		count int
	}{
		{".github/workflows/agent.yml", `bash scripts/wait-for-model.sh "$model_container"`, 1},
		{"scripts/model-acceptance.sh", `bash "$(dirname "$0")/wait-for-model.sh" "$container"`, 1},
		{"scripts/test-coreutils-mcp.sh", `bash "$(dirname "$0")/wait-for-model.sh" "$container"`, 1},
	} {
		if got := strings.Count(read(t, filepath.Join(root, tc.path)), tc.call); got != tc.count {
			t.Errorf("%s readiness calls = %d, want %d", tc.path, got, tc.count)
		}
	}
}

func TestHostReadContainerOutputsUseRunnerIdentity(t *testing.T) {
	root := repositoryRoot(t)
	user := `--user "$(id -u):$(id -g)"`
	for _, tc := range []struct {
		name  string
		count int
	}{{"verify-candidate.yml", 1}} {
		if got := strings.Count(read(t, filepath.Join(root, ".github", "workflows", tc.name)), user); got != tc.count {
			t.Errorf("%s runner-owned output containers = %d, want %d", tc.name, got, tc.count)
		}
	}
}

func TestInferenceTimeoutsFitCPURunners(t *testing.T) {
	root := repositoryRoot(t)
	var limits struct {
		InferenceTimeoutSeconds int `json:"inference_timeout_seconds"`
	}
	if err := json.Unmarshal([]byte(read(t, filepath.Join(root, "policy", "limits.json"))), &limits); err != nil {
		t.Fatal(err)
	}
	timeouts := map[string]int{}
	for _, role := range []string{"planner", "executor"} {
		var profile struct {
			MaxOutputTokens int `json:"max_output_tokens"`
			TimeoutSeconds  int `json:"timeout_seconds"`
		}
		if err := json.Unmarshal([]byte(read(t, filepath.Join(root, "profiles", role+".json"))), &profile); err != nil {
			t.Fatal(err)
		}
		// Non-streaming CPU generation must be allowed to reach max_output_tokens at about 2 tokens/s.
		if profile.TimeoutSeconds*2 < profile.MaxOutputTokens || profile.TimeoutSeconds > limits.InferenceTimeoutSeconds {
			t.Errorf("%s timeout %ds does not fit %d output tokens within limit %ds", role, profile.TimeoutSeconds, profile.MaxOutputTokens, limits.InferenceTimeoutSeconds)
		}
		timeouts[role] = profile.TimeoutSeconds
	}
	const readinessSeconds = 600
	maxTimeout := timeouts["planner"]
	if timeouts["executor"] > maxTimeout {
		maxTimeout = timeouts["executor"]
	}
	for _, tc := range []struct {
		workflow string
		seconds  int
	}{{"agent.yml", readinessSeconds + maxTimeout}} {
		match := regexp.MustCompile(`(?m)^  infer:\n(?:    .*\n)*?    timeout-minutes: (\d+)`).FindStringSubmatch(read(t, filepath.Join(root, ".github", "workflows", tc.workflow)))
		if match == nil {
			t.Fatalf("%s infer job timeout not found", tc.workflow)
		}
		var minutes int
		fmt.Sscan(match[1], &minutes)
		if minutes*60 <= tc.seconds {
			t.Errorf("%s infer timeout %dm cannot cover %ds of readiness and inference", tc.workflow, minutes, tc.seconds)
		}
	}
}

func TestModelRuntimeTags(t *testing.T) {
	for _, name := range []string{"build-nemotron.yml", "build-qwen.yml"} {
		t.Run(name, func(t *testing.T) {
			testRuntimeTag(t, name)
		})
	}
}

func TestModelWorkflowsChainAfterRuntimeBuild(t *testing.T) {
	root := repositoryRoot(t)
	runtime := read(t, filepath.Join(root, ".github", "workflows", "build-runtime.yml"))
	if !strings.Contains(runtime, "name: Build llama runtime") {
		t.Fatal("build-runtime.yml name changed; update workflow_run triggers in model workflows")
	}
	for _, tc := range []struct {
		file string
		lock string
	}{
		{"build-nemotron.yml", "models/nemotron.lock.json"},
		{"build-qwen.yml", "models/qwen.lock.json"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			wf := read(t, filepath.Join(root, ".github", "workflows", tc.file))
			for _, required := range []string{
				"workflow_run:",
				`workflows: ["Build llama runtime"]`,
				"types: [completed]",
				"branches: [main]",
				"github.event.workflow_run.conclusion == 'success'",
				"containers/model.Dockerfile",
				tc.lock,
			} {
				if !strings.Contains(wf, required) {
					t.Errorf("%s missing %q", tc.file, required)
				}
			}
		})
	}
}

func testRuntimeTag(t *testing.T, name string) {
	workflow := read(t, filepath.Join(repositoryRoot(t), ".github", "workflows", name))
	for _, required := range []string{
		"runtime_tag:",
		"required: false",
		"RUNTIME_TAG: ${{ inputs.runtime_tag || 'latest' }}",
		"needs: runtime",
		"runtime_image: ${{ needs.runtime.outputs.image }}",
	} {
		if !strings.Contains(workflow, required) {
			t.Fatalf("%s runtime selection missing %q", name, required)
		}
	}
	match := regexp.MustCompile(`(?s)        run: \|\n(.*?)\n\n  build:`).FindStringSubmatch(workflow)
	if match == nil {
		t.Fatal("runtime resolution script not found")
	}
	for _, tag := range []string{"latest", "caea914e", "v1.2-rc_1", "ghcr.io/owner/runtime:latest", "sha256:abc", "latest\nextra", "-invalid"} {
		t.Run(tag, func(t *testing.T) {
			outputPath := filepath.Join(t.TempDir(), "output")
			cmd := exec.Command("bash", "-e", "-c", match[1])
			cmd.Env = append(os.Environ(),
				"RUNTIME_TAG="+tag,
				"GITHUB_REPOSITORY_OWNER=groovy-sky",
				"GITHUB_OUTPUT="+outputPath,
			)
			output, err := cmd.CombinedOutput()
			valid := tag == "latest" || tag == "caea914e" || tag == "v1.2-rc_1"
			if !valid {
				if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
					t.Fatalf("invalid tag was not rejected: %v: %s", err, output)
				}
				if !strings.Contains(string(output), "::error::runtime_tag") {
					t.Fatalf("missing error diagnostic: %s", output)
				}
				return
			}
			if err != nil {
				t.Fatalf("runtime resolution failed: %v: %s", err, output)
			}
			if got, want := read(t, outputPath), "image=ghcr.io/groovy-sky/gossoon-runtime:"+tag+"\n"; got != want {
				t.Errorf("runtime output = %q, want %q", got, want)
			}
		})
	}
}

func TestModelLockTagOutput(t *testing.T) {
	root := repositoryRoot(t)
	workflow := read(t, filepath.Join(root, ".github", "workflows", "build-model.yml"))
	match := regexp.MustCompile(`(?s)- name: Read model lock.*?        run: \|\n(.*?)\n      - uses:`).FindStringSubmatch(workflow)
	if match == nil {
		t.Fatal("model lock script not found")
	}
	for _, tc := range []struct {
		name string
		lock string
		tag  string
	}{
		{"nemotron", read(t, filepath.Join(root, "models", "nemotron.lock.json")), "q4-k-m"},
		{"qwen", read(t, filepath.Join(root, "models", "qwen.lock.json")), "q4-k-m"},
		{"missing-quantization", `{}`, ""},
		{"empty-quantization", `{"quantization":""}`, ""},
		{"invalid-quantization", `{"quantization":"Q4/K/M"}`, ""},
		{"oversized-quantization", `{"quantization":"` + strings.Repeat("a", 88) + `"}`, ""},
		{"malformed-json", `{`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			lockPath := filepath.Join(dir, "lock.json")
			if err := os.WriteFile(lockPath, []byte(tc.lock), 0600); err != nil {
				t.Fatal(err)
			}
			outputPath := filepath.Join(dir, "output")
			cmd := exec.Command("bash", "-e", "-c", match[1])
			cmd.Env = append(os.Environ(), "LOCK="+lockPath, "GITHUB_OUTPUT="+outputPath)
			output, err := cmd.CombinedOutput()
			if tc.tag == "" {
				if _, ok := err.(*exec.ExitError); !ok {
					t.Fatalf("invalid lock must fail: %v: %s", err, output)
				}
				if _, err := os.Stat(outputPath); !os.IsNotExist(err) {
					t.Fatalf("invalid lock must not publish outputs: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("model lock script failed: %v: %s", err, output)
			}
			got := read(t, outputPath)
			if !strings.Contains("\n"+got, "\ntag="+tc.tag+"\n") {
				t.Errorf("missing expected tag %q in outputs: %s", tc.tag, got)
			}
		})
	}
}

func TestLatestModelResolverPublishesResolvedBuildInputs(t *testing.T) {
	root := repositoryRoot(t)
	workflow := read(t, filepath.Join(root, ".github", "workflows", "build-model.yml"))
	match := regexp.MustCompile(`(?s)- name: Resolve latest model content.*?        run: \|\n(.*?)\n      - name: Disk hygiene`).FindStringSubmatch(workflow)
	if match == nil {
		t.Fatal("latest model resolver script not found")
	}
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "curl"), `#!/usr/bin/env bash
case "$*" in
  *"Qwen3-0.6B-GGUF/revision/main"*)
    printf '%s\n' '{"sha":"fedcba0987654321fedcba0987654321fedcba09"}'
    ;;
  *"Qwen3-0.6B-GGUF/tree/"*)
    printf '%s\n' '[{"path":"Qwen3-0.6B-Q8_0.gguf","lfs":{"oid":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","size":654321}}]'
    ;;
  *"--head"*"Qwen3-0.6B-Q8_0.gguf"*)
    printf 'HTTP/2 200\r\nContent-Length: 654321\r\n'
    ;;
  *"/revision/main"*)
    printf '%s\n' '{"sha":"1234567890abcdef1234567890abcdef12345678","gguf":{"chat_template":"test template"}}'
    ;;
  *"/tree/"*)
    printf '%s\n' '[{"path":"gemma-4-12b-it-Q4_K_M.gguf","lfs":{"oid":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","size":123456}}]'
    ;;
  *"--head"*)
    printf 'HTTP/2 200\r\nContent-Length: 123456\r\n'
    ;;
  *)
    echo "unexpected curl arguments: $*" >&2
    exit 1
    ;;
esac
`)
	// A lock with a draft model keeps that path covered; the base lock has none.
	draftLock := `{"schema_version":1,"gguf_repository":"unsloth/gemma-4-12b-it-GGUF","gguf_revision":"latest",` +
		`"filename":"gemma-4-12b-it-Q4_K_M.gguf","chat_template_revision":"latest",` +
		`"draft_gguf_repository":"Qwen/Qwen3-0.6B-GGUF","draft_filename":"Qwen3-0.6B-Q8_0.gguf"}`
	draftRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(draftRoot, "models"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(draftRoot, "models", "qwen.lock.json"), []byte(draftLock), 0o600); err != nil {
		t.Fatal(err)
	}
	resolved := []string{
		"revision=1234567890abcdef1234567890abcdef12345678",
		"revision_short=1234567890ab",
		"filename=gemma-4-12b-it-Q4_K_M.gguf",
		"model_sha256=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"model_size=123456",
	}
	for _, tc := range []struct {
		dir   string
		draft []string
	}{
		{root, []string{"draft_repository=", "draft_filename=", "draft_sha256="}},
		{draftRoot, []string{
			"draft_repository=Qwen/Qwen3-0.6B-GGUF",
			"draft_revision=fedcba0987654321fedcba0987654321fedcba09",
			"draft_filename=Qwen3-0.6B-Q8_0.gguf",
			"draft_sha256=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			"draft_size=654321",
		}},
	} {
		outputPath := filepath.Join(t.TempDir(), "output")
		cmd := exec.Command("bash", "-e", "-c", match[1])
		cmd.Dir = tc.dir
		cmd.Env = append(os.Environ(),
			"PATH="+bin+":"+os.Getenv("PATH"),
			"LOCK=models/qwen.lock.json",
			"RUNTIME=ghcr.io/groovy-sky/gossoon-runtime:latest",
			"MODEL=qwen",
			"GITHUB_OUTPUT="+outputPath,
		)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("resolver failed: %v: %s", err, output)
		}
		got := read(t, outputPath)
		for _, want := range append(tc.draft, resolved...) {
			if !strings.Contains(got, want+"\n") {
				t.Errorf("resolver output missing %q:\n%s", want, got)
			}
		}
		if !regexp.MustCompile(`(?m)^chat_template_sha256=[0-9a-f]{64}$`).MatchString(got) {
			t.Errorf("resolver output has no template hash:\n%s", got)
		}
	}
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0700); err != nil {
		t.Fatal(err)
	}
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(root, ".."))
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestThirdPartyActionsAreCommitPinned(t *testing.T) {
	root := repositoryRoot(t)
	workflowRoot := filepath.Join(root, ".github", "workflows")
	entries, err := os.ReadDir(workflowRoot)
	if err != nil {
		t.Fatal(err)
	}
	pinned := regexp.MustCompile(`uses:\s+[^@\s]+@[0-9a-f]{40}\s*$`)
	uses := regexp.MustCompile(`(?m)^\s*uses:\s+(\S+)`)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data := read(t, filepath.Join(workflowRoot, entry.Name()))
		for _, match := range uses.FindAllStringSubmatch(data, -1) {
			ref := match[1]
			if strings.HasPrefix(ref, "./") {
				continue
			}
			line := regexp.MustCompile(`(?m)^\s*uses:\s+` + regexp.QuoteMeta(ref) + `\s*$`)
			found := line.FindString(data)
			if !pinned.MatchString(found) {
				t.Errorf("%s uses mutable action ref %q", entry.Name(), ref)
			}
		}
	}
}

func TestAgentWorkflowsPreservePrivilegeBoundaries(t *testing.T) {
	root := repositoryRoot(t)
	data := read(t, filepath.Join(root, ".github", "workflows", "agent.yml"))
	for _, required := range []string{
		"issues:\n    types: [labeled]",
		"gossoon:step-",
		"resolve:",
		"resolve-issue",
		"--workflow agent",
		"concurrency:",
		"environment: gossoon-persist",
		"ref: main",
		"persist-credentials: false",
		"go run ./cmd/gossoon plan",
		"go run ./cmd/gossoon work",
		"--step",
		"persist-initial",
		"persist-work",
	} {
		if !strings.Contains(data, required) {
			t.Errorf("agent.yml missing %q", required)
		}
	}
	if strings.Contains(data, "workflow_dispatch:") {
		t.Fatal("agent.yml still accepts workflow dispatch")
	}
	if strings.Count(data, "actions/create-github-app-token@") != 1 {
		t.Fatal("agent.yml must mint the App token only in persistence")
	}
	resolveEnd := strings.Index(data, "\n  infer:")
	resolve := data[:resolveEnd]
	if strings.Contains(resolve, "GOSSOON_APP_PRIVATE_KEY") || strings.Contains(resolve, "actions/create-github-app-token@") {
		t.Fatal("resolve job receives persistence credentials")
	}
	for _, label := range []string{"gossoon:plan", "gossoon:auto", "gossoon:approved"} {
		if !strings.Contains(data, label) {
			t.Errorf("agent.yml missing %s trigger", label)
		}
	}
	if !strings.Contains(data, "format('gossoon-issue-{0}', github.event.issue.number)") {
		t.Error("agent concurrency is not issue-scoped")
	}
	for _, forbidden := range []string{
		"gossoon:review", "gossoon:do", "inputs.task_id", "inputs.job_guid",
		"github.event.issue.body", "github.event.issue.title", "GOSSOON_NEMOTRON_IMAGE",
		"contract-reviewer", "implementation-reviewer",
	} {
		if strings.Contains(data, forbidden) {
			t.Errorf("agent.yml contains obsolete coupling %q", forbidden)
		}
	}
	for _, old := range []string{"agent-planner.yml", "agent-doer.yml", "agent-watchdog.yml"} {
		if _, err := os.Stat(filepath.Join(root, ".github", "workflows", old)); !os.IsNotExist(err) {
			t.Errorf("obsolete workflow %s still exists: %v", old, err)
		}
	}
	verifier := read(t, filepath.Join(root, ".github", "workflows", "verify-candidate.yml"))
	for _, required := range []string{
		"permissions: {}",
		"--network=none",
		"--cap-drop=ALL",
		`GIT_TERMINAL_PROMPT: "0"`,
		"--env APPLY_PROPOSAL",
	} {
		if !strings.Contains(verifier, required) {
			t.Errorf("verify-candidate.yml missing %q", required)
		}
	}
	for _, forbidden := range []string{"actions/checkout@", "token:"} {
		if strings.Contains(verifier, forbidden) {
			t.Errorf("verify-candidate.yml must not use %q", forbidden)
		}
	}
}

func TestIssueTemplateUsesOnlyMarkerLabel(t *testing.T) {
	root := repositoryRoot(t)
	form := read(t, filepath.Join(root, ".github", "ISSUE_TEMPLATE", "gossoon-task.yml"))
	for _, required := range []string{"id: requirements", "label: Requirements", "required: true", "- gossoon"} {
		if !strings.Contains(form, required) {
			t.Errorf("issue form missing %q", required)
		}
	}
	for _, trigger := range []string{
		"gossoon:plan", "gossoon:approved", "gossoon:done", "gossoon:blocked",
	} {
		if strings.Contains(form, trigger) {
			t.Errorf("issue form must not apply trigger label %q", trigger)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".github", "workflows", "sync-task-menu.yml")); !os.IsNotExist(err) {
		t.Fatalf("sync task menu workflow still exists: %v", err)
	}
}

func TestPublicContributionWorkflowIsReadOnly(t *testing.T) {
	data := read(t, filepath.Join(repositoryRoot(t), ".github", "workflows", "validate-agent.yml"))
	if strings.Contains(data, "pull_request_target") {
		t.Fatal("contributor validation must not use pull_request_target")
	}
	if strings.Contains(data, "packages: write") || strings.Contains(data, "contents: write") {
		t.Fatal("contributor validation cannot request write permissions")
	}
}

func TestModelImagesUsePinnedSources(t *testing.T) {
	root := repositoryRoot(t)
	model := read(t, filepath.Join(root, "containers", "model.Dockerfile"))
	for _, required := range []string{
		`"--ctx-size"`, `"16384"`, `"--cache-ram"`,
		`"--flash-attn"`, `"on"`,
		`"--cache-type-k"`, `"q8_0"`,
		`"--cache-type-v"`, `"q8_0"`,
		`"--batch-size"`, `"1024"`,
		`"--ubatch-size"`, `"512"`,
		`"--cache-reuse"`, `"256"`,
		`"--spec-draft-model"`, `"/models/draft.gguf"`,
		`"--spec-draft-n-max"`, `"8"`,
		`/usr/local/bin/coreutils-mcp`,
		`"--mcp-servers-config"`, `"/etc/gossoon/mcp-servers.json"`,
		`"--allow-unauthenticated-tools"`,
	} {
		if !strings.Contains(model, required) {
			t.Errorf("model.Dockerfile does not configure %s", required)
		}
	}
	runtime := read(t, filepath.Join(root, "containers", "runtime.Dockerfile"))
	for _, required := range []string{
		`-DGGML_CPU_ALL_VARIANTS=ON`,
		`-DGGML_BACKEND_DL=ON`,
		`-DBUILD_SHARED_LIBS=ON`,
		`/usr/local/bin/coreutils-mcp`, `./cmd/coreutils-mcp`, `/etc/gossoon/mcp-servers.json`,
	} {
		if !strings.Contains(runtime, required) {
			t.Errorf("runtime.Dockerfile does not configure %s", required)
		}
	}
	if !regexp.MustCompile(`(?m)^FROM golang:[^\s]+@sha256:[0-9a-f]{64} AS coreutils-builder$`).MatchString(runtime) {
		t.Error("runtime.Dockerfile coreutils-builder stage must use a digest-pinned golang base image")
	}
	var mcpConfig struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(read(t, filepath.Join(root, "containers", "mcp-servers.json"))), &mcpConfig); err != nil {
		t.Fatalf("parse containers/mcp-servers.json: %v", err)
	}
	coreutilsServer, ok := mcpConfig.MCPServers["coreutils"]
	if !ok {
		t.Fatal("containers/mcp-servers.json missing coreutils MCP server entry")
	}
	if coreutilsServer.Command != "/usr/local/bin/coreutils-mcp" {
		t.Errorf("coreutils MCP command = %q, want /usr/local/bin/coreutils-mcp", coreutilsServer.Command)
	}
	if strings.Join(coreutilsServer.Args, " ") != "--workspace /workspace --transport stdio" {
		t.Errorf("coreutils MCP args = %v, want [--workspace /workspace --transport stdio]", coreutilsServer.Args)
	}
	for _, name := range []string{"runtime.Dockerfile", "controller.Dockerfile", "verifier.Dockerfile"} {
		data := read(t, filepath.Join(root, "containers", name))
		if !regexp.MustCompile(`(?m)^FROM .+@sha256:[0-9a-f]{64}$`).MatchString(data) {
			t.Errorf("%s has an unpinned FROM", name)
		}
	}
	verifierDockerfile := read(t, filepath.Join(root, "containers", "verifier.Dockerfile"))
	for _, pkg := range []string{"curl", "git", "jq"} {
		if !regexp.MustCompile(`\b` + pkg + `\b`).MatchString(verifierDockerfile) {
			t.Errorf("verifier.Dockerfile must install %s for repository tests", pkg)
		}
	}
	for _, name := range []string{"nemotron.lock.json", "qwen.lock.json"} {
		data := read(t, filepath.Join(root, "models", name))
		if !regexp.MustCompile(`"gguf_revision": "latest"`).MatchString(data) {
			t.Errorf("%s does not track latest GGUF", name)
		}
		if !regexp.MustCompile(`"chat_template_revision": "latest"`).MatchString(data) {
			t.Errorf("%s does not track latest chat template", name)
		}
		for _, forbidden := range []string{"\"sha256\":", "\"chat_template_sha256\":", "\"size_bytes\":"} {
			if strings.Contains(data, forbidden) {
				t.Errorf("%s must resolve %s during the image build", name, forbidden)
			}
		}
	}
}

func TestCoreutilsMCPTestScript(t *testing.T) {
	root := repositoryRoot(t)
	workspace := t.TempDir()
	mcpSrv, err := mcpserver.New(workspace, mcpserver.DefaultLimits(), log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("mcpserver.New: %v", err)
	}
	mcpHTTP := httptest.NewServer(mcpSrv.HTTPHandler(mcpserver.HTTPOptions{}))
	t.Cleanup(mcpHTTP.Close)

	callMCP := func(body string) mcpproto.Message {
		req, err := http.NewRequest(http.MethodPost, mcpHTTP.URL+mcpserver.DefaultHTTPPath, strings.NewReader(body))
		if err != nil {
			t.Fatalf("new mcp request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do mcp request: %v", err)
		}
		defer resp.Body.Close()
		var msg mcpproto.Message
		if err := json.NewDecoder(resp.Body).Decode(&msg); err != nil {
			t.Fatalf("decode mcp response: %v", err)
		}
		return msg
	}

	var turn atomic.Int32
	fakeLlama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/tools":
			msg := callMCP(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
			var listed mcpproto.ListToolsResult
			if err := json.Unmarshal(msg.Result, &listed); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			out := make([]map[string]any, 0, len(listed.Tools))
			for _, tool := range listed.Tools {
				out = append(out, map[string]any{
					"tool": "coreutils_" + tool.Name,
					"definition": map[string]any{
						"type": "function",
						"function": map[string]any{
							"name":        "coreutils_" + tool.Name,
							"description": tool.Description,
							"parameters":  tool.InputSchema,
						},
					},
				})
			}
			_ = json.NewEncoder(w).Encode(out)

		case r.Method == http.MethodPost && r.URL.Path == "/tools":
			var req struct {
				Tool   string          `json:"tool"`
				Params json.RawMessage `json:"params"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			toolName := strings.TrimPrefix(req.Tool, "coreutils_")
			rpcReq, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      2,
				"method":  "tools/call",
				"params": map[string]any{
					"name":      toolName,
					"arguments": req.Params,
				},
			})
			msg := callMCP(string(rpcReq))
			var result mcpproto.CallToolResult
			_ = json.Unmarshal(msg.Result, &result)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"plain_text_response": result.Text(),
			})

		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			n := turn.Add(1)
			var resp map[string]any
			switch n {
			case 1:
				resp = map[string]any{
					"choices": []map[string]any{{
						"finish_reason": "tool_calls",
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{
								{
									"id":   "call_1",
									"type": "function",
									"function": map[string]any{
										"name":      "coreutils_grep",
										"arguments": `{"path":"src/secret.txt","pattern":"TOKEN="}`,
									},
								},
								{
									"id":   "call_2",
									"type": "function",
									"function": map[string]any{
										"name":      "coreutils_cat",
										"arguments": `{"path":"items.txt"}`,
									},
								},
							},
						},
					}},
				}
			case 2:
				resp = map[string]any{
					"choices": []map[string]any{{
						"finish_reason": "tool_calls",
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{{
								"id":   "call_3",
								"type": "function",
								"function": map[string]any{
									"name":      "coreutils_coreutils_run",
									"arguments": `{"command":"sort","stdin":"cherry\napple\nbanana\n"}`,
								},
							}},
						},
					}},
				}
			case 3:
				resp = map[string]any{
					"choices": []map[string]any{{
						"finish_reason": "tool_calls",
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{{
								"id":   "call_4",
								"type": "function",
								"function": map[string]any{
									"name":      "coreutils_write_file",
									"arguments": `{"path":"result.txt","content":"TOKEN=GOS-4242\napple\nbanana\ncherry\n","overwrite":true}`,
								},
							}},
						},
					}},
				}
			default:
				resp = map[string]any{
					"choices": []map[string]any{{
						"finish_reason": "stop",
						"message": map[string]any{
							"role":    "assistant",
							"content": "Wrote result.txt with the token and sorted items.",
						},
					}},
				}
			}
			var buf bytes.Buffer
			_ = json.NewEncoder(&buf).Encode(resp)
			_, _ = w.Write(buf.Bytes())

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fakeLlama.Close)

	script := filepath.Join(root, "scripts", "test-coreutils-mcp.sh")
	cmd := exec.Command("bash", script, "ghcr.io/groovy-sky/gossoon-qwen:latest", "qwen")
	cmd.Env = append(os.Environ(),
		"GOSSOON_TEST_ENDPOINT="+fakeLlama.URL,
		"GOSSOON_TEST_WORKSPACE="+workspace,
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("test-coreutils-mcp.sh failed: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "All coreutils MCP functional and confinement evaluations passed.") {
		t.Fatalf("unexpected script output:\n%s", output)
	}
}

func TestEvalSpeedWorkflow(t *testing.T) {
	root := repositoryRoot(t)
	workflow := read(t, filepath.Join(root, ".github", "workflows", "eval-speed.yml"))
	for _, required := range []string{
		"workflow_dispatch:",
		`default: "q35-9b-mtp"`,
		`default: "roman semver wordcount"`,
		"contents: read",
		"packages: read",
		"persist-credentials: false",
	} {
		if !strings.Contains(workflow, required) {
			t.Errorf("eval-speed.yml missing %q", required)
		}
	}
	match := regexp.MustCompile(`(?s)- name: Same prompts, four server setups\n        run: \|\n(.*?)\n      - uses: actions/upload-artifact`).FindStringSubmatch(workflow)
	if match == nil {
		t.Fatal("benchmark script not found in eval-speed.yml")
	}
	script := match[1]

	workDir := t.TempDir()
	for _, link := range []string{"eval", "scripts"} {
		if err := os.Symlink(filepath.Join(root, link), filepath.Join(workDir, link)); err != nil {
			t.Fatalf("symlink %s: %v", link, err)
		}
	}

	bin := t.TempDir()
	dockerLog := filepath.Join(workDir, "docker.log")
	writeExecutable(t, filepath.Join(bin, "docker"), `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$FAKE_DOCKER_LOG"
case "$1" in
  run) exit 0 ;;
  inspect) printf 'true\n' ;;
  logs) printf 'fake server log\n' ;;
  rm) exit 0 ;;
  *) exit 1 ;;
esac
`)

	var calls atomic.Int32
	fakeLlama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
		case "/v1/chat/completions":
			var req struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
				Temperature        float64        `json:"temperature"`
				Seed               int            `json:"seed"`
				MaxTokens          int            `json:"max_tokens"`
				ChatTemplateKwargs map[string]any `json:"chat_template_kwargs"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if req.Temperature != 0.3 || req.Seed != 1 || req.MaxTokens != 1024 {
				t.Errorf("unexpected sampling params: temp=%v seed=%d max_tokens=%d", req.Temperature, req.Seed, req.MaxTokens)
			}
			if think, ok := req.ChatTemplateKwargs["enable_thinking"].(bool); !ok || think {
				t.Errorf("enable_thinking = %v, want false", req.ChatTemplateKwargs["enable_thinking"])
			}
			n := calls.Add(1)
			if len(req.Messages) != 1 || req.Messages[0].Role != "user" {
				t.Errorf("call %d: unexpected messages: %+v", n, req.Messages)
			} else {
				content := req.Messages[0].Content
				isRewrite := n%2 == 0
				hasRewriteHint := strings.Contains(content, "Add a doc comment to every function and send the whole file:")
				if hasRewriteHint != isRewrite {
					t.Errorf("call %d: rewrite hint=%t, want %t", n, hasRewriteHint, isRewrite)
				}
				if isRewrite && !strings.Contains(content, "package roman") {
					t.Errorf("call %d: rewrite prompt missing solution source", n)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{"role": "assistant", "content": "ok"},
				}},
				"timings": map[string]any{
					"predicted_n":          128,
					"predicted_per_second": 6.789,
					"draft_n":              40,
					"draft_n_accepted":     25,
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fakeLlama.Close)

	summaryPath := filepath.Join(workDir, "summary.md")
	cmd := exec.Command("bash", "-euo", "pipefail", "-c", script)
	cmd.Dir = workDir
	cmd.Env = append(os.Environ(),
		"PATH="+bin+":"+os.Getenv("PATH"),
		"MODEL=q35-9b-mtp",
		"TASKS=roman",
		"GITHUB_REPOSITORY_OWNER=groovy-sky",
		"GITHUB_STEP_SUMMARY="+summaryPath,
		"MODEL_URL="+fakeLlama.URL,
		"FAKE_DOCKER_LOG="+dockerLog,
		"GOSSOON_MODEL_POLL_INTERVAL_SECONDS=0",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("eval-speed script failed: %v\n%s", err, output)
	}

	if got := calls.Load(); got != 8 {
		t.Fatalf("completion calls = %d, want 8", got)
	}

	dockerCalls := read(t, dockerLog)
	summary := read(t, summaryPath)
	wantImage := "ghcr.io/groovy-sky/gossoon-eval-model:q35-9b-mtp-9716a636ee4b"
	for _, setup := range []string{"none", "draft-mtp", "ngram-mod", "draft-mtp,ngram-mod"} {
		wantRun := fmt.Sprintf("run -d --name model --network=host %s --spec-type %s --spec-draft-n-max 6", wantImage, setup)
		if !strings.Contains(dockerCalls, wantRun) {
			t.Errorf("docker log missing %q:\n%s", wantRun, dockerCalls)
		}
		if _, err := os.Stat(filepath.Join(workDir, "results", "server-"+setup+".log")); err != nil {
			t.Errorf("missing server log for %s: %v", setup, err)
		}
		for _, kind := range []string{"new", "rewrite"} {
			wantRow := fmt.Sprintf("| %s | roman | %s | 128 | 6.79 | 40 | 25 |", setup, kind)
			if !strings.Contains(summary, wantRow) {
				t.Errorf("summary missing %q:\n%s", wantRow, summary)
			}
			if _, err := os.Stat(filepath.Join(workDir, "results", fmt.Sprintf("%s-roman-%s.json", setup, kind))); err != nil {
				t.Errorf("missing result json for %s/%s: %v", setup, kind, err)
			}
		}
	}

	// Reject invalid inputs before invoking docker.
	for _, tc := range []struct {
		name  string
		model string
		tasks string
	}{
		{"bad-model", "../escape", "roman"},
		{"bad-tasks", "q35-9b-mtp", "roman;id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badCmd := exec.Command("bash", "-euo", "pipefail", "-c", script)
			badCmd.Dir = workDir
			badCmd.Env = append(os.Environ(),
				"PATH="+bin+":"+os.Getenv("PATH"),
				"MODEL="+tc.model,
				"TASKS="+tc.tasks,
				"GITHUB_REPOSITORY_OWNER=groovy-sky",
				"GITHUB_STEP_SUMMARY="+filepath.Join(workDir, "bad-summary.md"),
				"MODEL_URL="+fakeLlama.URL,
				"FAKE_DOCKER_LOG="+filepath.Join(workDir, "bad-docker.log"),
			)
			if out, err := badCmd.CombinedOutput(); err == nil {
				t.Fatalf("expected %s to fail, succeeded with:\n%s", tc.name, out)
			}
			if _, err := os.Stat(filepath.Join(workDir, "bad-docker.log")); !os.IsNotExist(err) {
				t.Fatalf("invalid input %s must not invoke docker", tc.name)
			}
		})
	}
}
