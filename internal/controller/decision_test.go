package controller

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/evidence"
	gh "github.com/groovy-sky/gossoon/internal/github"
	"github.com/groovy-sky/gossoon/internal/state"
)

func TestAcceptEvidenceRequiresChecksAndReview(t *testing.T) {
	report := evidence.Report{
		SchemaVersion: 1, CandidateRevision: "abc", ContractSHA256: "contract", Passed: true,
		Checks: []evidence.CheckResult{{ID: "go-test", ExitCode: 0}},
	}

	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, true, true); err != nil {
		t.Fatal(err)
	}
	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, false, true); err == nil {
		t.Fatal("expected review requirement")
	}
	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, true, false); err == nil {
		t.Fatal("expected protected path requirement")
	}
}

func TestMaterializeAcceptanceRejectsSymlinkParent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "outside"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(root, "workspace")); err != nil {
		t.Fatal(err)
	}
	contractPath := filepath.Join(root, "contract.json")
	contract := `{"schema_version":1,"task_id":"task","requirements":[{"id":"R","text":"x"}],"acceptance_tests":[{"id":"T","command_id":"go-test","requirement_ids":["R"],"step":1,"baseline":"pass"}],"test_files":[{"path":"workspace/test.go","content":"package x","command_id":"go-test","step":1}],"steps":[{"id":1,"summary":"x","editable_paths":["workspace"],"check_ids":["go-test"]}]}`
	if err := os.WriteFile(contractPath, []byte(contract), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MaterializeAcceptance(contractPath, root, 1); err == nil {
		t.Fatal("expected symlink parent to fail")
	}
}

func TestMaterializeAcceptanceHonorsStepActivation(t *testing.T) {
	root := t.TempDir()
	contractPath := filepath.Join(root, "contract.json")
	contract := `{"schema_version":1,"task_id":"task","requirements":[{"id":"R","text":"x"}],"acceptance_tests":[{"id":"T","command_id":"go-test","requirement_ids":["R"],"step":1,"baseline":"pass"}],"test_files":[{"path":"workspace/one_test.go","content":"package one","command_id":"go-test","step":1},{"path":"workspace/two_test.go","content":"package two","command_id":"go-test","step":2}],"steps":[{"id":1,"summary":"one","editable_paths":["workspace"],"check_ids":["go-test"]},{"id":2,"summary":"two","editable_paths":["workspace"],"check_ids":["go-test"]}]}`
	if !json.Valid([]byte(contract)) {
		t.Fatal("test contract is invalid JSON")
	}
	if err := os.WriteFile(contractPath, []byte(contract), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := MaterializeAcceptance(contractPath, root, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace", "one_test.go")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "workspace", "two_test.go")); !os.IsNotExist(err) {
		t.Fatalf("future-step test materialized: %v", err)
	}
}

func TestCompareProtectedTreesHandlesAbsentOptionalProtectedFiles(t *testing.T) {
	controlRoot := t.TempDir()
	candidateRoot := t.TempDir()
	for _, root := range []string{controlRoot, candidateRoot} {
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/test\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "policy"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "policy", "tools.json"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	protected := config.ProtectedPaths{
		ProtectedFiles:    []string{"go.mod", "go.sum"},
		ProtectedPrefixes: []string{"policy"},
	}

	if err := compareProtectedTrees(controlRoot, candidateRoot, protected); err != nil {
		t.Fatalf("expected absent go.sum in both trees to pass: %v", err)
	}

	if err := os.WriteFile(filepath.Join(candidateRoot, "go.sum"), []byte("rogue\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := compareProtectedTrees(controlRoot, candidateRoot, protected); err == nil {
		t.Fatal("expected candidate-created go.sum to be rejected")
	}
	if err := os.Remove(filepath.Join(candidateRoot, "go.sum")); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(candidateRoot, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(controlRoot, "go.mod"), filepath.Join(candidateRoot, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if err := compareProtectedTrees(controlRoot, candidateRoot, protected); err == nil {
		t.Fatal("expected symlinked protected file in candidate to be rejected")
	}

	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	assets, err := Load(repoRoot)
	if err != nil {
		t.Fatalf("load repository control assets: %v", err)
	}
	if err := compareProtectedTrees(repoRoot, repoRoot, assets.Protected); err != nil {
		t.Fatalf("repository protected trees comparison failed: %v", err)
	}
}

func TestValidateBaselineChecks(t *testing.T) {
	failGoTestContract := contracts.Contract{
		AcceptanceTests: []contracts.AcceptanceTest{
			{ID: "T1", CommandID: "go-test", RequirementIDs: []string{"R1"}, Step: 1, Baseline: "fail"},
		},
	}

	report := evidence.Report{
		Passed: false,
		Checks: []evidence.CheckResult{
			{ID: "go-test", ExitCode: 1},
			{ID: "go-vet", ExitCode: 1},
			{ID: "module-tidy-check", ExitCode: 0},
		},
	}
	if err := validateBaselineChecks(failGoTestContract, report); err != nil {
		t.Fatalf("expected go-vet compile failure alongside expected go-test baseline failure to pass: %v", err)
	}

	report.Checks[1].ExitCode = 0
	if err := validateBaselineChecks(failGoTestContract, report); err != nil {
		t.Fatalf("expected passing go-vet alongside expected go-test baseline failure to pass: %v", err)
	}

	timedOutVet := evidence.Report{
		Passed: false,
		Checks: []evidence.CheckResult{
			{ID: "go-test", ExitCode: 1},
			{ID: "go-vet", ExitCode: 124, TimedOut: true},
			{ID: "module-tidy-check", ExitCode: 0},
		},
	}
	if err := validateBaselineChecks(failGoTestContract, timedOutVet); err == nil {
		t.Fatal("expected timed-out go-vet to be rejected")
	}

	unexpectedTidyFail := evidence.Report{
		Passed: false,
		Checks: []evidence.CheckResult{
			{ID: "go-test", ExitCode: 1},
			{ID: "go-vet", ExitCode: 0},
			{ID: "module-tidy-check", ExitCode: 1},
		},
	}
	if err := validateBaselineChecks(failGoTestContract, unexpectedTidyFail); err == nil {
		t.Fatal("expected unexpected module-tidy-check failure to be rejected")
	}

	explicitVetPassContract := contracts.Contract{
		AcceptanceTests: []contracts.AcceptanceTest{
			{ID: "T1", CommandID: "go-test", RequirementIDs: []string{"R1"}, Step: 1, Baseline: "fail"},
			{ID: "T2", CommandID: "go-vet", RequirementIDs: []string{"R1"}, Step: 1, Baseline: "pass"},
		},
	}
	failedVet := evidence.Report{
		Passed: false,
		Checks: []evidence.CheckResult{
			{ID: "go-test", ExitCode: 1},
			{ID: "go-vet", ExitCode: 1},
			{ID: "module-tidy-check", ExitCode: 0},
		},
	}
	if err := validateBaselineChecks(explicitVetPassContract, failedVet); err == nil {
		t.Fatal("expected explicit go-vet baseline=pass to reject failed go-vet")
	}
}

func TestPersistEvaluationRecordsEvaluatedStepAndAttempt(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	jobGUID := "11111111-2222-5333-8444-555555555555"
	stateSHA := strings.Repeat("a", 40)
	candidateSHA := strings.Repeat("b", 40)
	newStateSHA := strings.Repeat("c", 40)

	contract := contracts.Contract{
		SchemaVersion: 1,
		TaskID:        "issue-7",
		Requirements:  []contracts.Requirement{{ID: "R1", Text: "req"}},
		AcceptanceTests: []contracts.AcceptanceTest{
			{ID: "T1", CommandID: "go-test", RequirementIDs: []string{"R1"}, Step: 1, Baseline: "fail"},
		},
		TestFiles: []contracts.TestFile{
			{Path: "workspace/fixture/a_test.go", Content: "package fixture\n", CommandID: "go-test", Step: 1},
		},
		Steps: []contracts.Step{
			{ID: 1, Summary: "step 1", EditablePaths: []string{"workspace/fixture"}, CheckIDs: []string{"go-test"}},
		},
	}
	contractData, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	contractHash := evidence.HashBytes(contractData)

	checkpoint, err := state.New("issue-7", jobGUID, candidateSHA)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.Phase = state.DispatchPlanner
	checkpoint.Step = 1
	checkpoint.TotalSteps = 1
	checkpoint.AttemptCount = 2
	checkpoint.ContractRevision = 1
	checkpoint.ContractSHA256 = contractHash
	checkpoint.CandidateRevision = candidateSHA
	checkpoint.IssueNumber = 7
	stateData, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}

	var committedPaths []string
	stateUpdated := false
	lastIssueCall := ""
	pullRequestCreated := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/ref/heads/gossoon/state/"+jobGUID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ref":    "refs/heads/gossoon/state/" + jobGUID,
				"object": map[string]any{"sha": stateSHA, "type": "commit"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/contents/state.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(stateData),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/contents/contract.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(contractData),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/commits/"+stateSHA:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sha":  stateSHA,
				"tree": map[string]any{"sha": strings.Repeat("d", 40)},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/git/trees":
			var req struct {
				Tree []struct {
					Path string `json:"path"`
				} `json:"tree"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode tree request: %v", err)
			}
			for _, entry := range req.Tree {
				committedPaths = append(committedPaths, entry.Path)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": strings.Repeat("e", 40)})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/git/commits":
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": newStateSHA})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/owner/repo/git/refs/heads/gossoon/state/"+jobGUID:
			stateUpdated = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/pulls":
			if !stateUpdated {
				t.Error("pull request was created before state commit")
			}
			pullRequestCreated = true
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 9})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/7":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 7, "state": "open",
				"labels": []any{map[string]any{"name": "gossoon:review"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/7/comments":
			_ = json.NewEncoder(w).Encode([]any{})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/7/comments":
			if !stateUpdated {
				t.Error("status comment was written before state commit")
			}
			lastIssueCall = "comment"
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodDelete && r.URL.Path == "/repos/owner/repo/issues/7/labels/gossoon:review":
			if !stateUpdated {
				t.Error("label was removed before state commit")
			}
			lastIssueCall = "delete"
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/7/labels":
			var body struct {
				Labels []string `json:"labels"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Labels) != 1 || body.Labels[0] != "gossoon:done" {
				t.Errorf("completion labels = %v", body.Labels)
			}
			lastIssueCall = "label"
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected GitHub API call: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	reviewPath := filepath.Join(dir, "review.json")
	if err := os.WriteFile(reviewPath, []byte(`{"verdict":"approve","findings":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	evidencePath := filepath.Join(dir, "evidence.json")
	reportData, err := json.Marshal(evidence.Report{
		SchemaVersion:     1,
		TaskID:            "issue-7",
		Step:              1,
		CandidateRevision: candidateSHA,
		ContractSHA256:    contractHash,
		Passed:            true,
		Checks:            []evidence.CheckResult{{ID: "go-test", ExitCode: 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(evidencePath, reportData, 0o600); err != nil {
		t.Fatal(err)
	}

	gotSHA, err := PersistEvaluation(context.Background(), gh.Client{
		Owner:      "owner",
		Repository: "repo",
		Token:      "test-token",
		BaseURL:    server.URL,
		HTTPClient: server.Client(),
	}, PersistEvaluationOptions{
		ControlRoot:      repoRoot,
		CandidateRoot:    repoRoot,
		JobGUID:          jobGUID,
		ExpectedStateSHA: stateSHA,
		ReviewPath:       reviewPath,
		EvidencePath:     evidencePath,
	})
	if err != nil {
		t.Fatalf("PersistEvaluation failed: %v", err)
	}
	if gotSHA != newStateSHA {
		t.Fatalf("got state SHA %q, want %q", gotSHA, newStateSHA)
	}
	if !stateUpdated || !pullRequestCreated || lastIssueCall != "label" {
		t.Fatalf("stateUpdated=%t pullRequestCreated=%t last issue call=%q",
			stateUpdated, pullRequestCreated, lastIssueCall)
	}

	committed := make(map[string]bool, len(committedPaths))
	for _, p := range committedPaths {
		committed[p] = true
	}
	for _, expected := range []string{
		"reviews/implementation-step-01.json",
		"evidence/evaluation-step-01-attempt-02.json",
	} {
		if !committed[expected] {
			t.Errorf("expected committed path %q; got %v", expected, committedPaths)
		}
	}
}
