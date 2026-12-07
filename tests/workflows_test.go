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
	"testing"

	"github.com/groovy-sky/gossoon/internal/controller"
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
		{"ghcr.io/groovy-sky/gossoon-nemotron:latest", true},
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
		"agent-planner.yml", "agent-doer.yml", "agent-watchdog.yml",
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
	buildTag := strings.Index(model, "gossoon-${{ inputs.model }}:${{ steps.lock.outputs.tag }}-${{ github.sha }}")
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

func TestWorkflowsWaitForModelReadiness(t *testing.T) {
	root := repositoryRoot(t)
	for _, tc := range []struct {
		path  string
		call  string
		count int
	}{
		{".github/workflows/agent-planner.yml", `bash scripts/wait-for-model.sh "$model_container"`, 2},
		{".github/workflows/agent-doer.yml", `bash control/scripts/wait-for-model.sh "$model_container"`, 1},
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
	}{
		{"agent-planner.yml", 3},
		{"agent-doer.yml", 2},
		{"verify-candidate.yml", 1},
	} {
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
	for _, role := range []string{"planner", "contract-reviewer", "implementation-reviewer", "executor"} {
		var profile struct {
			MaxOutputTokens int `json:"max_output_tokens"`
			TimeoutSeconds  int `json:"timeout_seconds"`
		}
		if err := json.Unmarshal([]byte(read(t, filepath.Join(root, "profiles", role+".json"))), &profile); err != nil {
			t.Fatal(err)
		}
		// Non-streaming CPU generation must be allowed to reach max_output_tokens at about 6 tokens/s.
		if profile.TimeoutSeconds*6 < profile.MaxOutputTokens || profile.TimeoutSeconds > limits.InferenceTimeoutSeconds {
			t.Errorf("%s timeout %ds does not fit %d output tokens within limit %ds", role, profile.TimeoutSeconds, profile.MaxOutputTokens, limits.InferenceTimeoutSeconds)
		}
		timeouts[role] = profile.TimeoutSeconds
	}
	const readinessSeconds = 600
	for _, tc := range []struct {
		workflow string
		seconds  int
	}{
		{"agent-planner.yml", readinessSeconds + timeouts["planner"] + timeouts["contract-reviewer"]},
		{"agent-doer.yml", readinessSeconds + timeouts["executor"]},
	} {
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
		name   string
		lock   string
		tag    string
		sha256 string
	}{
		{"nemotron", read(t, filepath.Join(root, "models", "nemotron.lock.json")), "q4-k-m", "be5d9a656a51922f24f1f09a759cebb694e1f5d9728bf0ef9f8c972c5a0b5ef2"},
		{"qwen", read(t, filepath.Join(root, "models", "qwen.lock.json")), "q4-k-m", ""},
		{"missing-quantization", `{}`, "", ""},
		{"empty-quantization", `{"quantization":""}`, "", ""},
		{"invalid-quantization", `{"quantization":"Q4/K/M"}`, "", ""},
		{"oversized-quantization", `{"quantization":"` + strings.Repeat("a", 88) + `"}`, "", ""},
		{"malformed-json", `{`, "", ""},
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
			if !strings.Contains("\n"+got, "\nsha256="+tc.sha256+"\n") {
				t.Errorf("unexpected checksum output for %s: %s", tc.name, got)
			}
		})
	}
}

func TestModelLockInputValidation(t *testing.T) {
	root := repositoryRoot(t)
	workflow := read(t, filepath.Join(root, ".github", "workflows", "build-model.yml"))
	match := regexp.MustCompile(`(?s)- name: Validate GHCR runtime reference and model inputs.*?        run: \|\n(.*?)\n      - name: Disk hygiene`).FindStringSubmatch(workflow)
	if match == nil {
		t.Fatal("model input validation script not found")
	}
	assets, err := controller.Load(root)
	if err != nil {
		t.Fatalf("load repository assets: %v", err)
	}
	if got := assets.ModelLocks["qwen"].GGUFRevision; got != "main" {
		t.Fatalf("qwen GGUF revision = %q, want main", got)
	}
	if got := assets.ModelLocks["qwen"].ChatTemplateRevision; got != "main" {
		t.Fatalf("qwen chat template revision = %q, want main", got)
	}
	if got := assets.ModelLocks["qwen"].SHA256; got != "" {
		t.Fatalf("qwen GGUF checksum = %q, want empty", got)
	}
	if got := assets.ModelLocks["qwen"].ChatTemplateSHA256; got != "" {
		t.Fatalf("qwen chat template checksum = %q, want empty", got)
	}
	if got := assets.ModelLocks["nemotron"].SHA256; !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(got) {
		t.Fatalf("nemotron GGUF checksum = %q, want valid checksum", got)
	}
	if got := assets.ModelLocks["nemotron"].ChatTemplateSHA256; !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(got) {
		t.Fatalf("nemotron chat template checksum = %q, want valid checksum", got)
	}

	for _, model := range []string{"nemotron", "qwen"} {
		t.Run(model, func(t *testing.T) {
			cmd := exec.Command("bash", "-e", "-c", match[1])
			cmd.Dir = root
			cmd.Env = append(os.Environ(),
				"LOCK=models/"+model+".lock.json",
				"RUNTIME=ghcr.io/groovy-sky/gossoon-runtime:latest",
				"MODEL="+model,
			)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("model validation failed: %v: %s", err, output)
			}
		})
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
	for _, name := range []string{"agent-planner.yml", "agent-doer.yml"} {
		data := read(t, filepath.Join(root, ".github", "workflows", name))
		for _, required := range []string{
			"issues:\n    types: [labeled]",
			"resolve:",
			"resolve-issue",
			"concurrency:",
			"environment: gossoon-persist",
			"ref: main",
			"persist-credentials: false",
			"persist-and-signal:",
		} {
			if !strings.Contains(data, required) {
				t.Errorf("%s missing %q", name, required)
			}
		}
		if strings.Contains(data, "workflow_dispatch:") {
			t.Errorf("%s still accepts workflow dispatch", name)
		}
		if strings.Count(data, "actions/create-github-app-token@") != 1 {
			t.Errorf("%s must mint the App token only in persistence", name)
		}
		resolveEnd := strings.Index(data, "\n  infer:")
		resolve := data[:resolveEnd]
		if strings.Contains(resolve, "GOSSOON_APP_PRIVATE_KEY") || strings.Contains(resolve, "actions/create-github-app-token@") {
			t.Errorf("%s resolve job receives persistence credentials", name)
		}
	}
	planner := read(t, filepath.Join(root, ".github", "workflows", "agent-planner.yml"))
	for _, label := range []string{"gossoon:plan", "gossoon:approved", "gossoon:review"} {
		if !strings.Contains(planner, label) {
			t.Errorf("agent planner missing %s trigger", label)
		}
	}
	if !strings.Contains(planner, "format('gossoon-issue-{0}', github.event.issue.number)") {
		t.Error("planner concurrency is not issue-scoped for its labels")
	}
	doer := read(t, filepath.Join(root, ".github", "workflows", "agent-doer.yml"))
	if !strings.Contains(doer, "github.event.label.name == 'gossoon:do'") {
		t.Error("doer is not gated by gossoon:do")
	}
	for _, data := range []string{planner, doer} {
		for _, forbidden := range []string{
			"inputs.task_id", "inputs.job_guid", "github.event.issue.body",
			"github.event.issue.title", "workflow_dispatch:",
		} {
			if strings.Contains(data, forbidden) {
				t.Errorf("agent workflow contains forbidden handoff input %q", forbidden)
			}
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
		"gossoon:plan", "gossoon:approved", "gossoon:do",
		"gossoon:review", "gossoon:done", "gossoon:blocked",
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

func TestModelImageSourcePolicy(t *testing.T) {
	root := repositoryRoot(t)
	model := read(t, filepath.Join(root, "containers", "model.Dockerfile"))
	for _, required := range []string{
		`"--ctx-size"`, `"16384"`,
		`/usr/local/bin/coreutils-mcp`,
		`"--mcp-servers-config"`, `"/etc/gossoon/mcp-servers.json"`,
		`"--allow-unauthenticated-tools"`,
	} {
		if !strings.Contains(model, required) {
			t.Errorf("model.Dockerfile does not configure %s", required)
		}
	}
	if strings.Contains(model, `test -n "${MODEL_SHA256}"`) {
		t.Error("model.Dockerfile must allow an unpinned latest model")
	}
	if !strings.Contains(model, `{ test -z "${MODEL_SHA256}" || echo "${MODEL_SHA256}  /models/model.gguf" | sha256sum --check -; }`) {
		t.Error("model.Dockerfile must verify a checksum only when one is configured")
	}
	runtime := read(t, filepath.Join(root, "containers", "runtime.Dockerfile"))
	for _, required := range []string{`/usr/local/bin/coreutils-mcp`, `./cmd/coreutils-mcp`, `/etc/gossoon/mcp-servers.json`} {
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
	nemotron := read(t, filepath.Join(root, "models", "nemotron.lock.json"))
	if !regexp.MustCompile(`"sha256": "[0-9a-f]{64}"`).MatchString(nemotron) {
		t.Error("nemotron.lock.json has no model checksum")
	}
	if !regexp.MustCompile(`"chat_template_sha256": "[0-9a-f]{64}"`).MatchString(nemotron) {
		t.Error("nemotron.lock.json has no chat template checksum")
	}
	qwen := read(t, filepath.Join(root, "models", "qwen.lock.json"))
	if strings.Contains(qwen, `"sha256"`) || strings.Contains(qwen, `"chat_template_sha256"`) {
		t.Error("qwen.lock.json must not pin latest model contents")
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
