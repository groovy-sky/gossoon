package taskmenu

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/groovy-sky/gossoon/internal/config"
	"github.com/groovy-sky/gossoon/internal/contracts"
)

const (
	BeginMarker = "# gossoon-task-options-begin"
	EndMarker   = "# gossoon-task-options-end"
)

type Task struct {
	ID   string
	Path string
}

type Result struct {
	Tasks   []Task
	Changed bool
}

func Sync(root, workflowPath string, check bool) (Result, error) {
	tasks, err := Discover(root)
	if err != nil {
		return Result{}, err
	}
	absoluteWorkflow := filepath.Join(root, filepath.FromSlash(workflowPath))
	data, err := os.ReadFile(absoluteWorkflow)
	if err != nil {
		return Result{}, fmt.Errorf("read workflow: %w", err)
	}
	updated, err := replaceOptions(string(data), tasks)
	if err != nil {
		return Result{}, fmt.Errorf("%s: %w", workflowPath, err)
	}
	changed := updated != string(data)
	result := Result{Tasks: tasks, Changed: changed}
	if check && changed {
		return result, fmt.Errorf("task menu is stale; run gossoon sync-task-menu --root %s", root)
	}
	if !changed || check {
		return result, nil
	}
	temp, err := os.CreateTemp(filepath.Dir(absoluteWorkflow), ".task-menu-*")
	if err != nil {
		return result, fmt.Errorf("create temporary workflow: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.WriteString(updated); err != nil {
		temp.Close()
		return result, fmt.Errorf("write temporary workflow: %w", err)
	}
	if err := temp.Chmod(0o644); err != nil {
		temp.Close()
		return result, fmt.Errorf("chmod temporary workflow: %w", err)
	}
	if err := temp.Close(); err != nil {
		return result, fmt.Errorf("close temporary workflow: %w", err)
	}
	if err := os.Rename(tempName, absoluteWorkflow); err != nil {
		return result, fmt.Errorf("replace workflow: %w", err)
	}
	return result, nil
}

func Discover(root string) ([]Task, error) {
	workspace := filepath.Join(root, "workspace")
	var tasks []Task
	seen := make(map[string]string)
	err := filepath.WalkDir(workspace, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s traverses a symlink", relative)
		}
		if entry.IsDir() || entry.Name() != "task.json" {
			return nil
		}
		var task contracts.Task
		if err := config.DecodeFile(path, &task); err != nil {
			return err
		}
		if err := task.Validate(); err != nil {
			return fmt.Errorf("%s: %w", relative, err)
		}
		if previous, ok := seen[task.TaskID]; ok {
			return fmt.Errorf("duplicate task_id %q in %s and %s", task.TaskID, previous, relative)
		}
		seen[task.TaskID] = relative
		tasks = append(tasks, Task{ID: task.TaskID, Path: relative})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("discover tasks: %w", err)
	}
	if len(tasks) == 0 {
		return nil, fmt.Errorf("no workspace task files found")
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].Path < tasks[j].Path })
	return tasks, nil
}

func replaceOptions(content string, tasks []Task) (string, error) {
	lines := strings.SplitAfter(content, "\n")
	begin, end := -1, -1
	indent := ""
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch trimmed {
		case BeginMarker:
			if begin != -1 {
				return "", fmt.Errorf("duplicate begin marker")
			}
			begin = index
			indent = line[:len(line)-len(strings.TrimLeft(line, " "))]
		case EndMarker:
			if end != -1 {
				return "", fmt.Errorf("duplicate end marker")
			}
			end = index
		}
	}
	if begin == -1 || end == -1 || end <= begin {
		return "", fmt.Errorf("task option markers are missing or ordered incorrectly")
	}
	generated := make([]string, 0, len(tasks))
	for _, task := range tasks {
		generated = append(generated, indent+"- "+strconv.Quote(task.Path)+"\n")
	}
	updated := append([]string{}, lines[:begin+1]...)
	updated = append(updated, generated...)
	updated = append(updated, lines[end:]...)
	return strings.Join(updated, ""), nil
}
