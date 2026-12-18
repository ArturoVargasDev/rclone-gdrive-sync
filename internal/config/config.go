package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	LocalDir            string
	Remote              string
	LogFile             string
	FilterFile          string
	WorkDir             string
	TrashBase           string
	TrashRetentionDays  int
	LogMaxBytes         int64
	TPSLimit            int
	TPSLimitBurst       int
	Transfers           int
	Checkers            int
	DriveExportFormats  string
	DriveChunkSize      string
	EnableNotifications bool
	Lang                string

	Home       string
	ConfigFile string
	LockFile   string
	TimerUnit  string
}

func Default(home, xdgConfig, xdgRuntime string) *Config {
	if xdgConfig == "" {
		xdgConfig = filepath.Join(home, ".config")
	}
	workDir := filepath.Join(home, ".local", "share", "rclone", "bisync_workdir")
	lockDir := xdgRuntime
	if lockDir == "" {
		lockDir = workDir
	}
	return &Config{
		LocalDir:            filepath.Join(home, "GoogleDrive"),
		Remote:              "gdrive:",
		LogFile:             filepath.Join(home, ".local", "share", "rclone", "gdrive-sync.log"),
		FilterFile:          filepath.Join(xdgConfig, "gdrive-sync", "filter.txt"),
		WorkDir:             workDir,
		TrashBase:           filepath.Join(home, ".local", "share", "rclone", "trash"),
		TrashRetentionDays:  30,
		LogMaxBytes:         5242880,
		TPSLimit:            8,
		TPSLimitBurst:       8,
		Transfers:           4,
		Checkers:            8,
		DriveExportFormats:  "docx,xlsx,pptx",
		DriveChunkSize:      "64M",
		EnableNotifications: true,
		Lang:                "",
		Home:                home,
		ConfigFile:          filepath.Join(xdgConfig, "gdrive-sync", "config.conf"),
		LockFile:            filepath.Join(lockDir, "rclone-gdrive.lock"),
		TimerUnit:           "gdrive-sync.timer",
	}
}

func LoadDefault() (*Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	cfg := Default(home, os.Getenv("XDG_CONFIG_HOME"), os.Getenv("XDG_RUNTIME_DIR"))
	if err := Load(cfg.ConfigFile, cfg); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return cfg, nil
}

// Load parses a Bash-style KEY=VALUE config file safely without executing shell code.
func Load(path string, cfg *Config) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	xdgConfig := os.Getenv("XDG_CONFIG_HOME")
	if xdgConfig == "" {
		xdgConfig = filepath.Join(cfg.Home, ".config")
	}

	sc := bufio.NewScanner(f)
	lineNum := 0
	for sc.Scan() {
		lineNum++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		rawVal := strings.TrimSpace(line[idx+1:])
		val := parseValue(rawVal, cfg.Home, xdgConfig)

		if err := assignKey(cfg, key, val); err != nil {
			return fmt.Errorf("%s:%d: %w", path, lineNum, err)
		}
	}
	return sc.Err()
}

func parseValue(raw, home, xdgConfig string) string {
	quoted := false
	single := false
	if len(raw) >= 2 {
		if raw[0] == '"' && raw[len(raw)-1] == '"' {
			quoted = true
			raw = raw[1 : len(raw)-1]
		} else if raw[0] == '\'' && raw[len(raw)-1] == '\'' {
			single = true
			raw = raw[1 : len(raw)-1]
		}
	}
	if !quoted && !single {
		if i := strings.Index(raw, " #"); i >= 0 {
			raw = strings.TrimSpace(raw[:i])
		}
	}
	if single {
		return raw
	}
	raw = strings.ReplaceAll(raw, "${XDG_CONFIG_HOME:-$HOME/.config}", xdgConfig)
	raw = strings.ReplaceAll(raw, "${HOME}", home)
	raw = strings.ReplaceAll(raw, "$HOME", home)
	if raw == "~" {
		raw = home
	} else if strings.HasPrefix(raw, "~/") {
		raw = filepath.Join(home, raw[2:])
	}
	return raw
}

func assignKey(cfg *Config, key, val string) error {
	switch key {
	case "LOCAL_DIR":
		cfg.LocalDir = val
	case "REMOTE":
		cfg.Remote = val
	case "LOG_FILE":
		cfg.LogFile = val
	case "FILTER_FILE":
		cfg.FilterFile = val
	case "WORKDIR":
		cfg.WorkDir = val
	case "TRASH_BASE":
		cfg.TrashBase = val
	case "TRASH_RETENTION_DAYS":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("TRASH_RETENTION_DAYS: %w", err)
		}
		cfg.TrashRetentionDays = n
	case "LOG_MAX_BYTES":
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return fmt.Errorf("LOG_MAX_BYTES: %w", err)
		}
		cfg.LogMaxBytes = n
	case "TPSLIMIT":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("TPSLIMIT: %w", err)
		}
		cfg.TPSLimit = n
	case "TPSLIMIT_BURST":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("TPSLIMIT_BURST: %w", err)
		}
		cfg.TPSLimitBurst = n
	case "TRANSFERS":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("TRANSFERS: %w", err)
		}
		cfg.Transfers = n
	case "CHECKERS":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("CHECKERS: %w", err)
		}
		cfg.Checkers = n
	case "DRIVE_EXPORT_FORMATS":
		cfg.DriveExportFormats = val
	case "DRIVE_CHUNK_SIZE":
		cfg.DriveChunkSize = val
	case "ENABLE_NOTIFICATIONS":
		cfg.EnableNotifications = strings.EqualFold(val, "true")
	case "GDRIVE_SYNC_LANG":
		cfg.Lang = val
	}
	return nil
}

func (c *Config) Validate() error {
	if strings.TrimSpace(c.LocalDir) == "" {
		return errors.New("LOCAL_DIR is empty")
	}
	if !strings.Contains(c.Remote, ":") {
		return errors.New("REMOTE must contain ':' (e.g. gdrive:)")
	}
	if c.TrashRetentionDays < 0 {
		return errors.New("TRASH_RETENTION_DAYS must be >= 0")
	}
	checks := []struct {
		name string
		val  int64
	}{
		{"LOG_MAX_BYTES", c.LogMaxBytes},
		{"TPSLIMIT", int64(c.TPSLimit)},
		{"TPSLIMIT_BURST", int64(c.TPSLimitBurst)},
		{"TRANSFERS", int64(c.Transfers)},
		{"CHECKERS", int64(c.Checkers)},
	}
	for _, ch := range checks {
		if ch.val <= 0 {
			return fmt.Errorf("%s must be a positive integer", ch.name)
		}
	}
	trashNorm := strings.TrimRight(filepath.Clean(c.TrashBase), "/")
	homeNorm := strings.TrimRight(filepath.Clean(c.Home), "/")
	if trashNorm == "" || trashNorm == "/" || trashNorm == homeNorm {
		return errors.New("TRASH_BASE cannot be empty, /, or $HOME")
	}
	return nil
}

func (c *Config) RemoteJoinPath(file string) string {
	if strings.HasSuffix(c.Remote, ":") || strings.HasSuffix(c.Remote, "/") {
		return c.Remote + file
	}
	return c.Remote + "/" + file
}

// SetKey atomically updates or appends KEY="VALUE" in a config file.
func SetKey(path, key, value string) error {
	checkVal := strings.TrimPrefix(value, "$HOME/")
	if checkVal == "$HOME" {
		checkVal = ""
	}
	if strings.ContainsAny(checkVal, "\"`\\$\n\r") {
		return fmt.Errorf("%s contains disallowed characters", key)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	var lines []string
	if data, err := os.ReadFile(path); err == nil {
		lines = strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	}

	entry := fmt.Sprintf(`%s="%s"`, key, value)
	found := false
	for i, line := range lines {
		if strings.HasPrefix(line, key+"=") {
			lines[i] = entry
			found = true
		}
	}
	if !found {
		lines = append(lines, entry)
	}

	tmp := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	content := strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
