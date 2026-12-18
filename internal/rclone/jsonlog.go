package rclone

import (
	"encoding/json"
	"fmt"
	"strings"
)

type FailureKind int

const (
	FailNone FailureKind = iota
	FailTooManyDeletes
	FailQuota
	FailSentinel
	FailPriorLock
	FailOther
)

type LogEvent struct {
	Level   string `json:"level"`
	Msg     string `json:"msg"`
	Time    string `json:"time"`
	Object  string `json:"object"`
	RawLine string `json:"-"`
}

// ParseJSONLogLine parses one rclone --use-json-log line, falling back to plain text.
func ParseJSONLogLine(line string) LogEvent {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "{") {
		var ev LogEvent
		if err := json.Unmarshal([]byte(trimmed), &ev); err == nil && (ev.Msg != "" || ev.Level != "") {
			ev.RawLine = trimmed
			return ev
		}
	}
	return LogEvent{Level: "info", Msg: trimmed, RawLine: trimmed}
}

func (e LogEvent) FormatHuman() string {
	lvl := strings.ToUpper(e.Level)
	if lvl == "" {
		lvl = "INFO"
	}
	ts := e.Time
	if len(ts) >= 19 {
		ts = strings.ReplaceAll(ts[:10], "-", "/") + " " + ts[11:19]
	}
	if ts == "" {
		return fmt.Sprintf("%-5s : %s", lvl, e.Msg)
	}
	if e.Object != "" {
		return fmt.Sprintf("%s %-5s : %s: %s", ts, lvl, e.Object, e.Msg)
	}
	return fmt.Sprintf("%s %-5s : %s", ts, lvl, e.Msg)
}

// ClassifyFailure inspects rclone events in strict priority order:
// too many deletes > quota (403/429) > sentinel (RCLONE_TEST) > generic failure.
func ClassifyFailure(events []LogEvent) FailureKind {
	var hasQuota, hasSentinel, hasPriorLock bool
	for _, ev := range events {
		text := strings.ToLower(ev.Msg + " " + ev.RawLine)
		if strings.Contains(text, "too many deletes") {
			return FailTooManyDeletes
		}
		if strings.Contains(text, "ratelimitexceeded") ||
			strings.Contains(text, "rate_limit_exceeded") ||
			strings.Contains(text, "error 403") ||
			strings.Contains(text, "error 429") ||
			strings.Contains(text, "too many requests") {
			hasQuota = true
		}
		if strings.Contains(text, "access test failed") || strings.Contains(text, "rclone_test") {
			hasSentinel = true
		}
		if strings.Contains(text, "prior lock file found") {
			hasPriorLock = true
		}
	}
	if hasQuota {
		return FailQuota
	}
	if hasSentinel {
		return FailSentinel
	}
	if hasPriorLock {
		return FailPriorLock
	}
	return FailOther
}
