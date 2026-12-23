package contracts

import (
	"strings"
	"testing"
)

func TestRenderStepTestFSNormalizesPathsAndValidates(t *testing.T) {
	spec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify tetris directory layout and README",
		Tests: []TestCaseSpec{
			{
				Name: "TestDirectoryStructure",
				Kind: "fs",
				Dirs: []string{"tetris/game", "workspace/tetris/cmd/tetris"},
				Files: []FileCheck{
					{Path: "workspace/tetris/README.md", Contains: []string{"go run", "--help"}},
				},
			},
		},
	}

	got, err := RenderStepTest(spec, "workspace/tetris/step_01_test.go", "tetris")
	if err != nil {
		t.Fatalf("RenderStepTest failed: %v", err)
	}
	for _, want := range []string{
		`package tetris`,
		`"game"`,
		`"cmd/tetris"`,
		`os.ReadFile("README.md")`,
		`strings.Contains(string(data1), want)`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("rendered test missing %q:\n%s", want, got)
		}
	}
}

func TestRenderStepTestCLIEnforcesMainPackageAndOsExec(t *testing.T) {
	spec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify CLI --help and unknown flag handling",
		Tests: []TestCaseSpec{
			{
				Name: "TestCLIFlags",
				Kind: "cli",
				CLICases: []CLICaseSpec{
					{Name: "help", Args: []string{"--help"}, WantContains: []string{"Usage"}},
					{Name: "unknown flag", Args: []string{"--invalid"}, WantNonZeroExit: true},
				},
			},
		},
	}

	// Even if caller passes "tetris", cmd/<app> must render package main.
	got, err := RenderStepTest(spec, "workspace/tetris/cmd/tetris/step_06_test.go", "tetris")
	if err != nil {
		t.Fatalf("RenderStepTest failed: %v", err)
	}
	for _, want := range []string{
		`package main`,
		`"os/exec"`,
		`exec.Command("go", "run", ".", "--help")`,
		`exec.Command("go", "run", ".", "--invalid")`,
		`expected non-zero exit status`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("rendered CLI test missing %q:\n%s", want, got)
		}
	}
}

func TestRenderStepTestUnitAutoImportsAndRejectsPlaceholders(t *testing.T) {
	validSpec := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Verify board dimensions",
		Tests: []TestCaseSpec{
			{
				Name: "TestBoardDimensions",
				Kind: "unit",
				Body: `b := NewBoard(10, 20)
if b.Width() != 10 || b.Height() != 20 {
	t.Fatalf("got %dx%d, want 10x20", b.Width(), b.Height())
}`,
			},
		},
	}
	got, err := RenderStepTest(validSpec, "workspace/tetris/game/step_02_test.go", "game")
	if err != nil {
		t.Fatalf("RenderStepTest unit failed: %v", err)
	}
	if !strings.Contains(got, "package game") || !strings.Contains(got, "func TestBoardDimensions(t *testing.T)") {
		t.Fatalf("unexpected rendered unit test:\n%s", got)
	}

	placeholder := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "Placeholder test",
		Tests: []TestCaseSpec{
			{
				Name: "TestPlaceholder",
				Kind: "unit",
				Body: "if false {\n\tt.Fatal(\"not implemented\")\n}",
			},
		},
	}
	if _, err := RenderStepTest(placeholder, "workspace/tetris/game/step_02_test.go", "game"); err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("expected placeholder test to be rejected, got err=%v", err)
	}

	noAssertions := StepTestSpec{
		SchemaVersion: 1,
		Summary:       "No assertions",
		Tests: []TestCaseSpec{
			{
				Name: "TestNoAssert",
				Kind: "unit",
				Body: "_ = NewBoard(10, 20)",
			},
		},
	}
	if _, err := RenderStepTest(noAssertions, "workspace/tetris/game/step_02_test.go", "game"); err == nil || !strings.Contains(err.Error(), "no assertions") {
		t.Fatalf("expected test without assertions to be rejected, got err=%v", err)
	}
}
