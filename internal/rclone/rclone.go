package rclone

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
)

type Runner interface {
	LookPath() (string, error)
	Run(ctx context.Context, args []string) (stdout, stderr string, err error)
	RunStream(ctx context.Context, args []string, onLine func(LogEvent)) error
	RunInteractive(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error
}

type ExecRunner struct{}

func (ExecRunner) LookPath() (string, error) {
	return exec.LookPath("rclone")
}

func (ExecRunner) Run(ctx context.Context, args []string) (string, string, error) {
	cmd := exec.CommandContext(ctx, "rclone", args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

func (ExecRunner) RunStream(ctx context.Context, args []string, onLine func(LogEvent)) error {
	cmd := exec.CommandContext(ctx, "rclone", args...)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return err
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		for sc.Scan() {
			if onLine != nil {
				onLine(ParseJSONLogLine(sc.Text()))
			}
		}
	}()

	waitErr := cmd.Wait()
	_ = pw.Close()
	<-done
	_ = pr.Close()
	return waitErr
}

func (ExecRunner) RunInteractive(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	cmd := exec.CommandContext(ctx, "rclone", args...)
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = errOut
	return cmd.Run()
}

func CommonBisyncArgs(cfg *config.Config, now time.Time) []string {
	trashDir := filepath.Join(cfg.TrashBase, now.Format("2006-01-02"))
	args := []string{
		"--workdir", cfg.WorkDir,
		"--create-empty-src-dirs",
		"--compare", "size,modtime",
		"--fast-list",
		"--conflict-resolve", "newer",
		"--conflict-loser", "num",
		"--filter-from", cfg.FilterFile,
		"--check-access",
		"--resilient",
		"--recover",
		"--max-lock", "2h",
		"--backup-dir1", trashDir,
		"--log-level", "INFO",
		"--use-json-log",
	}
	if cfg.DriveExportFormats != "" {
		args = append(args, "--drive-export-formats", cfg.DriveExportFormats)
	}
	if cfg.DriveChunkSize != "" {
		args = append(args, "--drive-chunk-size", cfg.DriveChunkSize)
	}
	return args
}

func BisyncArgs(cfg *config.Config, now time.Time, mode string) []string {
	args := []string{"bisync", cfg.LocalDir, cfg.Remote}
	args = append(args, CommonBisyncArgs(cfg, now)...)

	switch mode {
	case "normal":
		args = append(args,
			"--tpslimit", strconv.Itoa(cfg.TPSLimit),
			"--tpslimit-burst", strconv.Itoa(cfg.TPSLimitBurst),
			"--transfers", strconv.Itoa(cfg.Transfers),
			"--checkers", strconv.Itoa(cfg.Checkers),
		)
	case "dry-run":
		args = append(args,
			"--dry-run",
			"--tpslimit", strconv.Itoa(cfg.TPSLimit),
			"--tpslimit-burst", strconv.Itoa(cfg.TPSLimitBurst),
			"--transfers", strconv.Itoa(cfg.Transfers),
			"--checkers", strconv.Itoa(cfg.Checkers),
		)
	case "resync", "force":
		args = append(args,
			"--"+mode,
			"--tpslimit", "3",
			"--tpslimit-burst", "3",
			"--transfers", "2",
			"--checkers", "4",
		)
	}
	return args
}

func ParseVersion(out string) (major, minor int, raw string, ok bool) {
	first := strings.SplitN(strings.TrimSpace(out), "\n", 2)[0]
	ver := strings.TrimPrefix(first, "rclone ")
	ver = strings.TrimPrefix(ver, "v")
	parts := strings.Split(ver, ".")
	if len(parts) < 2 {
		return 0, 0, ver, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	minStr := strings.FieldsFunc(parts[1], func(r rune) bool { return r < '0' || r > '9' })
	if len(minStr) == 0 {
		// e.g. "68" with no suffix
		min, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil {
			return 0, 0, ver, false
		}
		return maj, min, ver, true
	}
	// Strip any non-digit suffix like "-beta"
	digits := parts[1]
	for i, r := range digits {
		if r < '0' || r > '9' {
			digits = digits[:i]
			break
		}
	}
	min, err2 := strconv.Atoi(digits)
	if err1 != nil || err2 != nil {
		return 0, 0, ver, false
	}
	return maj, min, ver, true
}

func MinVersionOK(major, minor int) bool {
	return major > 1 || (major == 1 && minor >= 68)
}

func HasPriorState(workDir string) bool {
	for _, pat := range []string{"*.path1.lst", "*.path1.lst-err"} {
		matches, _ := filepath.Glob(filepath.Join(workDir, pat))
		if len(matches) > 0 {
			return true
		}
	}
	return false
}

func FormatArgsError(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("rclone error: %v", err)
}
