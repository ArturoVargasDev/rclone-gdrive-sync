package i18n

import "testing"

func TestDetectAndTranslate(t *testing.T) {
	t.Setenv("GDRIVE_SYNC_LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "es_MX.UTF-8")
	if got := Detect(""); got != ES {
		t.Fatalf("expected ES for es_MX.UTF-8, got %q", got)
	}

	t.Setenv("LANG", "C")
	if got := Detect(""); got != EN {
		t.Fatalf("expected EN for C, got %q", got)
	}

	t.Setenv("LANG", "es_ES.UTF-8")
	if got := Detect("en"); got != EN {
		t.Fatalf("expected override EN, got %q", got)
	}

	Set(ES)
	if got := T("hola", "hello"); got != "hola" {
		t.Fatalf("expected Spanish string, got %q", got)
	}
	Set(EN)
	if got := T("hola", "hello"); got != "hello" {
		t.Fatalf("expected English string, got %q", got)
	}
}
