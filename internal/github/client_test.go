package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDispatchAlwaysUsesMainAndAllowedWorkflow(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/actions/workflows/agent-doer.yml/dispatches" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client := Client{Owner: "o", Repository: "r", Token: "token", BaseURL: server.URL, HTTPClient: server.Client()}
	err := client.Dispatch(context.Background(), "agent-doer.yml", "task", "job", "sha", "key")
	if err != nil {
		t.Fatal(err)
	}
	if body["ref"] != "main" {
		t.Fatalf("ref = %v", body["ref"])
	}
	if err := client.Dispatch(context.Background(), "candidate.yml", "task", "job", "sha", "key"); err == nil {
		t.Fatal("expected disallowed workflow to fail")
	}
}

func TestCommitFilesRejectsMovedRefWithoutCreatingCommit(t *testing.T) {
	commits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ref":    "refs/heads/gossoon/state/job",
				"object": map[string]any{"sha": "new", "type": "commit"},
			})
		case http.MethodPost:
			commits++
		default:
			w.WriteHeader(http.StatusNoContent)
		}

	}))
	defer server.Close()
	client := Client{Owner: "o", Repository: "r", Token: "token", BaseURL: server.URL, HTTPClient: server.Client()}
	_, err := client.CommitFiles(context.Background(), "gossoon/state/job", "old", "message", []File{{Path: "state.json", Content: []byte("{}")}})
	if err == nil {
		t.Fatal("expected stale ref to fail")
	}
	if commits != 0 {
		t.Fatalf("unexpected commits = %d", commits)
	}
}

func TestCreateOrphanBranchUsesRootCommit(t *testing.T) {
	var commitBody map[string]any
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch requests {
		case 1:
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": "tree-sha"})
		case 2:
			_ = json.NewDecoder(r.Body).Decode(&commitBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": "commit-sha"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ref": "refs/heads/gossoon/state/job"})
		}
	}))
	defer server.Close()
	client := Client{Owner: "o", Repository: "r", Token: "token", BaseURL: server.URL, HTTPClient: server.Client()}
	sha, err := client.CreateOrphanBranch(context.Background(), "gossoon/state/job", "root", []File{{Path: "state.json", Content: []byte("{}")}})
	if err != nil {
		t.Fatal(err)
	}
	parents, ok := commitBody["parents"].([]any)
	if !ok || len(parents) != 0 {
		t.Fatalf("parents = %#v", commitBody["parents"])
	}
	if sha != "commit-sha" {
		t.Fatalf("sha = %s", sha)
	}
}
