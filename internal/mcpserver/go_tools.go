package mcpserver

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/groovy-sky/gossoon/internal/goquality"
	"github.com/groovy-sky/gossoon/internal/mcpproto"
)

func runEditFile(_ context.Context, s *Server, arguments map[string]any) (payload, error) {
	relative, err := requireString(arguments, "path")
	if err != nil {
		return payload{}, err
	}
	oldText, err := requireString(arguments, "old_text")
	if err != nil {
		return payload{}, err
	}
	newText, err := requireString(arguments, "new_text")
	if err != nil {
		return payload{}, err
	}
	if oldText == "" {
		return payload{}, fail(mcpproto.ErrorInvalidArguments, "\"old_text\" must not be empty")
	}
	path, err := s.resolvePath(relative)
	if err != nil {
		return payload{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return payload{}, fail(mcpproto.ErrorInvalidArguments, "file does not exist")
		}
		return payload{}, fail(mcpproto.ErrorToolError, "file could not be inspected")
	}
	if !info.Mode().IsRegular() {
		return payload{}, fail(mcpproto.ErrorInvalidArguments, "path is not a regular file")
	}
	if info.Size() > int64(s.limits.MaxFileWriteBytes) {
		return payload{}, fail(mcpproto.ErrorResultTooLarge, "file exceeds the editable size limit")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsPermission(err) {
			return payload{}, fail(mcpproto.ErrorPermissionDenied, "file is not readable")
		}
		return payload{}, fail(mcpproto.ErrorToolError, "file could not be read")
	}
	content := string(data)
	count := strings.Count(content, oldText)
	if count == 0 {
		return payload{}, fail(mcpproto.ErrorInvalidArguments, "\"old_text\" was not found in %s", relative)
	}
	if count > 1 {
		return payload{}, fail(mcpproto.ErrorInvalidArguments, "\"old_text\" matched %d times in %s; include more surrounding context for a unique match", count, relative)
	}
	updated := strings.Replace(content, oldText, newText, 1)
	if len(updated) > s.limits.MaxFileWriteBytes {
		return payload{}, fail(mcpproto.ErrorInvalidArguments, "resulting file exceeds the allowed size")
	}
	if err := os.WriteFile(path, []byte(updated), info.Mode().Perm()); err != nil {
		if os.IsPermission(err) {
			return payload{}, fail(mcpproto.ErrorPermissionDenied, "file could not be written")
		}
		return payload{}, fail(mcpproto.ErrorToolError, "file could not be written")
	}
	return payload{
		Output: relative,
		Metadata: map[string]any{
			"path":  relative,
			"bytes": len(updated),
		},
	}, nil
}

func runGoOutline(_ context.Context, s *Server, arguments map[string]any) (payload, error) {
	relative, _ := arguments["path"].(string)
	if relative == "" {
		relative = "."
	}
	path, err := s.resolvePath(relative)
	if err != nil {
		return payload{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return payload{}, fail(mcpproto.ErrorToolError, "path could not be inspected")
	}
	var outlines []goquality.FileOutline
	truncated := false
	switch {
	case info.Mode().IsRegular():
		if !strings.HasSuffix(path, ".go") {
			return payload{}, fail(mcpproto.ErrorInvalidArguments, "path must be a .go file or directory")
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return payload{}, fail(mcpproto.ErrorToolError, "file could not be read")
		}
		outline, parseErr := goquality.OutlineFile(relative, string(data))
		if parseErr != nil {
			return payload{}, fail(mcpproto.ErrorInvalidArguments, "%s", parseErr.Error())
		}
		outlines = []goquality.FileOutline{outline}
	case info.IsDir():
		outlines, truncated, err = goquality.OutlineDir(path, 50)
		if err != nil {
			return payload{}, fail(mcpproto.ErrorInvalidArguments, "%s", err.Error())
		}
	default:
		return payload{}, fail(mcpproto.ErrorInvalidArguments, "path must be a regular .go file or directory")
	}
	output := goquality.FormatOutline(outlines)
	if output == "" {
		output = "no .go files found\n"
	}
	return payload{
		Output:    output,
		Truncated: truncated,
		Metadata: map[string]any{
			"path":  relative,
			"files": len(outlines),
		},
	}, nil
}

func runGoCheck(_ context.Context, s *Server, arguments map[string]any) (payload, error) {
	relative, _ := arguments["path"].(string)
	if relative == "" {
		relative = "."
	}
	path, err := s.resolvePath(relative)
	if err != nil {
		return payload{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return payload{}, fail(mcpproto.ErrorToolError, "path could not be inspected")
	}
	var files []string
	truncated := false
	switch {
	case info.Mode().IsRegular():
		if !strings.HasSuffix(path, ".go") {
			return payload{}, fail(mcpproto.ErrorInvalidArguments, "path must be a .go file or directory")
		}
		files = []string{path}
	case info.IsDir():
		err = filepath.WalkDir(path, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if p != path && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			files = append(files, p)
			return nil
		})
		if err != nil {
			return payload{}, fail(mcpproto.ErrorToolError, "directory could not be scanned")
		}
		sort.Strings(files)
		if len(files) > 50 {
			files = files[:50]
			truncated = true
		}
	default:
		return payload{}, fail(mcpproto.ErrorInvalidArguments, "path must be a regular .go file or directory")
	}

	var b strings.Builder
	totalIssues := 0
	totalWarnings := 0
	for _, f := range files {
		data, readErr := os.ReadFile(f)
		if readErr != nil {
			return payload{}, fail(mcpproto.ErrorToolError, "file could not be read")
		}
		rel := s.relativePath(f)
		report := goquality.CheckSource(rel, string(data))
		totalIssues += len(report.Issues)
		totalWarnings += len(report.Warnings)
		if len(report.Issues) == 0 && len(report.Warnings) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s:\n", rel)
		for _, issue := range report.Issues {
			fmt.Fprintf(&b, "  ERROR: %s\n", issue)
		}
		for _, warn := range report.Warnings {
			fmt.Fprintf(&b, "  WARN: %s\n", warn)
		}
	}
	output := b.String()
	if output == "" {
		output = fmt.Sprintf("all %d .go file(s) clean\n", len(files))
	}
	return payload{
		Output:    output,
		Truncated: truncated,
		Metadata: map[string]any{
			"path":     relative,
			"files":    len(files),
			"issues":   totalIssues,
			"warnings": totalWarnings,
			"clean":    totalIssues == 0,
		},
	}, nil
}

func runGoCleanup(_ context.Context, s *Server, arguments map[string]any) (payload, error) {
	relative, err := requireString(arguments, "path")
	if err != nil {
		return payload{}, err
	}
	path, err := s.resolvePath(relative)
	if err != nil {
		return payload{}, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return payload{}, fail(mcpproto.ErrorInvalidArguments, "path does not exist")
		}
		return payload{}, fail(mcpproto.ErrorToolError, "path could not be inspected")
	}
	var targets []string
	switch {
	case info.Mode().IsRegular():
		if !strings.HasSuffix(relative, ".go") {
			return payload{}, fail(mcpproto.ErrorInvalidArguments, "path must be a .go file or directory")
		}
		targets = []string{path}
	case info.IsDir():
		walkErr := filepath.WalkDir(path, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() {
				if p != path && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			fi, statErr := d.Info()
			if statErr != nil || fi.Mode().Perm()&0o200 == 0 {
				return nil
			}
			targets = append(targets, p)
			return nil
		})
		if walkErr != nil {
			return payload{}, fail(mcpproto.ErrorToolError, "directory could not be scanned")
		}
		sort.Strings(targets)
		if len(targets) > 50 {
			targets = targets[:50]
		}
	default:
		return payload{}, fail(mcpproto.ErrorInvalidArguments, "path must be a regular .go file or directory")
	}

	var b strings.Builder
	anyChanged := false
	anyFormatted := false
	anyImportsFixed := false
	var allRemoved []string
	totalRemaining := 0
	for _, target := range targets {
		fi, statErr := os.Lstat(target)
		if statErr != nil || !fi.Mode().IsRegular() {
			continue
		}
		if fi.Size() > int64(s.limits.MaxFileWriteBytes) {
			return payload{}, fail(mcpproto.ErrorResultTooLarge, "file exceeds the editable size limit")
		}
		data, readErr := os.ReadFile(target)
		if readErr != nil {
			return payload{}, fail(mcpproto.ErrorToolError, "file could not be read")
		}
		rel := s.relativePath(target)
		res, cleanErr := goquality.CleanupSource(rel, string(data))
		if cleanErr != nil {
			if len(targets) == 1 {
				return payload{}, fail(mcpproto.ErrorInvalidArguments, "%s", cleanErr.Error())
			}
			fmt.Fprintf(&b, "%s: error=%s\n", rel, cleanErr.Error())
			totalRemaining++
			continue
		}
		if len(res.Content) > s.limits.MaxFileWriteBytes {
			return payload{}, fail(mcpproto.ErrorInvalidArguments, "cleaned file exceeds the allowed size")
		}
		if res.Changed {
			if err := os.WriteFile(target, []byte(res.Content), fi.Mode().Perm()); err != nil {
				if os.IsPermission(err) {
					return payload{}, fail(mcpproto.ErrorPermissionDenied, "file could not be written")
				}
				return payload{}, fail(mcpproto.ErrorToolError, "file could not be written")
			}
		}
		anyChanged = anyChanged || res.Changed
		anyFormatted = anyFormatted || res.Formatted
		anyImportsFixed = anyImportsFixed || res.ImportsFixed
		allRemoved = append(allRemoved, res.RemovedVars...)
		totalRemaining += len(res.RemainingIssues)
		fmt.Fprintf(&b, "%s: changed=%t formatted=%t imports_fixed=%t removed_vars=%d",
			rel, res.Changed, res.Formatted, res.ImportsFixed, len(res.RemovedVars))
		if len(res.RemovedVars) > 0 {
			fmt.Fprintf(&b, " (%s)", strings.Join(res.RemovedVars, ", "))
		}
		b.WriteByte('\n')
		for _, issue := range res.RemainingIssues {
			fmt.Fprintf(&b, "  REMAINING: %s\n", issue)
		}
	}
	if len(targets) == 0 {
		fmt.Fprintf(&b, "%s: no writable .go files found\n", relative)
	}
	return payload{
		Output: b.String(),
		Metadata: map[string]any{
			"path":             relative,
			"files":            len(targets),
			"changed":          anyChanged,
			"formatted":        anyFormatted,
			"imports_fixed":    anyImportsFixed,
			"removed_vars":     allRemoved,
			"remaining_issues": totalRemaining,
		},
	}, nil
}
