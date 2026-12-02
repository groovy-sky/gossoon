package taskmenu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTask(t *testing.T, root, directory, id string) string {
	t.Helper()
	path := filepath.Join(root, "workspace", directory, "task.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := `{"task_id":"` + id + `","requirements":["R"],"source_revision":"abc"}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeWorkflow(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(root, ".github", "workflows", "agent-planner.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := `task_file:
  type: choice
  options:
    # gossoon-task-options-begin
    - "old.json"
    # gossoon-task-options-end
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSyncDiscoversTasksAndUpdatesOnlyMarkedOptions(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, "zeta", "zeta-task")
	writeTask(t, root, "alpha", "alpha-task")
	workflow := writeWorkflow(t, root)
	result, err := Sync(root, ".github/workflows/agent-planner.yml", false)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Changed || len(result.Tasks) != 2 {
		t.Fatalf("result = %#v", result)
	}
	data, err := os.ReadFile(workflow)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	alpha := strings.Index(content, "workspace/alpha/task.json")
	zeta := strings.Index(content, "workspace/zeta/task.json")
	if alpha == -1 || zeta == -1 || alpha >= zeta {
		t.Fatalf("options are not sorted: %s", content)
	}
	if strings.Contains(content, "old.json") || !strings.Contains(content, "type: choice") {
		t.Fatalf("unexpected workflow content: %s", content)
	}
	if _, err := Sync(root, ".github/workflows/agent-planner.yml", true); err != nil {
		t.Fatal(err)
	}
}

func TestSyncRejectsDuplicateTaskID(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, "one", "duplicate")
	writeTask(t, root, "two", "duplicate")
	_, err := Discover(root)
	if err == nil {
		t.Fatal("expected duplicate task_id to fail")
	}
}

func TestSyncCheckReportsStaleMenuWithoutWriting(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, "one", "one")
	workflow := writeWorkflow(t, root)
	before, err := os.ReadFile(workflow)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Sync(root, ".github/workflows/agent-planner.yml", true)
	if err == nil || !result.Changed {
		t.Fatal("expected stale menu to fail")
	}
	after, err := os.ReadFile(workflow)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("check mode changed workflow")
	}
}
