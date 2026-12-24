package mcpserver

import (
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/i18n"
)

func TestMCPInstructionsLocale(t *testing.T) {
	if got := serverInstructionsFor(i18n.LocaleZH); !strings.Contains(got, "收到任务票据") {
		t.Fatalf("expected Chinese instructions for zh-CN")
	}
	if got := serverInstructionsFor(i18n.LocaleEN); !strings.Contains(got, "Open task tickets first") {
		t.Fatalf("expected English instructions for en")
	}
	t.Setenv("HEARTH_LANG", "en")
	if got := mcpLocale(); got != i18n.LocaleEN {
		t.Fatalf("mcpLocale() with HEARTH_LANG=en = %q, want en", got)
	}
}
