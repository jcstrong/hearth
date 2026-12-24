package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/service"
)

func TestSkillCmdEnglishFlag(t *testing.T) {
	var out, errOut bytes.Buffer
	cmd := NewRootCmd(&out, &errOut)
	cmd.SetArgs([]string{"skill", "--lang", "en", "--data-dir", t.TempDir()})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("hearth skill --lang en failed: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"Hearth Agent Skill Specification",
		"## Current Host Info",
		"- Local MCP command",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("hearth skill --lang en missing %q", want)
		}
	}
	if strings.Contains(got, "## 当前宿主机信息") {
		t.Errorf("hearth skill --lang en unexpectedly contains Chinese host section")
	}
}

func TestSkillCmdEnglishEnv(t *testing.T) {
	t.Setenv("HEARTH_LANG", "en")
	var out, errOut bytes.Buffer
	cmd := NewRootCmd(&out, &errOut)
	cmd.SetArgs([]string{"skill", "--data-dir", t.TempDir()})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("hearth skill with HEARTH_LANG=en failed: %v", err)
	}
	if !strings.Contains(out.String(), "## Current Host Info") {
		t.Fatalf("expected English host section with HEARTH_LANG=en, got:\n%s", out.String())
	}
}

func TestServicePrintersEnglish(t *testing.T) {
	if got := installTitle(service.InstallFirst, false, i18n.LocaleEN); !strings.Contains(got, "Installed:") {
		t.Fatalf("installTitle(en) = %q", got)
	}
	if got := healthWord("ok", i18n.LocaleEN); got != "ok" {
		t.Fatalf("healthWord(ok, en) = %q", got)
	}
	var out bytes.Buffer
	err := printServiceUninstallLoc(&out, service.UninstallReport{DataDir: "/tmp/hearth"}, i18n.LocaleEN)
	if err != nil || !strings.Contains(out.String(), "is not installed") {
		t.Fatalf("printServiceUninstallLoc(en) err=%v out=%q", err, out.String())
	}
}
