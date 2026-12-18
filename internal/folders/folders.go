package folders

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
)

const (
	beginMarker  = "# BEGIN gdrive-sync selective folders (managed)"
	endMarker    = "# END gdrive-sync selective folders"
	sentinelRule = "+ /RCLONE_TEST"
)

// ListRemote lists top-level directory names on remote (e.g. "gdrive:").
func ListRemote(ctx context.Context, runner rclone.Runner, remote string) ([]string, error) {
	out, stderr, err := runner.Run(ctx, []string{"lsf", "--dirs-only", remote})
	if err != nil {
		if msg := strings.TrimSpace(stderr); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	var dirs []string
	seen := make(map[string]struct{})
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSuffix(strings.TrimSpace(line), "/")
		if name == "" {
			continue
		}
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			dirs = append(dirs, name)
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}

// ValidateName checks a new top-level Drive folder name.
func ValidateName(name string) (string, error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return "", errors.New(i18n.T("el nombre de la carpeta no puede estar vacío", "folder name cannot be empty"))
	}
	if clean == "." || clean == ".." || clean == "RCLONE_TEST" ||
		strings.ContainsAny(clean, "/\\\x00\n\r") {
		return "", errors.New(i18n.T("nombre de carpeta inválido", "invalid folder name"))
	}
	return clean, nil
}

// CreateRemote creates a top-level folder inside remote via rclone mkdir.
func CreateRemote(ctx context.Context, runner rclone.Runner, remote, name string) (string, error) {
	clean, err := ValidateName(name)
	if err != nil {
		return "", err
	}
	target := remote + clean
	if !strings.HasSuffix(remote, ":") && !strings.HasSuffix(remote, "/") {
		target = remote + "/" + clean
	}
	if _, stderr, err := runner.Run(ctx, []string{"mkdir", target}); err != nil {
		if msg := strings.TrimSpace(stderr); msg != "" {
			return "", fmt.Errorf("%w: %s", err, msg)
		}
		return "", err
	}
	return clean, nil
}

// ReadSelection parses filterPath and returns whether selective mode is enabled
// and which top-level folders are currently included.
func ReadSelection(filterPath string) (selective bool, selected []string, err error) {
	data, err := os.ReadFile(filterPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil, nil
		}
		return false, nil, err
	}
	inBlock := false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == beginMarker {
			inBlock = true
			selective = true
			continue
		}
		if line == endMarker {
			inBlock = false
			continue
		}
		if inBlock && strings.HasPrefix(line, "+ /") && strings.HasSuffix(line, "/**") {
			name := strings.TrimSuffix(strings.TrimPrefix(line, "+ /"), "/**")
			if name != "" {
				selected = append(selected, name)
			}
		}
	}
	sort.Strings(selected)
	return selective, selected, nil
}

// WriteSelection atomically updates filterPath.
// When selective is true and folders are non-empty, it ensures "+ /RCLONE_TEST"
// appears first, keeps all user exclusions before the "+ /Folder/**" rules, and
// appends "- *" at the end. When selective is false, it removes the managed
// rules while preserving all user exclusions.
func WriteSelection(filterPath string, selective bool, selected []string) error {
	var userLines []string
	if data, err := os.ReadFile(filterPath); err == nil {
		inBlock := false
		for _, raw := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
			trimmed := strings.TrimSpace(raw)
			if trimmed == beginMarker {
				inBlock = true
				continue
			}
			if trimmed == endMarker {
				inBlock = false
				continue
			}
			if inBlock || trimmed == sentinelRule {
				continue
			}
			userLines = append(userLines, raw)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	// Trim trailing blank lines from userLines to keep output tidy.
	for len(userLines) > 0 && strings.TrimSpace(userLines[len(userLines)-1]) == "" {
		userLines = userLines[:len(userLines)-1]
	}

	var out []string
	if selective && len(selected) > 0 {
		out = append(out, sentinelRule)
		out = append(out, userLines...)
		out = append(out, "", beginMarker)

		uniq := uniqueSorted(selected)
		for _, name := range uniq {
			out = append(out, fmt.Sprintf("+ /%s/**", name))
		}
		out = append(out, "- *", endMarker)
	} else {
		out = append(out, userLines...)
	}

	if err := os.MkdirAll(filepath.Dir(filterPath), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp.%d", filterPath, os.Getpid())
	content := strings.Join(out, "\n") + "\n"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filterPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func uniqueSorted(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	var out []string
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it == "" {
			continue
		}
		if _, ok := seen[it]; !ok {
			seen[it] = struct{}{}
			out = append(out, it)
		}
	}
	sort.Strings(out)
	return out
}
