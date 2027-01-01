package gotestaudit

type TestFinding struct {
	FileName  string
	Line      int
	Name      string
	Type      TestType
	IsSkipped bool
}

type TestType string

const (
	TypeRunnable    TestType = "runnable"
	TypeEmpty       TestType = "empty"
	TypeNoAssertion TestType = "no_assertion"
	TypeSkipped     TestType = "skipped"
)

type AuditResult struct {
	Tests         []TestFinding
	Unreferenced  []string
	TestedSymbols []string
}

type Auditor struct{}

func NewAuditor() *Auditor {
	return &Auditor{}
}

func (a *Auditor) AnalyzeTests(files []FileInfo) (*AuditResult, error) {
	return &AuditResult{}, nil
}

func (a *Auditor) CrossReferenceSymbols(testFiles []FileInfo, sourceFiles []FileInfo) (*AuditResult, error) {
	return &AuditResult{}, nil
}
