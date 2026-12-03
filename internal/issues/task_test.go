package issues

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/groovy-sky/gossoon/internal/state"
)

func TestParseTaskSnapshotsIssueRequirements(t *testing.T) {
	event := Event{
		Action: "labeled",
		Issue: Issue{
			Number: 12,
			Title:  "ignored",
			Body:   "### Requirements\r\n\r\n- Add a greeter.\r\nPreserve current behavior.\r\n",
			State:  "open",
		},
		Repository: struct {
			FullName string `json:"full_name"`
		}{FullName: "owner/repo"},
	}
	snapshot, data, err := ParseTask(event, strings.Repeat("a", 40), Limits{
		MaxRequirements: 4, MaxRequirementBytes: 100, MaxTaskBytes: 1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Task.TaskID != "issue-12" {
		t.Fatalf("task_id = %q", snapshot.Task.TaskID)
	}
	guid, _ := state.IssueGUID("owner/repo", 12)
	if snapshot.JobGUID != guid {
		t.Fatalf("job_guid = %q, want %q", snapshot.JobGUID, guid)
	}
	if len(snapshot.Task.Requirements) != 2 ||
		snapshot.Task.Requirements[1] != "Preserve current behavior." {
		t.Fatalf("requirements = %#v", snapshot.Task.Requirements)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["attachments"]; ok {
		t.Fatal("task snapshot must omit attachments")
	}
}

func TestParseTaskEnforcesRequirementCaps(t *testing.T) {
	event := Event{
		Issue: Issue{Number: 1, Body: "### Requirements\n\nfirst\nsecond\n"},
		Repository: struct {
			FullName string `json:"full_name"`
		}{FullName: "owner/repo"},
	}
	limits := Limits{MaxRequirements: 1, MaxRequirementBytes: 100, MaxTaskBytes: 1000}
	if _, _, err := ParseTask(event, "abc", limits); err == nil {
		t.Fatal("expected requirement-count failure")
	}
	limits.MaxRequirements = 2
	limits.MaxRequirementBytes = 3
	if _, _, err := ParseTask(event, "abc", limits); err == nil {
		t.Fatal("expected requirement-size failure")
	}
}

func TestReadEventIgnoresUntrustedEventFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(path, []byte(`{
		"action":"labeled",
		"issue":{"number":9,"state":"open","body":"### Requirements\n\nwork","unknown":"ignored"},
		"sender":{"login":"octocat","extra":true},
		"label":{"name":"gossoon:plan"},
		"repository":{"full_name":"owner/repo"},
		"unknown":true
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	event, err := ReadEvent(path)
	if err != nil {
		t.Fatal(err)
	}
	if event.Issue.Number != 9 || event.Sender.Login != "octocat" {
		t.Fatalf("event = %#v", event)
	}
}
