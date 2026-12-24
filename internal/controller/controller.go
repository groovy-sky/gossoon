package controller

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/evidence"
	"github.com/groovy-sky/gossoon/internal/verification"
)

type Assets struct {
	Tools       config.ToolPolicy
	Protected   config.ProtectedPaths
	Approvals   config.Approvals
	Limits      config.Limits
	Profiles    map[string]config.Profile
	ModelHashes map[string]string
	RuntimeLock config.RuntimeLock
	ModelLocks  map[string]config.ModelLock
}

func Load(root string) (Assets, error) {
	var assets Assets
	loads := []struct {
		path string
		dst  any
	}{
		{"policy/tools.json", &assets.Tools},
		{"policy/protected-paths.json", &assets.Protected},
		{"policy/approvals.json", &assets.Approvals},
		{"policy/limits.json", &assets.Limits},
	}
	for _, load := range loads {
		if err := config.DecodeFile(filepath.Join(root, load.path), load.dst); err != nil {
			return assets, err
		}
	}
	assets.Profiles = make(map[string]config.Profile)
	for _, name := range []string{"planner", "executor"} {
		var profile config.Profile
		path := filepath.Join(root, "profiles", name+".json")
		if err := config.DecodeFile(path, &profile); err != nil {
			return assets, err
		}
		if profile.Role != name {
			return assets, fmt.Errorf("%s role does not match filename", path)
		}
		if profile.Model != "qwen" {
			return assets, fmt.Errorf("%s has unsupported model %q", path, profile.Model)
		}
		assets.Profiles[name] = profile
	}
	assets.ModelHashes = make(map[string]string)
	for _, name := range []string{"models/runtime.lock.json", "models/qwen.lock.json", "models/nemotron.lock.json"} {
		hash, err := evidence.HashFile(filepath.Join(root, name))
		if err != nil {
			return assets, err
		}
		assets.ModelHashes[name] = hash
	}
	if err := config.DecodeFile(filepath.Join(root, "models/runtime.lock.json"), &assets.RuntimeLock); err != nil {
		return assets, err
	}
	assets.ModelLocks = make(map[string]config.ModelLock)
	for _, name := range []string{"qwen", "nemotron"} {
		var lock config.ModelLock
		if err := config.DecodeFile(filepath.Join(root, "models", name+".lock.json"), &lock); err != nil {
			return assets, err
		}
		assets.ModelLocks[name] = lock
	}
	if err := assets.Validate(); err != nil {
		return assets, err
	}
	return assets, nil
}

func (a Assets) Validate() error {
	if len(a.Protected.AllowedRoots) == 0 {
		return fmt.Errorf("no editable roots configured")
	}
	for _, root := range a.Protected.AllowedRoots {
		if root != "workspace" {
			return fmt.Errorf("unsupported editable root %q", root)
		}
	}
	if a.Limits.MaxCycles <= 0 || a.Limits.MaxAttemptsPerStep <= 0 ||
		a.Limits.MaxContractRevisions < 0 || a.Limits.MaxInferenceInputBytes <= 0 ||
		a.Limits.MaxInferenceOutputBytes <= 0 || a.Limits.CheckTimeoutSeconds <= 0 ||
		a.Limits.InferenceTimeoutSeconds <= 0 || a.Limits.WorkflowTimeoutMinutes < 30 ||
		a.Limits.MaxModelRounds <= 0 || a.Limits.MaxToolCalls <= 0 ||
		a.Limits.MaxTaskRequirements <= 0 || a.Limits.MaxPlanSteps <= 0 ||
		a.Limits.MaxRequirementBytes <= 0 ||
		a.Limits.MaxTaskBytes <= 0 || a.Limits.MaxArtifactBytes <= 0 {
		return fmt.Errorf("execution limits must be positive")
	}
	for name, profile := range a.Profiles {
		if profile.MaxOutputTokens <= 0 || profile.ContextTokens <= profile.MaxOutputTokens ||
			profile.TimeoutSeconds <= 0 || profile.TimeoutSeconds > a.Limits.InferenceTimeoutSeconds {
			return fmt.Errorf("%s profile has invalid token or timeout bounds", name)
		}
	}
	for _, required := range []string{"read_files", "propose_edit", "request_checks"} {
		if !a.Tools.Enabled(required) {
			return fmt.Errorf("required tool %q is disabled", required)
		}
	}
	if !a.Approvals.RequireInitialContractApproval {
		return fmt.Errorf("initial contract approval must remain required")
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(a.RuntimeLock.SourceRevision) {
		return fmt.Errorf("runtime source revision is not an immutable commit")
	}
	if !strings.Contains(a.RuntimeLock.BaseImage, "@sha256:") {
		return fmt.Errorf("runtime base image must be digest pinned")
	}
	for name, lock := range a.ModelLocks {
		if lock.GGUFRevision != "latest" || lock.ChatTemplateRevision != "latest" {
			return fmt.Errorf("%s model and chat-template revisions must track latest", name)
		}
		if lock.SHA256 != "" || lock.ChatTemplateSHA256 != "" || lock.SizeBytes != 0 {
			return fmt.Errorf("%s checksum and size are resolved during the image build", name)
		}
		if lock.GGUFRepository == "" || lock.Filename == "" ||
			lock.License == "" || lock.ProvenanceURL == "" {
			return fmt.Errorf("%s lock is incomplete", name)
		}
		if lock.RuntimeSourceRevision != a.RuntimeLock.SourceRevision {
			return fmt.Errorf("%s runtime source revision differs from runtime lock", name)
		}
	}
	return nil
}

func ValidateContract(taskPath, contractPath string) (contracts.Task, contracts.Contract, error) {
	var task contracts.Task
	if err := config.DecodeFile(taskPath, &task); err != nil {
		return task, contracts.Contract{}, err
	}

	if err := task.Validate(); err != nil {
		return task, contracts.Contract{}, err
	}
	var contract contracts.Contract
	if err := config.DecodeFile(contractPath, &contract); err != nil {
		return task, contract, err
	}
	known := make(map[string]struct{})
	for _, check := range verification.Registry() {
		known[check.ID] = struct{}{}
	}
	if err := contract.Validate(task, known); err != nil {
		return task, contract, err
	}
	return task, contract, nil
}

func AcceptanceHash(contract contracts.Contract) string {
	var entries []string
	for _, file := range contract.TestFiles {
		entries = append(entries, file.Path+"\x00"+evidence.HashBytes([]byte(file.Content))+"\n")
	}
	return evidence.HashBytes([]byte(strings.Join(entries, "")))
}

func MaterializeAcceptance(contractPath, root string, throughStep int) error {
	var contract contracts.Contract
	if err := config.DecodeFile(contractPath, &contract); err != nil {
		return err
	}
	if len(contract.TestFiles) == 0 {
		return fmt.Errorf("contract has no acceptance test files")
	}
	for _, file := range contract.TestFiles {
		if throughStep > 0 && file.Step > throughStep {
			continue
		}
		clean := filepath.ToSlash(filepath.Clean(file.Path))
		if clean != file.Path || !strings.HasPrefix(clean, "workspace/") {
			return fmt.Errorf("unsafe acceptance path %q", file.Path)
		}
		target := filepath.Join(root, filepath.FromSlash(clean))
		if err := rejectSymlinkComponents(root, clean); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if info, err := os.Lstat(target); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("acceptance target %q is a symlink", file.Path)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.WriteFile(target, []byte(file.Content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func rejectSymlinkComponents(root, relative string) error {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	current := absoluteRoot
	for _, part := range strings.Split(relative, "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("acceptance path traverses symlink %q", current)
		}
	}
	return nil
}

func RequireControllerPaths(root string) error {
	paths := []string{
		"README.md", "PLAN.md", "go.mod", "workspace/README.md",
		"schemas/task.schema.json", "schemas/contract.schema.json",
		"schemas/doer-result.schema.json", "schemas/plan-draft.schema.json",
		"schemas/scaffold.schema.json",
		"schemas/step-test-result.schema.json", "schemas/step-test-spec.schema.json", "schemas/work-result.schema.json",
		"schemas/evidence.schema.json", "schemas/state.schema.json",
		"prompts/planner.txt", "prompts/planner-scaffold.txt", "prompts/planner-test.txt", "prompts/doer.txt",
		"docs/architecture.md", "docs/operations.md", "docs/security.md",
		"scripts/model-acceptance.sh",
		".github/ISSUE_TEMPLATE/gossoon-task.yml",
	}
	for _, path := range paths {
		info, err := os.Stat(filepath.Join(root, path))
		if err != nil {
			return fmt.Errorf("required control file %s: %w", path, err)
		}
		if info.IsDir() {
			return fmt.Errorf("required control file %s is a directory", path)
		}
	}
	return nil
}
