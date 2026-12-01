package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
)

type Toolbox struct {
	Root      string
	Policy    config.ToolPolicy
	Protected config.ProtectedPaths
}

type ReadResult struct {
	Path string `json:"path"`
	Data string `json:"data"`
}

func (t Toolbox) RequestChecks(checkIDs, allowedCheckIDs []string) error {
	if !t.Policy.Enabled("request_checks") {
		return errors.New("request_checks is disabled")
	}
	allowed := make(map[string]bool, len(allowedCheckIDs))
	for _, id := range allowedCheckIDs {
		allowed[id] = true
	}
	seen := make(map[string]bool, len(checkIDs))
	for _, id := range checkIDs {
		if seen[id] {
			return fmt.Errorf("check %q requested more than once", id)
		}
		seen[id] = true
		if !allowed[id] {
			return fmt.Errorf("check %q is not assigned to this step", id)
		}
	}
	return nil
}

func (t Toolbox) ReadFiles(paths []string) ([]ReadResult, error) {
	if !t.Policy.Enabled("read_files") {
		return nil, errors.New("read_files is disabled")
	}
	if len(paths) > t.Policy.MaxPathsPerCall {
		return nil, fmt.Errorf("too many paths: %d > %d", len(paths), t.Policy.MaxPathsPerCall)
	}
	var results []ReadResult
	total := 0
	for _, p := range paths {
		name, err := t.safePath(p)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(name)
		if err != nil {
			return nil, fmt.Errorf("stat %s: %w", p, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("%s is a directory", p)
		}
		if info.Size() > int64(t.Policy.MaxFileBytes) {
			return nil, fmt.Errorf("%s exceeds max file size", p)
		}
		total += int(info.Size())
		if total > t.Policy.MaxTotalReadBytes {
			return nil, fmt.Errorf("read bytes exceed max total")
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		results = append(results, ReadResult{Path: p, Data: string(data)})
	}
	return results, nil
}

func (t Toolbox) ApplyEdit(edit contracts.Edit, expectedRevision, actualRevision string) error {
	if !t.Policy.Enabled("propose_edit") {
		return errors.New("propose_edit is disabled")
	}
	if edit.BaseRevision != expectedRevision {
		return fmt.Errorf("proposal revision %q does not match expected %q", edit.BaseRevision, expectedRevision)
	}
	if expectedRevision != actualRevision {
		return fmt.Errorf("candidate revision changed: expected %q, got %q", expectedRevision, actualRevision)
	}
	name, err := t.safePath(edit.FilePath)
	if err != nil {
		return err
	}
	if len(edit.Replacements) == 0 || len(edit.Replacements) > t.Policy.MaxReplacements {
		return fmt.Errorf("replacement count must be 1-%d", t.Policy.MaxReplacements)
	}
	existing, err := os.ReadFile(name)
	creating := false
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		creating = true
		existing = nil
	default:
		return fmt.Errorf("read %s: %w", edit.FilePath, err)
	}
	content := string(existing)
	changed := false
	for _, replacement := range edit.Replacements {
		switch {
		case creating:
			if replacement.Old != "" || changed {
				return fmt.Errorf("new file requires one empty-old whole-file replacement")
			}
		default:
			if strings.Count(content, replacement.Old) != 1 {
				return fmt.Errorf("old text for %s must occur exactly once", edit.FilePath)
			}
			content = strings.Replace(content, replacement.Old, replacement.New, 1)
		}
		if creating {
			content = replacement.New
		}
		changed = true
	}
	if len(content) > t.Policy.MaxEditBytes {
		return fmt.Errorf("edited file %s exceeds max edit size", edit.FilePath)
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return fmt.Errorf("create parent for %s: %w", edit.FilePath, err)
	}
	return writeAtomicFile(name, []byte(content))
}

func (t Toolbox) safePath(input string) (string, error) {
	normalized := filepath.ToSlash(filepath.Clean(input))
	if input != normalized || normalized == "." || filepath.IsAbs(input) ||
		normalized == ".." || strings.HasPrefix(normalized, "../") {
		return "", fmt.Errorf("unsafe path %q", input)
	}
	allowed := false
	for _, root := range t.Protected.AllowedRoots {
		if normalized == root || strings.HasPrefix(normalized, root+"/") {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", fmt.Errorf("path %q is outside allowed roots", input)
	}
	for _, prefix := range t.Protected.ProtectedPrefixes {
		if normalized == prefix || strings.HasPrefix(normalized, prefix+"/") {
			return "", fmt.Errorf("path %q is protected", input)
		}
	}
	for _, file := range t.Protected.ProtectedFiles {
		if normalized == file {
			return "", fmt.Errorf("path %q is protected", input)
		}
	}
	absoluteRoot, err := filepath.Abs(t.Root)
	if err != nil {
		return "", fmt.Errorf("resolve root: %w", err)
	}
	absolute := filepath.Join(absoluteRoot, filepath.FromSlash(normalized))
	relative, err := filepath.Rel(absoluteRoot, absolute)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes root", input)
	}
	current := absoluteRoot
	parts := strings.Split(normalized, "/")
	for _, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", fmt.Errorf("inspect %s: %w", input, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("path %q traverses symlink %q", input, part)
		}
	}
	return absolute, nil
}

func writeAtomicFile(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".edit-*")
	if err != nil {
		return fmt.Errorf("create temporary edit: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write temporary edit: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync temporary edit: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary edit: %w", err)
	}
	return os.Rename(tempName, path)
}
