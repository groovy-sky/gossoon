package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
	"github.com/groovy-sky/gossoon/internal/goquality"
	"github.com/groovy-sky/gossoon/internal/inference"
	"github.com/groovy-sky/gossoon/internal/mcpserver"
)

// maxFileContextBytes keeps the current files well inside the model's context.
const maxFileContextBytes = 24 << 10

type fileBlock struct {
	path, content string
}

var blockPathRe = regexp.MustCompile(`(?:[\w.-]+/)*[\w-][\w.-]*\.(?:go|md|txt)\b|(?:[\w.-]+/)+\.gitkeep`)

// parseFileBlocks reads the files in a reply. A block counts only if it is
// labelled with a path, in its opening line, the line above it, or a first-line
// comment. It also reports whether the reply ended inside a block.
func parseFileBlocks(reply string) (files []fileBlock, cut bool) {
	lines := strings.Split(strings.ReplaceAll(reply, "\r\n", "\n"), "\n")
	label := ""
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		fence, info := fenceOf(line)
		if fence == "" {
			if line != "" {
				label = line
			}
			continue
		}
		name := lastPath(info)
		if name == "" && len(label) <= 160 {
			name = lastPath(label)
		}
		label = ""
		end := closingFence(lines, i+1, fence, path.Ext(name) == ".md")
		if end < 0 {
			return files, true
		}
		body := lines[i+1 : end]
		i = end
		if name == "" && len(body) > 0 && strings.HasPrefix(strings.TrimSpace(body[0]), "//") {
			name = lastPath(body[0])
		}
		content := strings.Join(body, "\n") + "\n"
		if len(body) == 0 {
			content = ""
		}
		language, _, _ := strings.Cut(info, " ")
		if name == "" || !languageFits(name, language, content) {
			continue
		}
		files = append(files, fileBlock{path: name, content: content})
	}
	return files, false
}

func fenceOf(line string) (fence, info string) {
	for _, mark := range []string{"`", "~"} {
		info = strings.TrimLeft(line, mark)
		if count := len(line) - len(info); count >= 3 {
			return strings.Repeat(mark, count), strings.TrimSpace(info)
		}
	}
	return "", ""
}

// closingFence returns the line that ends a block. Markdown files may contain
// fences of their own, so theirs is the last one before the next labelled file.
func closingFence(lines []string, start int, fence string, markdown bool) int {
	end := -1
	for i := start; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if markdown && end >= 0 && strings.HasPrefix(line, "#") && lastPath(line) != "" &&
			i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), "```") {
			return end
		}
		if line == fence {
			if !markdown {
				return i
			}
			end = i
		}
	}
	return end
}

func lastPath(text string) string {
	matches := blockPathRe.FindAllString(text, -1)
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1]
}

// languageFits rejects shell commands and fragments that merely mention a file.
func languageFits(name, language, content string) bool {
	switch language {
	case "bash", "sh", "shell", "console":
		return false
	}
	if path.Ext(name) != ".go" {
		return true
	}
	return strings.HasPrefix(content, "package ") || strings.Contains(content, "\npackage ")
}

// fileContext shows the model the current Go and documentation files for the
// step. Read-only sibling packages are filtered via a go/parser import
// dependency map and reduced to their exported API signatures (skipping
// sibling *_test.go files) so late-step prompts stay compact and KV-cacheable.
func fileContext(candidateRoot string, editableDirs []string, frozen map[string]bool) (string, error) {
	workspace := filepath.Join(candidateRoot, "workspace")
	projects := map[string]bool{}
	editableSet := map[string]bool{}
	for _, dir := range editableDirs {
		clean := strings.TrimSuffix(filepath.ToSlash(dir), "/")
		editableSet[clean] = true
		project, _, _ := strings.Cut(clean, "/")
		projects[project] = true
	}
	var editable, otherGo, otherMD []string
	pkgDeps := map[string][]string{}
	isEditableFile := func(relative string) bool {
		for _, dir := range editableDirs {
			if dir == "workspace" || strings.HasPrefix(relative, strings.TrimSuffix(dir, "/")+"/") {
				return true
			}
		}
		return false
	}
	err := filepath.WalkDir(workspace, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !d.Type().IsRegular() {
			return walkErr
		}
		relative, err := filepath.Rel(workspace, p)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		project, _, _ := strings.Cut(relative, "/")
		if !projects[project] && !projects["workspace"] {
			return nil
		}
		isGo := strings.HasSuffix(relative, ".go")
		isMD := strings.HasSuffix(relative, ".md")
		if !isGo && !isMD {
			return nil
		}
		// Parse imports from all project .go files (including frozen tests in
		// editable dirs) so the dependency map sees sibling imports even on attempt 1.
		if isGo && (isEditableFile(relative) || !strings.HasSuffix(relative, "_test.go")) {
			dir := path.Dir(relative)
			if isEditableFile(relative) {
				editableSet[dir] = true
			}
			if data, readErr := os.ReadFile(p); readErr == nil {
				if deps := goquality.LocalImports(relative, string(data), contracts.WorkspaceImportPrefix); len(deps) > 0 {
					pkgDeps[dir] = append(pkgDeps[dir], deps...)
				}
			}
		}
		if frozen[relative] {
			return nil
		}
		if isEditableFile(relative) {
			editable = append(editable, relative)
			return nil
		}
		if isGo {
			if !strings.HasSuffix(relative, "_test.go") {
				otherGo = append(otherGo, relative)
			}
			return nil
		}
		otherMD = append(otherMD, relative)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(editable)
	sort.Strings(otherGo)
	sort.Strings(otherMD)

	// Transitive closure of local packages imported by editable directories.
	relatedDirs := map[string]bool{}
	queue := make([]string, 0, len(editableDirs))
	for dir := range editableSet {
		queue = append(queue, dir)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, dep := range pkgDeps[cur] {
			if editableSet[dep] || relatedDirs[dep] {
				continue
			}
			relatedDirs[dep] = true
			queue = append(queue, dep)
		}
	}
	// If the editable package has no local imports yet (for example attempt 1 of
	// a new cmd/ step), expose non-cmd sibling packages in the same project.
	if len(relatedDirs) == 0 {
		for _, rel := range otherGo {
			dir := path.Dir(rel)
			if path.Base(path.Dir(dir)) != "cmd" {
				relatedDirs[dir] = true
			}
		}
	}

	var b strings.Builder
	// Put read-only related package APIs first: they do not change across retries,
	// so keeping them ahead of editable files preserves llama-server's KV cache.
	for _, relative := range otherGo {
		if !relatedDirs[path.Dir(relative)] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(relative)))
		if err != nil {
			return "", err
		}
		api, apiErr := goquality.ExportedAPI(relative, string(data))
		if apiErr == nil && api != "" {
			if b.Len()+len(api) <= maxFileContextBytes {
				fmt.Fprintf(&b, "\n### %s (read-only exported API)\n~~~~\n%s\n~~~~\n", relative, api)
			}
			continue
		}
		if outline, outErr := goquality.OutlineFile(relative, string(data)); outErr == nil {
			fmt.Fprintf(&b, "\n### %s (read-only declarations)\n%s\n", relative,
				strings.TrimSpace(goquality.FormatOutline([]goquality.FileOutline{outline})))
		}
	}
	for _, relative := range editable {
		data, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(relative)))
		if err != nil {
			return "", err
		}
		if b.Len()+len(data) <= maxFileContextBytes {
			fmt.Fprintf(&b, "\n### %s\n~~~~\n%s\n~~~~\n", relative, strings.TrimRight(string(data), "\n"))
		} else if api, apiErr := goquality.ExportedAPI(relative, string(data)); apiErr == nil && api != "" {
			fmt.Fprintf(&b, "\n### %s (exported API only, too large to show)\n~~~~\n%s\n~~~~\n", relative, api)
		} else if outline, err := goquality.OutlineFile(relative, string(data)); err == nil {
			fmt.Fprintf(&b, "\n### %s (declarations only, too large to show)\n%s\n", relative,
				strings.TrimSpace(goquality.FormatOutline([]goquality.FileOutline{outline})))
		}
	}
	for _, relative := range otherMD {
		if len(relatedDirs) > 0 && !relatedDirs[path.Dir(relative)] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(workspace, filepath.FromSlash(relative)))
		if err != nil {
			return "", err
		}
		if b.Len()+len(data) <= maxFileContextBytes {
			fmt.Fprintf(&b, "\n### %s\n~~~~\n%s\n~~~~\n", relative, strings.TrimRight(string(data), "\n"))
		}
	}
	if b.Len() == 0 {
		return "\n\n## Current Files\nNone yet.\n", nil
	}
	return "\n\n## Current Files\n" + b.String(), nil
}

// combineCopies keeps one block for each path. A model that loses track sends a
// file again, often as a fragment, which must not replace the complete file. The
// copy declaring the most names wins (of equal copies, the later one), and gets
// back the exported declarations that only the other copies have and that no
// other file of the package declares.
func combineCopies(workspaceDir string, files []fileBlock) (kept []fileBlock, repeated []string) {
	declared := func(content string) int {
		names := map[string]bool{}
		for _, name := range goquality.DeclNames(content) {
			names[name] = true
		}
		return len(names)
	}
	index := map[string]int{}
	others := map[string][]string{}
	for _, file := range files {
		at, seen := index[file.path]
		if !seen {
			index[file.path] = len(kept)
			kept = append(kept, file)
			continue
		}
		if !slices.Contains(repeated, file.path) {
			repeated = append(repeated, file.path)
		}
		if declared(file.content) >= declared(kept[at].content) {
			kept[at], file = file, kept[at]
		}
		others[file.path] = append(others[file.path], file.content)
	}
	for _, name := range repeated {
		dir := path.Dir(name)
		siblings := map[string]string{}
		onDisk, _ := filepath.Glob(filepath.Join(workspaceDir, filepath.FromSlash(dir), "*.go"))
		for _, match := range onDisk {
			if data, err := os.ReadFile(match); err == nil {
				siblings[path.Join(dir, filepath.Base(match))] = string(data)
			}
		}
		for _, file := range kept {
			if path.Dir(file.path) == dir {
				siblings[file.path] = file.content
			}
		}
		delete(siblings, name)
		var elsewhere []string
		for _, content := range siblings {
			elsewhere = append(elsewhere, goquality.DeclNames(content)...)
		}
		for _, other := range others[name] {
			kept[index[name]].content, _ = goquality.RestoreDroppedDecls(other, kept[index[name]].content, elsewhere)
		}
	}
	return kept, repeated
}

// isInferenceTimeoutError reports whether a model request ran out of time.
func isInferenceTimeoutError(err error) bool {
	var netErr net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) && netErr.Timeout()
}

type saveFilesResult struct {
	notes            string
	completionTokens int
	finishReason     string
	repairs          int
}

// saveFiles asks the model for whole files and saves them through the same
// checks as the write tool. It returns what the model should be told about
// files that were not saved; a slow or cut-off reply is reported the same way.
func saveFiles(ctx context.Context, client *inference.Client, profile config.Profile,
	systemPrompt, request, workspaceDir string, scope mcpToolScope) (string, error) {
	res, err := saveFilesWithStats(ctx, client, profile, systemPrompt, request, workspaceDir, scope)
	return res.notes, err
}

// maxThinkingTokens matches --reasoning-budget in containers/model.Dockerfile.
const maxThinkingTokens = 2048

func saveFilesWithStats(ctx context.Context, client *inference.Client, profile config.Profile,
	systemPrompt, request, workspaceDir string, scope mcpToolScope) (saveFilesResult, error) {
	// A reply carries whole files, which takes longer than one tool call.
	profile.TimeoutSeconds *= 2
	messages := []inference.Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: request},
	}
	if profile.EnableThinking {
		// Thinking uses output tokens and time on top of the files themselves,
		// capped by the server's --reasoning-budget.
		promptTokens, err := client.CountChatTokens(ctx, messages)
		if err != nil {
			return saveFilesResult{}, err
		}
		extra := min(profile.MaxOutputTokens, maxThinkingTokens)
		available := profile.ContextTokens - client.SafetyTokens - promptTokens
		switch {
		case available >= profile.MaxOutputTokens+extra:
			profile.MaxOutputTokens += extra
			profile.TimeoutSeconds = profile.TimeoutSeconds * 3 / 2
		case extra >= maxThinkingTokens && available >= profile.MaxOutputTokens+maxThinkingTokens/2+64:
			// Leave a small margin for tokenization differences between /tokenize and completion usage.
			profile.MaxOutputTokens = available - 64
			profile.TimeoutSeconds = profile.TimeoutSeconds * 3 / 2
		default:
			fmt.Fprintf(os.Stderr, "gossoon: prompt of %d tokens leaves no room for thinking\n", promptTokens)
			profile.EnableThinking = false
		}
	}
	reply, err := client.CompleteTextMessages(ctx, profile, messages)
	res := saveFilesResult{
		completionTokens: reply.CompletionTokens,
		finishReason:     reply.FinishReason,
	}
	switch {
	case ctx.Err() == nil && isInferenceTimeoutError(err):
		res.notes = "Your reply took too long and was lost. Send only the files you need to change."
		res.finishReason = "timeout"
		return res, nil
	case err != nil && !errors.Is(err, inference.ErrCompletionTruncated):
		return res, err
	}
	answer := string(reply.Raw)
	// Code drafted while thinking must not be saved if the server leaves it inline.
	if end := strings.LastIndex(answer, "</think>"); end >= 0 {
		answer = answer[end+len("</think>"):]
		res.repairs++
	}
	files, cut := parseFileBlocks(answer)
	var notes []string
	if cut || errors.Is(err, inference.ErrCompletionTruncated) {
		notes = append(notes, "Your reply was cut off, so the last file was not saved. Send fewer files, keeping them short.")
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "gossoon: reply contained no labelled file blocks")
		notes = append(notes, "No file was found in your reply. Put the path on its own line, such as `### dir/file.go`, "+
			"directly above a code block holding the complete file.")
		res.notes = strings.Join(notes, "\n")
		return res, nil
	}
	server, err := mcpserver.New(workspaceDir, mcpserver.DefaultLimits(), log.New(io.Discard, "", 0))
	if err != nil {
		return res, err
	}
	executor := newLocalExecutor(server, workspaceDir, scope)
	for i, file := range files {
		target := stripWorkspacePrefix(strings.TrimPrefix(file.path, "./"))
		// A bare file name means the step's only editable directory.
		if !strings.Contains(target, "/") && len(scope.allowedWriteDirs) == 1 {
			target = path.Join(scope.allowedWriteDirs[0], target)
		}
		files[i].path = target
	}
	files, repeated := combineCopies(workspaceDir, files)
	res.repairs += len(repeated)
	for _, target := range repeated {
		fmt.Fprintf(os.Stderr, "gossoon: reply repeated %q; combined its copies\n", target)
		notes = append(notes, fmt.Sprintf("%s was sent more than once, so its copies were combined. Send each file once.", target))
	}
	for _, file := range files {
		target := file.path
		args, err := json.Marshal(map[string]any{"path": target, "content": file.content, "overwrite": true})
		if err != nil {
			return res, err
		}
		output, err := executor.ExecuteTool(ctx, "coreutils_write_file", string(args))
		var result struct {
			Success *bool
			Message string
		}
		if err == nil && json.Unmarshal([]byte(output), &result) == nil && result.Success != nil && !*result.Success {
			err = errors.New(result.Message)
		}
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s was not saved: %v", target, err))
		}
	}
	res.repairs += executor.repairs
	res.notes = strings.Join(notes, "\n")
	return res, nil
}
