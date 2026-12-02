package tests

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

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
			"concurrency:",
			"environment: gossoon-persist",
			"ref: main",
			"persist-credentials: false",
		} {
			if !strings.Contains(data, required) {
				t.Errorf("%s missing %q", name, required)
			}
		}
	}
	planner := read(t, filepath.Join(root, ".github", "workflows", "agent-planner.yml"))
	if !strings.Contains(planner, "group: gossoon-${{ inputs.action == 'start' && inputs.task_file || inputs.job_guid }}") {
		t.Error("agent planner does not use task-file concurrency for starts")
	}
	optionalPlannerKey := regexp.MustCompile(`(?s)idempotency_key:\s*\n\s*description:[^\n]*\n\s*required: false\s*\n\s*type: string`)
	if !optionalPlannerKey.MatchString(planner) {
		t.Error("agent planner idempotency key must be optional for manual starts")
	}
	for _, required := range []string{
		`if [ "$ACTION" != start ]; then`,
		`if [ "$ACTION" = approve ]; then`,
	} {
		if !strings.Contains(planner, required) {
			t.Errorf("agent planner missing conditional idempotency validation %q", required)
		}
	}
	doer := read(t, filepath.Join(root, ".github", "workflows", "agent-doer.yml"))
	if !strings.Contains(doer, "group: gossoon-${{ inputs.job_guid }}") {
		t.Error("agent doer does not require authoritative job GUID")
	}
	requiredDoerKey := regexp.MustCompile(`(?s)idempotency_key:\s*\n\s*required: true\s*\n\s*type: string`)
	if !requiredDoerKey.MatchString(doer) {
		t.Error("agent doer must keep the idempotency key required")
	}
	verifier := read(t, filepath.Join(root, ".github", "workflows", "verify-candidate.yml"))
	for _, required := range []string{"permissions: {}", "--network=none", "--cap-drop=ALL", "token: \"\""} {
		if !strings.Contains(verifier, required) {
			t.Errorf("verify-candidate.yml missing %q", verifier)
		}
	}
}

func TestTaskMenuIsGeneratedThroughReviewedWorkflow(t *testing.T) {
	root := repositoryRoot(t)
	planner := read(t, filepath.Join(root, ".github", "workflows", "agent-planner.yml"))
	for _, required := range []string{
		"type: choice",
		"# gossoon-task-options-begin",
		"# gossoon-task-options-end",
	} {
		if !strings.Contains(planner, required) {
			t.Errorf("agent-planner.yml missing %q", required)
		}
	}
	sync := read(t, filepath.Join(root, ".github", "workflows", "sync-task-menu.yml"))
	for _, required := range []string{
		"environment: gossoon-workflow-sync",
		"gh pr create",
		"--base main",
		"actions/create-github-app-token@",
		"sync-task-menu --root .",
	} {
		if !strings.Contains(sync, required) {
			t.Errorf("sync-task-menu.yml missing %q", required)
		}
	}
	if strings.Contains(sync, "git push origin main") {
		t.Fatal("task menu workflow must not push directly to main")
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
	for _, name := range []string{"runtime.Dockerfile", "controller.Dockerfile", "verifier.Dockerfile"} {
		data := read(t, filepath.Join(root, "containers", name))
		if !regexp.MustCompile(`(?m)^FROM .+@sha256:[0-9a-f]{64}$`).MatchString(data) {
			t.Errorf("%s has an unpinned FROM", name)
		}
	}
	for _, name := range []string{"nemotron.lock.json", "qwen.lock.json"} {
		data := read(t, filepath.Join(root, "models", name))
		if !regexp.MustCompile(`"sha256": "[0-9a-f]{64}"`).MatchString(data) {
			t.Errorf("%s has no model checksum", name)
		}
		if !regexp.MustCompile(`"chat_template_sha256": "[0-9a-f]{64}"`).MatchString(data) {
			t.Errorf("%s has no chat template checksum", name)
		}
	}
}
