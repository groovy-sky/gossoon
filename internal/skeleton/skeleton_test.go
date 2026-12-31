package skeleton

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/inference"
)

func storeSpec() Spec {
	return Spec{
		Design:  "A map behind a small type.",
		Package: "store",
		Types:   []Type{{File: "store", Declaration: "type Store struct {\n\tdata map[string]string\n}", Doc: "Store keeps values."}},
		Functions: []Function{
			{File: "store", Signature: "func Open(path string) (*Store, error)", Doc: "Open loads the file."},
			{File: "store", Signature: "func (s *Store) Put(key, value string) error"},
			{File: "store.go", Signature: "func (s *Store) Get(key string) (value string, found bool) { return }"},
			{File: "store", Signature: "func (s *Store) Close()"},
			{File: "age", Signature: "func Age(t time.Time) time.Duration"},
		},
		Examples: []Example{{Name: "put and get", Steps: []Step{
			{Code: `db, err := Open(dir + "/db")`},
			{Code: `db.Put("a", "1")`, Want: "ok"},
			{Code: `db.Get("a")`, Want: "1 true"},
			{Code: `Open("")`, Want: "error"},
			{Code: `var unused bytes.Buffer`},
			{Code: `db.Close()`},
		}}},
	}
}

func TestRenderedSkeletonCompilesAndFailsItsExamples(t *testing.T) {
	files, err := Render(storeSpec())
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), files); err != nil {
		t.Fatalf("%v\n%s", err, files["store/examples_test.go"])
	}
	dir := t.TempDir()
	if err := write(dir, files); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("go", "test", "./...")
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(output), `db.Get(\"a\")`) && !strings.Contains(string(output), `db.Get("a") =`) {
		t.Fatalf("stubs must fail the examples: %v\n%s", err, output)
	}

	// With real bodies the same examples pass, so the expected values are read correctly.
	body := files["store/store.go"]
	for stubbed, real := range map[string]string{
		"return *new(*Store), errors.New(\"not implemented\")": "if path == \"\" {\nreturn nil, errors.New(\"no path\")\n}\nreturn &Store{data: map[string]string{}}, nil",
		"return errors.New(\"not implemented\")":               "s.data[key] = value\nreturn nil",
		"return *new(string), *new(bool)":                      "value, found = s.data[key]\nreturn",
	} {
		if !strings.Contains(body, stubbed) {
			t.Fatalf("missing stub %q:\n%s", stubbed, body)
		}
		body = strings.Replace(body, stubbed, real, 1)
	}
	if err := os.WriteFile(filepath.Join(dir, "store", "store.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	command = exec.Command("go", "test", "./...")
	command.Dir = dir
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("implemented skeleton must pass: %v\n%s", err, output)
	}
}

// The tool is not tied to a kind of program: designs from unrelated areas compile.
func TestRenderImportsWhateverTheDesignUses(t *testing.T) {
	files, err := Render(Spec{
		Package: "mixed",
		Types: []Type{
			{File: "limits", Declaration: "const Max = 10"},
			{File: "limits", Declaration: `var ErrEmpty = errors.New("empty")`},
			{File: "list", Declaration: "type list struct{ items []int }"},
		},
		Functions: []Function{
			{File: "draw", Signature: "func Draw(img *image.RGBA, c color.Color)"},
			{File: "load", Signature: "func Load(r *csv.Reader, order binary.ByteOrder) ([]*url.URL, error)"},
			{File: "web", Signature: "func Handler(log *slog.Logger) http.Handler"},
			{File: "list", Signature: "func (l *list) Len(n *atomic.Int64) int"},
		},
		Examples: []Example{{Name: "web", Steps: []Step{
			{Code: `rec := httptest.NewRecorder()`},
			{Code: `req := httptest.NewRequest("GET", "/", nil)`},
			{Code: `rec.Code`, Want: "200"},
			{Code: `ErrEmpty`, Want: "error"},
		}}, {Name: "list", Steps: []Step{{Code: `list := list{}`}, {Code: `len(list.items)`, Want: "0"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), files); err != nil {
		t.Fatal(err)
	}
}

func TestRenderCLIAddsAFixedEntryPoint(t *testing.T) {
	files, err := Render(Spec{
		Package:   "calc",
		CLI:       true,
		Functions: []Function{{File: "run", Signature: "func Run(a int)", Doc: "Prints the sum."}},
		Examples: []Example{{Name: "add", Steps: []Step{
			{Code: "var out, errOut bytes.Buffer"},
			{Code: `Run([]string{"1"}, nil, &out, &errOut)`, Want: "0"},
			{Code: "out.String()", Want: "1"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), files); err != nil {
		t.Fatal(err)
	}
	if run := files["calc/run.go"]; !strings.Contains(run, runSignature) || !strings.Contains(run, "return -1") ||
		!strings.Contains(run, "Prints the sum.") || files["cmd/calc/main.go"] == "" {
		t.Fatalf("unexpected CLI files:\n%s", run)
	}
}

func TestRenderReportsAllProblems(t *testing.T) {
	_, err := Render(Spec{
		Package: "x",
		Functions: []Function{
			{File: "../x", Signature: "func A()"},
			{File: "x", Signature: "func (s *Missing) B()"},
			{File: "x", Signature: "not go"},
		},
		Examples: []Example{{Name: "n", Steps: []Step{{Code: "a := 1", Want: "1"}}}},
	})
	if err == nil {
		t.Fatal("expected problems")
	}
	for _, want := range []string{"file name", `receiver type "Missing"`, `"not go"`, "must be one expression"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
	spec := storeSpec()
	spec.Examples[0].Steps = []Step{{Code: `exec.Command("rm").Run()`, Want: "ok"}}
	if _, err := Render(spec); err == nil || !strings.Contains(err.Error(), "os/exec") {
		t.Errorf("os/exec must be refused: %v", err)
	}
}

func TestGenerateSendsCompileErrorsBack(t *testing.T) {
	broken := storeSpec()
	broken.Functions[0].Signature = "func Open(path Missing) (*Store, error)"
	var prompts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/apply-template":
			_, _ = w.Write([]byte(`{"prompt":"p"}`))
		case "/tokenize":
			_, _ = w.Write([]byte(`{"tokens":[1]}`))
		default:
			var request struct {
				Messages []inference.Message `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&request)
			prompts = append(prompts, request.Messages[len(request.Messages)-1].Content)
			spec := broken
			if len(prompts) > 1 {
				spec = storeSpec()
			}
			content, _ := json.Marshal(spec)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"content": string(content)}, "finish_reason": "stop"}},
				"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
			})
		}
	}))
	defer server.Close()

	client := inference.Client{Endpoint: server.URL, MaxInput: 1 << 20, MaxOutput: 1 << 20}
	profile := config.Profile{MaxOutputTokens: 100, ContextTokens: 4096, TimeoutSeconds: 30}
	result, err := Generate(context.Background(), client, profile, "a store", 3, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	if len(prompts) != 2 || !strings.Contains(prompts[1], "Missing") {
		t.Fatalf("the compile error should be sent back: %q", prompts)
	}
	out := filepath.Join(t.TempDir(), "out")
	if err := Write(out, "a store", result); err != nil {
		t.Fatal(err)
	}
	if err := Write(out, "a store", result); err == nil {
		t.Fatal("a second write must not overwrite files")
	}
}
