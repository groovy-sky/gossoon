package github

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

const maxAPIResponse = 8 << 20

type HTTPError struct {
	StatusCode int
	Status     string
	Body       string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("GitHub returned %s: %s", e.Status, strings.TrimSpace(e.Body))
}

func IsNotFound(err error) bool {
	var httpErr *HTTPError
	return errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusNotFound
}

type Client struct {
	Owner      string
	Repository string
	Token      string
	BaseURL    string
	HTTPClient *http.Client
}

type Ref struct {
	Ref    string `json:"ref"`
	Object struct {
		SHA  string `json:"sha"`
		Type string `json:"type"`
	} `json:"object"`
}

type Commit struct {
	SHA  string `json:"sha"`
	Tree struct {
		SHA string `json:"sha"`
	} `json:"tree"`
	Parents []struct {
		SHA string `json:"sha"`
	} `json:"parents"`
}

type File struct {
	Path    string `json:"path"`
	Content []byte `json:"-"`
}

const statusMarker = "<!-- gossoon-status -->"

var PhaseLabels = []string{
	"gossoon:plan",
	"gossoon:awaiting-approval",
	"gossoon:approved",
	"gossoon:do",
	"gossoon:review",
	"gossoon:done",
	"gossoon:blocked",
}

func (c Client) FileAtRef(ctx context.Context, ref, path string) ([]byte, error) {
	clean, err := validateRepositoryPath(path)
	if err != nil {
		return nil, err
	}
	query := url.Values{"ref": []string{ref}}
	var result struct {
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/contents/"+clean+"?"+query.Encode(), nil, &result); err != nil {
		return nil, err
	}
	if result.Encoding != "base64" {
		return nil, fmt.Errorf("unsupported content encoding %q", result.Encoding)
	}
	normalized := strings.ReplaceAll(result.Content, "\n", "")
	data, err := base64.StdEncoding.DecodeString(normalized)
	if err != nil {
		return nil, fmt.Errorf("decode GitHub content: %w", err)
	}
	return data, nil
}

func (c Client) Ref(ctx context.Context, branch string) (Ref, error) {
	var result Ref
	if err := validateBranch(branch); err != nil {
		return result, err
	}
	path := "/git/ref/heads/" + branch
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &result); err != nil {
		return result, err
	}
	return result, nil
}

func (c Client) CreateBranch(ctx context.Context, branch, sha string) error {
	if err := validateBranch(branch); err != nil {
		return err
	}
	if sha == "" {
		return fmt.Errorf("source sha is required")
	}
	body := map[string]string{"ref": "refs/heads/" + branch, "sha": sha}
	return c.doJSON(ctx, http.MethodPost, "/git/refs", body, nil)
}

func (c Client) CreateOrphanBranch(ctx context.Context, branch, message string, files []File) (string, error) {
	if err := validateBranch(branch); err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("at least one orphan branch file is required")
	}
	entries, err := treeEntries(files)
	if err != nil {
		return "", err
	}
	var tree struct {
		SHA string `json:"sha"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/git/trees", map[string]any{"tree": entries}, &tree); err != nil {
		return "", err
	}
	var commit struct {
		SHA string `json:"sha"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/git/commits", map[string]any{
		"message": message,
		"tree":    tree.SHA,
		"parents": []string{},
	}, &commit); err != nil {
		return "", err
	}
	if err := c.doJSON(ctx, http.MethodPost, "/git/refs", map[string]any{
		"ref": "refs/heads/" + branch,
		"sha": commit.SHA,
	}, nil); err != nil {
		return "", err
	}
	return commit.SHA, nil
}

func (c Client) CommitFiles(ctx context.Context, branch, expectedSHA, message string, files []File) (string, error) {
	if err := validateBranch(branch); err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("at least one file is required")
	}
	ref, err := c.Ref(ctx, branch)
	if err != nil {
		return "", err
	}
	if ref.Object.SHA != expectedSHA {
		return "", fmt.Errorf("ref moved: expected %q, found %q", expectedSHA, ref.Object.SHA)
	}
	var current Commit
	if err := c.doJSON(ctx, http.MethodGet, "/git/commits/"+url.PathEscape(expectedSHA), nil, &current); err != nil {
		return "", err
	}
	entries, err := treeEntries(files)
	if err != nil {
		return "", err
	}
	var tree struct {
		SHA string `json:"sha"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/git/trees", map[string]any{
		"base_tree": current.Tree.SHA,
		"tree":      entries,
	}, &tree); err != nil {
		return "", err
	}

	var commit struct {
		SHA string `json:"sha"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/git/commits", map[string]any{
		"message": message,
		"tree":    tree.SHA,
		"parents": []string{expectedSHA},
	}, &commit); err != nil {
		return "", err
	}
	if err := c.doJSON(ctx, http.MethodPatch, "/git/refs/heads/"+branch, map[string]any{
		"sha":   commit.SHA,
		"force": false,
	}, nil); err != nil {
		return "", err
	}
	return commit.SHA, nil
}

func treeEntries(files []File) ([]map[string]any, error) {
	entries := make([]map[string]any, 0, len(files))
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		clean, err := validateRepositoryPath(file.Path)
		if err != nil {
			return nil, err
		}
		if seen[clean] {
			return nil, fmt.Errorf("duplicate file %q", clean)
		}
		seen[clean] = true
		entries = append(entries, map[string]any{
			"path": clean, "mode": "100644", "type": "blob", "content": string(file.Content),
		})
	}
	return entries, nil
}

func (c Client) CollaboratorPermission(ctx context.Context, login string) (string, error) {
	if !regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`).MatchString(login) {
		return "", fmt.Errorf("invalid collaborator login %q", login)
	}
	var result struct {
		Permission string `json:"permission"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/collaborators/"+url.PathEscape(login)+"/permission", nil, &result); err != nil {
		return "", err
	}
	return result.Permission, nil
}

type Issue struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

func (c Client) GetIssue(ctx context.Context, issueNumber int) (Issue, error) {
	var issue Issue
	if issueNumber < 1 {
		return issue, fmt.Errorf("issue number must be positive")
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/issues/%d", issueNumber), nil, &issue); err != nil {
		return issue, err
	}
	return issue, nil
}

func (c Client) UpsertStatusComment(ctx context.Context, issueNumber int, body string) error {
	if issueNumber < 1 {
		return fmt.Errorf("issue number must be positive")
	}
	const maxComment = 32 << 10
	if len(body) > maxComment {
		return fmt.Errorf("status comment exceeds %d bytes", maxComment)
	}
	if !strings.HasPrefix(body, statusMarker) {
		body = statusMarker + "\n" + body
	}
	var comments []struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
	}
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/issues/%d/comments?per_page=100", issueNumber), nil, &comments); err != nil {
		return err
	}
	for _, comment := range comments {
		if strings.Contains(comment.Body, statusMarker) {
			return c.doJSON(ctx, http.MethodPatch, fmt.Sprintf("/issues/comments/%d", comment.ID), map[string]string{"body": body}, nil)
		}
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/issues/%d/comments", issueNumber), map[string]string{"body": body}, nil)
}

func (c Client) SwapPhaseLabel(ctx context.Context, issueNumber int, target string) error {
	allowed := map[string]bool{}
	for _, label := range PhaseLabels {
		allowed[label] = true
	}
	if !allowed[target] {
		return fmt.Errorf("invalid phase label %q", target)
	}
	issue, err := c.GetIssue(ctx, issueNumber)
	if err != nil {
		return err
	}
	current := make(map[string]bool, len(issue.Labels))
	for _, label := range issue.Labels {
		current[label.Name] = true
	}
	for _, label := range PhaseLabels {
		if current[label] {
			if err := c.doJSON(ctx, http.MethodDelete,
				fmt.Sprintf("/issues/%d/labels/%s", issueNumber, url.PathEscape(label)), nil, nil); err != nil {
				return err
			}
		}
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/issues/%d/labels", issueNumber),
		map[string]any{"labels": []string{target}}, nil)
}

func (c Client) CreatePullRequest(ctx context.Context, branch, title, body string) (int, error) {
	if err := validateBranch(branch); err != nil {
		return 0, err
	}
	var result struct {
		Number int `json:"number"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/pulls", map[string]any{
		"title": title, "head": branch, "base": "main", "body": body,
	}, &result)
	return result.Number, err
}

type WorkflowRun struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

func (c Client) FindIssueWorkflowRun(ctx context.Context, issueNumber int, target string) ([]WorkflowRun, error) {
	query := url.Values{}
	query.Set("per_page", "100")
	var result struct {
		WorkflowRuns []WorkflowRun `json:"workflow_runs"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/actions/runs?"+query.Encode(), nil, &result); err != nil {
		return nil, err
	}
	names := map[string]string{
		"gossoon:do":     fmt.Sprintf("Doer #%d (gossoon:do)", issueNumber),
		"gossoon:review": fmt.Sprintf("Planner #%d (gossoon:review)", issueNumber),
	}
	expected, ok := names[target]
	if !ok {
		return nil, fmt.Errorf("target %q has no workflow run name", target)
	}
	var matches []WorkflowRun
	for _, run := range result.WorkflowRuns {
		if run.Name == expected {
			matches = append(matches, run)
		}
	}
	return matches, nil
}

func (c Client) StateBranches(ctx context.Context) ([]Ref, error) {
	var refs []Ref
	if err := c.doJSON(ctx, http.MethodGet, "/git/matching-refs/heads/gossoon/state/", nil, &refs); err != nil {
		return nil, err
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].Ref < refs[j].Ref })
	return refs, nil
}

func (c Client) doJSON(ctx context.Context, method, path string, body, dst any) error {
	if c.Owner == "" || c.Repository == "" || c.Token == "" {
		return fmt.Errorf("owner, repository, and token are required")
	}
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = "https://api.github.com/repos/" + url.PathEscape(c.Owner) + "/" + url.PathEscape(c.Repository)
	} else {
		base += "/repos/" + url.PathEscape(c.Owner) + "/" + url.PathEscape(c.Repository)
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal GitHub request: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return fmt.Errorf("create GitHub request: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("Authorization", "Bearer "+c.Token)
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("GitHub request: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxAPIResponse+1))
	if err != nil {
		return fmt.Errorf("read GitHub response: %w", err)
	}
	if len(data) > maxAPIResponse {
		return fmt.Errorf("GitHub response exceeds %d bytes", maxAPIResponse)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return &HTTPError{StatusCode: response.StatusCode, Status: response.Status, Body: string(data)}
	}
	if dst == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode GitHub response: %w", err)
	}
	return nil
}

func validateBranch(branch string) error {
	if branch == "" || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") ||
		strings.Contains(branch, "..") || strings.ContainsAny(branch, "~^:?*[\\") ||
		!regexp.MustCompile(`^[A-Za-z0-9._/-]+$`).MatchString(branch) {
		return fmt.Errorf("invalid branch %q", branch)
	}
	return nil
}

func validateRepositoryPath(path string) (string, error) {
	clean := strings.TrimSpace(strings.ReplaceAll(path, "\\", "/"))
	if clean != path || clean == "" || strings.HasPrefix(clean, "/") ||
		clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return "", fmt.Errorf("invalid repository path %q", path)
	}
	return clean, nil
}
