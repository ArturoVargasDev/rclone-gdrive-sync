package rclone

import (
	"slices"
	"testing"
	"time"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/config"
)

func TestClassifyFailure(t *testing.T) {
	cases := []struct {
		name   string
		events []LogEvent
		want   FailureKind
	}{
		{
			name:   "too many deletes wins over quota",
			events: []LogEvent{{Msg: "Error 403"}, {Msg: "Bisync aborted: too many deletes"}},
			want:   FailTooManyDeletes,
		},
		{
			name:   "quota json",
			events: []LogEvent{{Level: "error", Msg: "googleapi: Error 403: Rate Limit Exceeded, rateLimitExceeded"}},
			want:   FailQuota,
		},
		{
			name:   "quota 429",
			events: []LogEvent{{Level: "error", Msg: "Error 429: Too Many Requests"}},
			want:   FailQuota,
		},
		{
			name:   "sentinel",
			events: []LogEvent{{Level: "error", Msg: "check-access: access test failed, RCLONE_TEST not found"}},
			want:   FailSentinel,
		},
		{
			name:   "generic",
			events: []LogEvent{{Level: "error", Msg: "network timeout"}},
			want:   FailOther,
		},
	}

	for _, tc := range cases {
		if got := ClassifyFailure(tc.events); got != tc.want {
			t.Fatalf("%s: expected %v, got %v", tc.name, tc.want, got)
		}
	}
}

func TestParseVersionAndDriveFlags(t *testing.T) {
	maj, min, raw, ok := ParseVersion("rclone v1.76.1\n- os/version: arch")
	if !ok || maj != 1 || min != 76 || raw != "1.76.1" || !MinVersionOK(maj, min) {
		t.Fatalf("unexpected version parse: %d.%d (%s) ok=%v", maj, min, raw, ok)
	}
	maj, min, _, ok = ParseVersion("rclone v1.60.1")
	if !ok || MinVersionOK(maj, min) {
		t.Fatalf("expected 1.60.1 to fail MinVersionOK")
	}

	cfg := config.Default("/home/user", "", "")
	cfg.DriveExportFormats = ""
	cfg.DriveChunkSize = ""
	args := BisyncArgs(cfg, time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC), "normal")
	if slices.Contains(args, "--drive-export-formats") || slices.Contains(args, "--drive-chunk-size") {
		t.Fatalf("expected empty drive flags to be omitted: %v", args)
	}
}
