package issues

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	gh "github.com/groovy-sky/gossoon/internal/github"
	"github.com/groovy-sky/gossoon/internal/state"
)

func plannerEvent(label string) Event {
	event := Event{
		Action: "labeled",
		Issue:  Issue{Number: 12, State: "open"},
		Label:  Label{Name: label},
		Sender: User{Login: "maintainer"},
		Repository: struct {
			FullName string `json:"full_name"`
		}{FullName: "owner/repo"},
	}
	return event
}

func TestResolvePlanRequiresAuthorizedSender(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch r.URL.Path {
		case "/repos/owner/repo/issues/12":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 12, "state": "open"})
		case "/repos/owner/repo/collaborators/maintainer/permission":
			_ = json.NewEncoder(w).Encode(map[string]any{"permission": "triage"})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	result, err := Resolve(context.Background(), gh.Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}, plannerEvent("gossoon:plan"), "agent", []string{"maintain", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Proceed || requests != 2 {
		t.Fatalf("result = %+v requests=%d", result, requests)
	}
}

func TestResolveApprovedRequiresMatchingState(t *testing.T) {
	event := plannerEvent("gossoon:approved")
	guid, _ := state.IssueGUID(event.Repository.FullName, event.Issue.Number)
	checkpoint, _ := state.New("issue-12", guid, "main-sha")
	checkpoint.IssueNumber = 12
	checkpoint.Phase = state.AwaitingApproval
	data, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/issues/12":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 12, "state": "open"})
		case "/repos/owner/repo/collaborators/maintainer/permission":
			_ = json.NewEncoder(w).Encode(map[string]any{"permission": "maintain"})
		case "/repos/owner/repo/git/ref/heads/gossoon/state/" + guid:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": map[string]any{"sha": "state-sha"},
			})
		case "/repos/owner/repo/contents/state.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(data),
			})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	result, err := Resolve(context.Background(), gh.Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}, event, "agent", []string{"maintain", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Proceed || result.Action != "work" || result.StateSHA != "state-sha" || result.Step != 1 {
		t.Fatalf("result = %+v", result)
	}
}

func TestResolveStatePushTriggersNextStepAndIgnoresOtherPhases(t *testing.T) {
	guid, _ := state.IssueGUID("owner/repo", 12)
	makePushEvent := func(after string) Event {
		return Event{
			Ref:   "refs/heads/gossoon/state/" + guid,
			After: after,
			Repository: struct {
				FullName string `json:"full_name"`
			}{FullName: "owner/repo"},
		}
	}

	checkpoint, _ := state.New("issue-12", guid, "main-sha")
	checkpoint.IssueNumber = 12
	checkpoint.Phase = state.Implementing
	checkpoint.Step = 1
	checkpoint.TotalSteps = 3
	stateSHA := "1111111111111111111111111111111111111111"

	currentPhase := state.Implementing
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/issues/12":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 12, "state": "open"})
		case "/repos/owner/repo/git/ref/heads/gossoon/state/" + guid:
			_ = json.NewEncoder(w).Encode(map[string]any{"object": map[string]any{"sha": stateSHA}})
		case "/repos/owner/repo/contents/state.json":
			cp := *checkpoint
			cp.Phase = currentPhase
			data, _ := json.Marshal(cp)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(data),
			})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := gh.Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}

	// IMPLEMENTING with step 1/3 triggers step 2.
	res, err := Resolve(context.Background(), client, makePushEvent(stateSHA), "agent", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Proceed || res.Action != "work" || res.Step != 2 || res.IssueNumber != 12 {
		t.Fatalf("unexpected push resolution: %+v", res)
	}

	// AWAITING_APPROVAL and COMPLETE are no-ops.
	for _, phase := range []state.Phase{state.AwaitingApproval, state.Complete} {
		currentPhase = phase
		res, err = Resolve(context.Background(), client, makePushEvent(stateSHA), "agent", nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.Proceed {
			t.Fatalf("phase %s should not trigger work: %+v", phase, res)
		}
	}

	// gossoon:step-2 label from GitHub App bot triggers step 2; wrong step number is a no-op.
	currentPhase = state.Implementing
	botEvent := plannerEvent("gossoon:step-2")
	botEvent.Sender = User{Login: "gossoon-controller[bot]"}
	res, err = Resolve(context.Background(), client, botEvent, "agent", []string{"maintain", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Proceed || res.Action != "work" || res.Step != 2 {
		t.Fatalf("unexpected gossoon:step-2 resolution: %+v", res)
	}
	wrongStep := plannerEvent("gossoon:step-3")
	wrongStep.Sender = User{Login: "gossoon-controller[bot]"}
	res, err = Resolve(context.Background(), client, wrongStep, "agent", []string{"maintain", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Proceed {
		t.Fatalf("out-of-order gossoon:step-3 should not proceed: %+v", res)
	}
}

func TestResolveUnrelatedLabelIsNoOp(t *testing.T) {
	result, err := Resolve(context.Background(), gh.Client{}, plannerEvent("enhancement"), "agent", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Proceed {
		t.Fatal("unrelated label proceeded")
	}
}

func TestResolveApprovedRejectsUnauthorizedSender(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch r.URL.Path {
		case "/repos/owner/repo/issues/12":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 12, "state": "open"})
		case "/repos/owner/repo/collaborators/maintainer/permission":
			_ = json.NewEncoder(w).Encode(map[string]any{"permission": "write"})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer server.Close()
	result, err := Resolve(context.Background(), gh.Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}, plannerEvent("gossoon:approved"), "agent", []string{"maintain", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Proceed || requests != 2 {
		t.Fatalf("result = %+v requests=%d", result, requests)
	}
}

func TestResolveOutOfOrderPhaseIsNoOp(t *testing.T) {
	event := plannerEvent("gossoon:approved")
	guid, _ := state.IssueGUID(event.Repository.FullName, event.Issue.Number)
	checkpoint, _ := state.New("issue-12", guid, "main-sha")
	checkpoint.IssueNumber = 12
	checkpoint.Phase = state.Implementing
	data, _ := json.Marshal(checkpoint)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/issues/12":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 12, "state": "open"})
		case "/repos/owner/repo/collaborators/maintainer/permission":
			_ = json.NewEncoder(w).Encode(map[string]any{"permission": "admin"})
		case "/repos/owner/repo/git/ref/heads/gossoon/state/" + guid:
			_ = json.NewEncoder(w).Encode(map[string]any{"object": map[string]any{"sha": "sha"}})
		case "/repos/owner/repo/contents/state.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(data),
			})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer server.Close()
	result, err := Resolve(context.Background(), gh.Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}, event, "agent", []string{"maintain", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Proceed {
		t.Fatal("out-of-order label proceeded")
	}
}

func TestResolveAutoLabelRequiresMaintainerAndFreshState(t *testing.T) {
	event := plannerEvent("gossoon:auto")
	guid, _ := state.IssueGUID(event.Repository.FullName, event.Issue.Number)
	stateExists := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/issues/12":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 12, "state": "open"})
		case "/repos/owner/repo/collaborators/maintainer/permission":
			_ = json.NewEncoder(w).Encode(map[string]any{"permission": "maintain"})
		case "/repos/owner/repo/git/ref/heads/gossoon/state/" + guid:
			if stateExists {
				_ = json.NewEncoder(w).Encode(map[string]any{"object": map[string]any{"sha": "existing-sha"}})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := gh.Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}
	result, err := Resolve(context.Background(), client, event, "agent", []string{"maintain", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Proceed || result.Action != "auto" || result.JobGUID != guid {
		t.Fatalf("unexpected auto resolution: %+v", result)
	}

	stateExists = true
	result, err = Resolve(context.Background(), client, event, "agent", []string{"maintain", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Proceed {
		t.Fatalf("expected gossoon:auto to skip when state branch already exists: %+v", result)
	}
}
