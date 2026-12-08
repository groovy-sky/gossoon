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

func validControllerContract() contracts.Contract {
	return contracts.Contract{
		AcceptanceTests: []contracts.AcceptanceTest{{CommandID: "go-test"}},
		Steps: []contracts.Step{{
			CheckIDs: []string{"go-test"},
		}},
	}
}

func TestAcceptEvidenceRequiresPassingChecksAndProtectedTree(t *testing.T) {
	report := evidence.Report{
		SchemaVersion: 1, CandidateRevision: "abc", ContractSHA256: "contract", Passed: true,
		Checks: []evidence.CheckResult{{ID: "go-test", ExitCode: 0}},
	}
	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, true); err != nil {
		t.Fatal(err)
	}
	report.Passed = false
	report.Checks[0].ExitCode = 1
	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, true); err == nil {
		t.Fatal("expected failed checks to be rejected")
	}
	report.Passed = true
	report.Checks[0].ExitCode = 0
	if err := AcceptEvidence(report, "abc", "contract", []string{"go-test"}, false); err == nil {
		t.Fatal("expected protected path change to be rejected")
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
	contract := `{"schema_version":2,"task_id":"task","requirements":[{"id":"R1","text":"x"}],"acceptance_tests":[{"id":"T1","command_id":"go-test","requirement_ids":["R1"],"step":1}],"test_files":[{"path":"workspace/test_test.go","content":"package x","command_id":"go-test","step":1}],"steps":[{"id":1,"summary":"x","editable_paths":["workspace"],"check_ids":["go-test"]}]}`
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
	contract := `{"schema_version":2,"task_id":"task","requirements":[{"id":"R1","text":"x"},{"id":"R2","text":"y"}],"acceptance_tests":[{"id":"T1","command_id":"go-test","requirement_ids":["R1"],"step":1},{"id":"T2","command_id":"go-test","requirement_ids":["R2"],"step":2}],"test_files":[{"path":"workspace/one_test.go","content":"package one","command_id":"go-test","step":1},{"path":"workspace/two_test.go","content":"package two","command_id":"go-test","step":2}],"steps":[{"id":1,"summary":"one","editable_paths":["workspace"],"check_ids":["go-test"]},{"id":2,"summary":"two","editable_paths":["workspace"],"check_ids":["go-test"]}]}`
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
}

func TestActivationChecksAreDeterministic(t *testing.T) {
	contract := validControllerContract()
	contract.Steps[0].CheckIDs = []string{"module-tidy-check", "go-test"}
	got := activationChecks(contract)
	if len(got) != 2 || got[0] != "go-test" || got[1] != "module-tidy-check" {
		t.Fatalf("activation checks = %v", got)
	}
}

func TestValidateMeasuredBaselineRequiresRedGoTest(t *testing.T) {
	report := evidence.Report{Checks: []evidence.CheckResult{
		{ID: "go-test", ExitCode: 1},
		{ID: "go-vet", ExitCode: 1},
		{ID: "module-tidy-check", ExitCode: 0},
	}}
	if err := validateMeasuredBaseline(report); err != nil {
		t.Fatal(err)
	}
	report.Checks[0].ExitCode = 0
	if err := validateMeasuredBaseline(report); err == nil {
		t.Fatal("expected passing baseline go-test to fail")
	}
	report.Checks[0].ExitCode = 1
	report.Checks[0].TimedOut = true
	if err := validateMeasuredBaseline(report); err == nil {
		t.Fatal("expected timed-out baseline to fail")
	}
}

func TestValidateFinalProposalBindsPathContentAndChecks(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "workspace", "fixture", "fixture.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "package fixture\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	contract := contracts.Contract{
		AcceptanceTests: []contracts.AcceptanceTest{{CommandID: "go-test"}},
		TestFiles:       []contracts.TestFile{{Path: "workspace/fixture/fixture_test.go"}},
		Steps: []contracts.Step{{
			EditablePaths: []string{"workspace/fixture"}, CheckIDs: []string{"go-test"},
		}},
	}
	proposal := contracts.DoerResult{
		CheckIDs: []string{"go-test"},
		Edits: []contracts.Edit{{
			FilePath: "workspace/fixture/fixture.go", BaseRevision: "base",
			Replacements: []contracts.Replacement{{New: content}},
		}},
	}
	if err := validateFinalProposal(proposal, contract, "base", root); err != nil {
		t.Fatal(err)
	}
	proposal.Edits[0].Replacements[0].New += "different"
	if err := validateFinalProposal(proposal, contract, "base", root); err == nil {
		t.Fatal("expected replacement/content mismatch to fail")
	}
}

func TestPersistWorkCommitsCandidateBeforeStateAndSignalsLast(t *testing.T) {
	controlRoot := filepath.Clean(filepath.Join("..", ".."))
	jobGUID := "11111111-2222-5333-8444-555555555555"
	stateSHA := strings.Repeat("a", 40)
	candidateSHA := strings.Repeat("b", 40)
	newCandidateSHA := strings.Repeat("c", 40)
	newStateSHA := strings.Repeat("d", 40)
	contract := contracts.Contract{
		SchemaVersion: 2,
		TaskID:        "issue-7",
		Requirements:  []contracts.Requirement{{ID: "R1", Text: "Keep documentation."}},
		AcceptanceTests: []contracts.AcceptanceTest{{
			ID: "T1", CommandID: "go-test", RequirementIDs: []string{"R1"}, Step: 1,
		}},
		TestFiles: []contracts.TestFile{{
			Path:      "workspace/doc_test.go",
			Content:   "package workspace\n\nimport \"testing\"\n\nfunc TestDocs(t *testing.T) { t.Helper() }\n",
			CommandID: "go-test", Step: 1,
		}},
		Steps: []contracts.Step{{
			ID: 1, Summary: "document", EditablePaths: []string{"workspace"},
			CheckIDs: []string{"go-test"},
		}},
	}
	contractData, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	contractHash := evidence.HashBytes(contractData)
	task := contracts.Task{
		TaskID: "issue-7", Requirements: []string{"Keep documentation."},
		SourceRevision: candidateSHA,
	}
	taskData, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := state.New(task.TaskID, jobGUID, candidateSHA)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint.IssueNumber = 7
	checkpoint.Phase = state.AwaitingApproval
	checkpoint.TotalSteps = 1
	checkpoint.ContractRevision = 1
	checkpoint.ContractSHA256 = contractHash
	checkpoint.CandidateRevision = candidateSHA
	stateData, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	workspaceReadme, err := os.ReadFile(filepath.Join(controlRoot, "workspace", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	proposal := contracts.DoerResult{
		Status: "ready_for_verification", Summary: "updated documentation",
		CheckIDs: []string{"go-test"},
		Edits: []contracts.Edit{{
			BaseRevision: candidateSHA, FilePath: "workspace/README.md",
			Replacements: []contracts.Replacement{{Old: string(workspaceReadme), New: string(workspaceReadme)}},
		}},
	}
	dir := t.TempDir()
	proposalPath := filepath.Join(dir, "proposal.json")
	proposalData, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(proposalPath, proposalData, 0o600); err != nil {
		t.Fatal(err)
	}
	treeHash, err := evidence.HashTree(controlRoot)
	if err != nil {
		t.Fatal(err)
	}
	evidencePath := filepath.Join(dir, "evidence.json")
	reportData, err := json.Marshal(evidence.Report{
		SchemaVersion: 1, TaskID: task.TaskID, Step: 0, CandidateRevision: treeHash,
		ContractSHA256: contractHash, Passed: true,
		Checks: []evidence.CheckResult{{ID: "go-test", ExitCode: 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(evidencePath, reportData, 0o600); err != nil {
		t.Fatal(err)
	}

	commitCount := 0
	candidateUpdated := false
	stateUpdated := false
	pullRequestCreated := false
	lastIssueCall := ""
	committedPaths := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/ref/heads/main":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ref":    "refs/heads/main",
				"object": map[string]any{"sha": candidateSHA},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/ref/heads/gossoon/state/"+jobGUID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ref":    "refs/heads/gossoon/state/" + jobGUID,
				"object": map[string]any{"sha": stateSHA},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/ref/heads/agent/issue-7/"+jobGUID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ref":    "refs/heads/agent/issue-7/" + jobGUID,
				"object": map[string]any{"sha": candidateSHA},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/contents/state.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64", "content": base64.StdEncoding.EncodeToString(stateData),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/contents/requirements.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64", "content": base64.StdEncoding.EncodeToString(taskData),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/contents/contract.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"encoding": "base64", "content": base64.StdEncoding.EncodeToString(contractData),
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/repos/owner/repo/git/commits/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sha":  strings.TrimPrefix(r.URL.Path, "/repos/owner/repo/git/commits/"),
				"tree": map[string]any{"sha": strings.Repeat("e", 40)},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/git/trees":
			var body struct {
				Tree []struct {
					Path string `json:"path"`
				} `json:"tree"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode tree: %v", err)
			}
			for _, entry := range body.Tree {
				committedPaths[entry.Path] = true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": strings.Repeat("f", 40)})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/git/commits":
			commitCount++
			sha := newCandidateSHA
			if commitCount == 2 {
				sha = newStateSHA
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": sha})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/owner/repo/git/refs/heads/agent/issue-7/"+jobGUID:
			candidateUpdated = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/owner/repo/git/refs/heads/gossoon/state/"+jobGUID:
			if !candidateUpdated {
				t.Error("state ref updated before candidate ref")
			}
			stateUpdated = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/pulls":
			if !stateUpdated {
				t.Error("pull request opened before state commit")
			}
			pullRequestCreated = true
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 11})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/7":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 7, "state": "open",
				"labels": []any{map[string]any{"name": "gossoon:approved"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/7/comments":
			_ = json.NewEncoder(w).Encode([]any{})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/7/comments":
			lastIssueCall = "comment"
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodDelete && r.URL.Path == "/repos/owner/repo/issues/7/labels/gossoon:approved":
			lastIssueCall = "remove"
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/7/labels":
			lastIssueCall = "label"
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected GitHub API call: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	gotSHA, err := PersistWork(context.Background(), gh.Client{
		Owner: "owner", Repository: "repo", Token: "token",
		BaseURL: server.URL, HTTPClient: server.Client(),
	}, PersistWorkOptions{
		ControlRoot: controlRoot, CandidateRoot: controlRoot,
		JobGUID: jobGUID, ExpectedStateSHA: stateSHA,
		ProposalPath: proposalPath, EvidencePath: evidencePath,
		Actor: "maintainer", RunURL: "https://example.invalid/run",
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotSHA != newStateSHA || !candidateUpdated || !stateUpdated || !pullRequestCreated || lastIssueCall != "label" {
		t.Fatalf("sha=%q candidate=%t state=%t pr=%t last=%q",
			gotSHA, candidateUpdated, stateUpdated, pullRequestCreated, lastIssueCall)
	}
	for _, expected := range []string{"workspace/README.md", "proposals/final.json", "evidence/final.json"} {
		if !committedPaths[expected] {
			t.Errorf("missing committed path %q", expected)
		}
	}
}
