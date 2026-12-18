package tui

import (
	"fmt"
	"os"
	"strings"
)

var FilterPresets = []string{
	"**/node_modules/**",
	"**/.git/**",
	"**/build/**",
	"**/venv*/**",
	"**/.venv/**",
	"**/__pycache__/**",
}

func HasFilter(path, pattern string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	target := "- " + pattern
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimRight(line, "\r") == target {
			return true
		}
	}
	return false
}

// ToggleFilter adds or removes "- <pattern>" in filter.txt atomically.
func ToggleFilter(path, pattern string) (enabled bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	target := "- " + pattern
	rawLines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	var out []string
	found := false
	for _, line := range rawLines {
		if strings.TrimRight(line, "\r") == target {
			found = true
			continue
		}
		out = append(out, line)
	}
	if !found {
		out = append(out, target)
	}
	tmp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	content := strings.Join(out, "\n") + "\n"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	return !found, nil
}
