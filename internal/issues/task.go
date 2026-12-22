package issues

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/state"
)

type Event struct {
	Action     string `json:"action"`
	Ref        string `json:"ref"`
	After      string `json:"after"`
	Issue      Issue  `json:"issue"`
	Label      Label  `json:"label"`
	Sender     User   `json:"sender"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

type Issue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	State  string `json:"state"`
}

type Label struct {
	Name string `json:"name"`
}

type User struct {
	Login string `json:"login"`
}

type Limits struct {
	MaxRequirements     int
	MaxRequirementBytes int
	MaxTaskBytes        int
}

type Snapshot struct {
	Repository     string
	IssueNumber    int
	Task           contracts.Task
	JobGUID        string
	OriginalSHA256 string
	TaskSHA256     string
}

func ReadEvent(path string) (Event, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Event{}, fmt.Errorf("read issue event: %w", err)
	}
	var event Event
	if err := json.Unmarshal(data, &event); err != nil {
		return Event{}, fmt.Errorf("decode issue event: %w", err)
	}
	return event, nil
}

func ParseTask(event Event, sourceRevision string, limits Limits) (Snapshot, []byte, error) {
	var snapshot Snapshot
	if event.Issue.Number < 1 {
		return snapshot, nil, fmt.Errorf("issue number must be positive")
	}
	if event.Repository.FullName == "" {
		return snapshot, nil, fmt.Errorf("repository.full_name is required")
	}
	requirements, err := parseRequirements(event.Issue.Body)
	if err != nil {
		return snapshot, nil, err
	}
	if limits.MaxRequirements < 1 || limits.MaxRequirementBytes < 1 || limits.MaxTaskBytes < 1 {
		return snapshot, nil, fmt.Errorf("issue task limits must be positive")
	}
	if len(requirements) > limits.MaxRequirements {
		return snapshot, nil, fmt.Errorf("requirements count %d exceeds limit %d", len(requirements), limits.MaxRequirements)
	}
	for i, requirement := range requirements {
		if len([]byte(requirement)) > limits.MaxRequirementBytes {
			return snapshot, nil, fmt.Errorf("requirement %d exceeds %d bytes", i+1, limits.MaxRequirementBytes)
		}
	}
	taskID, err := state.IssueTaskID(event.Issue.Number)
	if err != nil {
		return snapshot, nil, err
	}
	jobGUID, err := state.IssueGUID(event.Repository.FullName, event.Issue.Number)
	if err != nil {
		return snapshot, nil, err
	}
	task := contracts.Task{
		TaskID:         taskID,
		Requirements:   requirements,
		SourceRevision: sourceRevision,
		Attachments:    []string{},
	}
	if err := task.Validate(); err != nil {
		return snapshot, nil, err
	}
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return snapshot, nil, err
	}
	data = append(data, '\n')
	if len(data) > limits.MaxTaskBytes {
		return snapshot, nil, fmt.Errorf("task JSON exceeds %d bytes", limits.MaxTaskBytes)
	}
	original := sha256.Sum256([]byte(event.Issue.Body))
	taskHash := sha256.Sum256(data)
	snapshot = Snapshot{
		Repository:     event.Repository.FullName,
		IssueNumber:    event.Issue.Number,
		Task:           task,
		JobGUID:        jobGUID,
		OriginalSHA256: hex.EncodeToString(original[:]),
		TaskSHA256:     hex.EncodeToString(taskHash[:]),
	}
	return snapshot, data, nil
}

func parseRequirements(body string) ([]string, error) {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(body, "\n")
	start := -1
	for i, line := range lines {
		heading := strings.TrimSpace(line)
		if strings.HasPrefix(heading, "#") &&
			strings.TrimSpace(strings.TrimLeft(heading, "#")) == "Requirements" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("issue body has no Requirements field")
	}
	var requirements []string
	for _, raw := range lines[start:] {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "### ") {
			break
		}
		if line == "" || strings.HasPrefix(line, "<!--") {
			continue
		}
		line = strings.TrimPrefix(line, "- ")
		line = strings.TrimPrefix(line, "* ")
		line = strings.TrimSpace(line)
		if line != "" {
			requirements = append(requirements, line)
		}
	}
	if len(requirements) == 0 {
		return nil, fmt.Errorf("requirements list is empty")
	}
	return requirements, nil
}
