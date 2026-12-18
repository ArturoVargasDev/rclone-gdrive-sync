package i18n

import (
	"os"
	"strings"
	"sync/atomic"
)

type Lang string

const (
	EN Lang = "en"
	ES Lang = "es"
)

var current atomic.Value

func init() {
	current.Store(EN)
}

// Detect resolves the active language from override, environment variables
// (GDRIVE_SYNC_LANG, LC_ALL, LC_MESSAGES, LANG), falling back to EN.
func Detect(override string) Lang {
	raw := strings.TrimSpace(override)
	if raw == "" {
		for _, env := range []string{"GDRIVE_SYNC_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
			if v := strings.TrimSpace(os.Getenv(env)); v != "" {
				raw = v
				break
			}
		}
	}
	lower := strings.ToLower(raw)
	if lower == "es" || strings.HasPrefix(lower, "es_") || strings.HasPrefix(lower, "es-") {
		return ES
	}
	return EN
}

func Set(l Lang) {
	if l != ES {
		l = EN
	}
	current.Store(l)
}

func Current() Lang {
	if v, ok := current.Load().(Lang); ok {
		return v
	}
	return EN
}

func T(es, en string) string {
	if Current() == ES {
		return es
	}
	return en
}
