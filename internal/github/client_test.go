package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSwapPhaseLabelRemovesOldSignalBeforeAddingNewOne(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 7,
				"state":  "open",
				"labels": []any{
					map[string]any{"name": "gossoon:approved"},
					map[string]any{"name": "gossoon:done"},
					map[string]any{"name": "gossoon"},
				},
			})
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost:
			var body struct {
				Labels []string `json:"labels"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Labels) != 1 || body.Labels[0] != "gossoon:awaiting-approval" {
				t.Errorf("labels = %v", body.Labels)
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected", http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := Client{Owner: "o", Repository: "r", Token: "token", BaseURL: server.URL, HTTPClient: server.Client()}
	if err := client.SwapPhaseLabel(context.Background(), 7, "gossoon:awaiting-approval"); err != nil {
		t.Fatal(err)
	}
	if len(calls) < 4 {
		t.Fatalf("calls = %v", calls)
	}
	if calls[len(calls)-1] != "POST /repos/o/r/issues/7/labels" {
		t.Fatalf("label add was not final: %v", calls)
	}
	for _, call := range calls[1 : len(calls)-1] {
		if call != "DELETE /repos/o/r/issues/7/labels/gossoon:approved" &&
			call != "DELETE /repos/o/r/issues/7/labels/gossoon:done" {
			t.Errorf("unexpected signal call %q", call)
		}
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
