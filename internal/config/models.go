package config

type RuntimeLock struct {
	SchemaVersion        int      `json:"schema_version"`
	SourceRepository     string   `json:"source_repository"`
	SourceRevision       string   `json:"source_revision"`
	BaseImage            string   `json:"base_image"`
	CMakeOptions         []string `json:"cmake_options"`
	RequiredServerChecks []string `json:"required_server_checks"`
}

type ModelLock struct {
	SchemaVersion                 int    `json:"schema_version"`
	ModelID                       string `json:"model_id"`
	GGUFRepository                string `json:"gguf_repository"`
	GGUFRevision                  string `json:"gguf_revision"`
	Filename                      string `json:"filename"`
	DraftGGUFRepository           string `json:"draft_gguf_repository,omitempty"`
	DraftFilename                 string `json:"draft_filename,omitempty"`
	SHA256                        string `json:"sha256,omitempty"`
	SizeBytes                     int64  `json:"size_bytes"`
	Quantization                  string `json:"quantization"`
	RuntimeSourceRevision         string `json:"runtime_source_revision"`
	RuntimeDigest                 string `json:"runtime_digest"`
	ChatTemplateRevision          string `json:"chat_template_revision"`
	ChatTemplateSHA256            string `json:"chat_template_sha256,omitempty"`
	License                       string `json:"license"`
	LicenseURL                    string `json:"license_url"`
	ProvenanceURL                 string `json:"provenance_url"`
	ReasoningGrammarCompatibility string `json:"reasoning_grammar_compatibility,omitempty"`
}
