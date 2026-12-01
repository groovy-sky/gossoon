package tools

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
)

func testToolbox(root string) Toolbox {
	return Toolbox{
		Root: root,
		Policy: config.ToolPolicy{
			Tools: []config.Tool{
				{Name: "read_files", Enabled: true},
				{Name: "propose_edit", Enabled: true},
				{Name: "request_checks", Enabled: true},
			},
			MaxFileBytes: 1024, MaxTotalReadBytes: 2048, MaxEditBytes: 2048, MaxReplacements: 4, MaxPathsPerCall: 4,
		},
		Protected: config.ProtectedPaths{
			AllowedRoots:      []string{"workspace"},
			ProtectedPrefixes: []string{".github", "internal"},
			ProtectedFiles:    []string{"go.mod"},
		},
	}
}

func TestRequestChecksRejectsUnassignedCheck(t *testing.T) {
	toolbox := testToolbox(t.TempDir())
	if err := toolbox.RequestChecks([]string{"go-test"}, []string{"go-test"}); err != nil {
		t.Fatal(err)
	}
	if err := toolbox.RequestChecks([]string{"go-vet"}, []string{"go-test"}); err == nil {
		t.Fatal("expected unassigned check to fail")
	}
}

func TestApplyEditRejectsOutsideWorkspaceAndTraversal(t *testing.T) {
	toolbox := testToolbox(t.TempDir())
	for _, path := range []string{"../secret", ".github/workflows/a.yml", "workspace/../README.md"} {
		edit := contracts.Edit{BaseRevision: "abc", FilePath: path, Replacements: []contracts.Replacement{{Old: "x", New: "y"}}}
		if err := toolbox.ApplyEdit(edit, "abc", "abc"); err == nil {
			t.Fatalf("expected %q to fail", path)
		}
	}
}

func TestApplyEditRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "outside"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(root, "workspace")); err != nil {
		t.Fatal(err)
	}
	toolbox := testToolbox(root)
	edit := contracts.Edit{
		BaseRevision: "abc",
		FilePath:     "workspace/file.txt",
		Replacements: []contracts.Replacement{{Old: "old", New: "new"}},
	}
	if err := toolbox.ApplyEdit(edit, "abc", "abc"); err == nil {
		t.Fatal("expected symlink traversal to fail")
	}
}

func TestApplyEditRequiresUniqueMatchAndRevision(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "workspace"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "workspace", "file.txt")
	if err := os.WriteFile(path, []byte("old old"), 0o644); err != nil {
		t.Fatal(err)
	}
	edit := contracts.Edit{
		BaseRevision: "abc",
		FilePath:     "workspace/file.txt",
		Replacements: []contracts.Replacement{{Old: "old", New: "new"}},
	}
	toolbox := testToolbox(root)
	if err := toolbox.ApplyEdit(edit, "abc", "abc"); err == nil {
		t.Fatal("expected ambiguous replacement to fail")
	}
	if err := toolbox.ApplyEdit(edit, "abc", "def"); err == nil {
		t.Fatal("expected revision mismatch to fail")
	}
}
