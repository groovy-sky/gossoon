package config

type ProtectedPaths struct {
	SchemaVersion     int      `json:"schema_version"`
	AllowedRoots      []string `json:"allowed_roots"`
	ProtectedPrefixes []string `json:"protected_prefixes"`
	ProtectedFiles    []string `json:"protected_files"`
}

type ToolPolicy struct {
	SchemaVersion     int    `json:"schema_version"`
	Tools             []Tool `json:"tools"`
	MaxFileBytes      int    `json:"max_file_bytes"`
	MaxTotalReadBytes int    `json:"max_total_read_bytes"`
	MaxEditBytes      int    `json:"max_edit_bytes"`
	MaxReplacements   int    `json:"max_replacements"`
	MaxPathsPerCall   int    `json:"max_paths_per_call"`
}

type Tool struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type Approvals struct {
	SchemaVersion                    int      `json:"schema_version"`
	RequireInitialContractApproval   bool     `json:"require_initial_contract_approval"`
	RequireContractAmendmentApproval bool     `json:"require_contract_amendment_approval"`
	RequireExternalActionApproval    bool     `json:"require_external_action_approval"`
	AuthorizedApprovalRoles          []string `json:"authorized_approval_roles"`
}

type Limits struct {
	SchemaVersion           int `json:"schema_version"`
	MaxCycles               int `json:"max_cycles"`
	MaxAttemptsPerStep      int `json:"max_attempts_per_step"`
	MaxContractRevisions    int `json:"max_contract_revisions"`
	MaxModelRounds          int `json:"max_model_rounds"`
	MaxToolCalls            int `json:"max_tool_calls"`
	MaxInferenceInputBytes  int `json:"max_inference_input_bytes"`
	MaxInferenceOutputBytes int `json:"max_inference_output_bytes"`
	InferenceTimeoutSeconds int `json:"inference_timeout_seconds"`
	CheckTimeoutSeconds     int `json:"check_timeout_seconds"`
	WorkflowTimeoutMinutes  int `json:"workflow_timeout_minutes"`
	MaxArtifactBytes        int `json:"max_artifact_bytes"`
	MaxTaskRequirements     int `json:"max_task_requirements"`
	MaxPlanSteps            int `json:"max_plan_steps"`
	MaxRequirementBytes     int `json:"max_requirement_bytes"`
	MaxTaskBytes            int `json:"max_task_bytes"`
}

type Profile struct {
	Role            string  `json:"role"`
	Model           string  `json:"model"`
	Temperature     float64 `json:"temperature"`
	TopP            float64 `json:"top_p"`
	TopK            int     `json:"top_k"`
	MinP            float64 `json:"min_p"`
	RepeatPenalty   float64 `json:"repeat_penalty"`
	MaxOutputTokens int     `json:"max_output_tokens"`
	ContextTokens   int     `json:"context_tokens"`
	EnableThinking  bool    `json:"enable_thinking"`
	// RetryThinking turns thinking on once a step's first attempt has failed.
	RetryThinking  bool `json:"retry_thinking,omitempty"`
	Seed           *int `json:"seed,omitempty"`
	TimeoutSeconds int  `json:"timeout_seconds"`
}

func (p ToolPolicy) Enabled(name string) bool {
	for _, tool := range p.Tools {
		if tool.Name == name {
			return tool.Enabled
		}
	}
	return false
}
