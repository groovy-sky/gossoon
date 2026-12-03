package github

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/groovy-sky/gossoon/internal/state"
)

func TestWatchdogCASAndResignalsStaleHandoff(t *testing.T) {
	guid, _ := state.IssueGUID("owner/repo", 12)
	oldSHA := strings.Repeat("a", 40)
	newSHA := strings.Repeat("b", 40)
	checkpoint, err := state.New("issue-12", guid, oldSHA)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.IssueNumber = 12
	checkpoint.Phase = state.DispatchDoer
	checkpoint.Step = 1
	checkpoint.AttemptCount = 1
	checkpoint.PendingDispatch = &state.PendingDispatch{
		Target:           "gossoon:do",
		Timestamp:        time.Now().Add(-time.Hour).UTC().Format(time.RFC3339),
		IdempotencyKey:   "handoff",
		ExpectedStateSHA: oldSHA,
		DispatchAttempts: 1,
	}
	stateData, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	refPatched := false
	finalLabel := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/matching-refs/heads/gossoon/state/":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"ref": "refs/heads/gossoon/state/" + guid, "object": map[string]any{"sha": oldSHA}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/contents/state.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(stateData),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/12":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 12, "state": "open",
				"labels": []any{map[string]any{"name": "gossoon:do"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/actions/runs":
			_ = json.NewEncoder(w).Encode(map[string]any{"workflow_runs": []any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/ref/heads/gossoon/state/"+guid:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ref":    "refs/heads/gossoon/state/" + guid,
				"object": map[string]any{"sha": oldSHA},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/commits/"+oldSHA:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sha": oldSHA, "tree": map[string]any{"sha": "tree"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/git/trees":
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": "new-tree"})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/git/commits":
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": newSHA})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/owner/repo/git/refs/heads/gossoon/state/"+guid:
			refPatched = true
			_ = json.NewEncoder(w).Encode(map[string]any{"ref": "updated"})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/12/comments":
			_ = json.NewEncoder(w).Encode([]any{})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/12/comments":
			if !refPatched {
				t.Error("status updated before CAS commit")
			}
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/repos/owner/repo/issues/12/labels/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/12/labels":
			if !refPatched {
				t.Error("label signaled before CAS commit")
			}
			finalLabel = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.RequestURI())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}
	results, err := client.ReconcileWatchdog(context.Background(), WatchdogOptions{
		StaleAfter: 20 * time.Minute, MaxDispatches: 3, Apply: true,
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Action != "resignaled" {
		t.Fatalf("results = %+v", results)
	}
	if !refPatched || !finalLabel {
		t.Fatalf("refPatched=%t finalLabel=%t", refPatched, finalLabel)
	}
}

func TestWatchdogBlocksClosedIssueWithoutPendingHandoff(t *testing.T) {
	guid, _ := state.IssueGUID("owner/repo", 4)
	oldSHA := strings.Repeat("c", 40)
	newSHA := strings.Repeat("d", 40)
	checkpoint, _ := state.New("issue-4", guid, oldSHA)
	checkpoint.IssueNumber = 4
	checkpoint.Phase = state.AwaitingApproval
	stateData, _ := json.Marshal(checkpoint)
	blocked := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/matching-refs/heads/gossoon/state/":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"ref": "refs/heads/gossoon/state/" + guid, "object": map[string]any{"sha": oldSHA}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/contents/state.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64", "content": base64.StdEncoding.EncodeToString(stateData),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/4":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 4, "state": "closed"})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/ref/heads/gossoon/state/"+guid:
			_ = json.NewEncoder(w).Encode(map[string]any{"object": map[string]any{"sha": oldSHA}})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/commits/"+oldSHA:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sha": oldSHA, "tree": map[string]any{"sha": "tree"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/git/trees":
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": "new-tree"})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/git/commits":
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": newSHA})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/owner/repo/git/refs/heads/gossoon/state/"+guid:
			blocked = true
			_ = json.NewEncoder(w).Encode(map[string]any{"ref": "updated"})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/4/comments":
			_ = json.NewEncoder(w).Encode([]any{})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/4/comments":
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/repos/owner/repo/issues/4/labels/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/4/labels":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.RequestURI())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}
	results, err := client.ReconcileWatchdog(context.Background(), WatchdogOptions{
		StaleAfter: 20 * time.Minute, MaxDispatches: 3, Apply: true,
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Action != "blocked" || !blocked {
		t.Fatalf("results=%+v blocked=%t", results, blocked)
	}
}
