package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
)

// previewServer is a server standing in for a page a preview leads to.
func previewServer(t *testing.T, headers map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		_, _ = io.WriteString(w, "<!doctype html><title>page</title>")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestCLIPreview: the preview is read from app context, set through app meta,
// and looked at with app preview-check.
func TestCLIPreview(t *testing.T) {
	dir := t.TempDir()
	open := previewServer(t, nil)
	deny := previewServer(t, map[string]string{"X-Frame-Options": "DENY"})
	if _, err := run(t, "app", "add", "--name", "Plex", "--url", open.URL+"/web/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}

	// Nothing set: the prompt says so, and the check looks at the app's own page.
	out, err := run(t, "app", "context", "plex", "--prompt", "--data-dir", dir)
	if err != nil || !strings.Contains(out, "- 预览: 未设置预览地址，空格预览显示应用卡片，不加载应用自己的页面；应用自己的页面能否被嵌入未检查；画幅 自动。") ||
		!strings.Contains(out, "hearth app preview-check plex") || !strings.Contains(out, "hearth app meta plex --preview-url") {
		t.Fatalf("prompt = %q, err = %v", out, err)
	}
	var c struct {
		Preview struct {
			Source      string   `json:"source"`
			Orientation string   `json:"orientation"`
			Shows       string   `json:"shows"`
			HostedPages []string `json:"hosted_pages"`
		} `json:"preview"`
	}
	if out, err = run(t, "app", "context", "plex", "--json", "--data-dir", dir); err != nil || json.Unmarshal([]byte(out), &c) != nil {
		t.Fatalf("context --json = %q, err = %v", out, err)
	}
	if c.Preview.Source != "default" || c.Preview.Orientation != "auto" || c.Preview.Shows != "card" || c.Preview.HostedPages == nil {
		t.Fatalf("preview = %+v", c.Preview)
	}
	if out, err = run(t, "app", "preview-check", "plex", "--data-dir", dir); err != nil || out != "plex: default "+open.URL+"/web/ — can be embedded\n" {
		t.Fatalf("preview-check = %q, err = %v", out, err)
	}

	// A page that refuses to be framed is not kept, and the check says so first.
	if out, err = run(t, "app", "preview-check", "plex", "--from", "http://192.168.1.20:7700", "--json", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	var chk struct {
		Source     string `json:"source"`
		URL        string `json:"url"`
		Embeddable bool   `json:"embeddable"`
		Reason     string `json:"reason"`
		FixHint    string `json:"fix_hint"`
	}
	if err := json.Unmarshal([]byte(out), &chk); err != nil || chk.Source != "default" || chk.URL != open.URL+"/web/" || !chk.Embeddable || chk.Reason != "ok" || chk.FixHint != "" {
		t.Fatalf("preview-check --json = %q (%+v)", out, chk)
	}
	if _, err = run(t, "app", "preview-check", "plex", "--from", "192.168.1.20", "--data-dir", dir); errCode(err) != "invalid_argument" {
		t.Fatalf("--from without a scheme: %v", err)
	}
	if _, err = run(t, "app", "preview-check", "no-such-app", "--data-dir", dir); errCode(err) != "app_not_found" {
		t.Fatalf("an unknown app: %v", err)
	}

	// Setting: a refusing page is refused with the check's code and hint.
	if _, err = run(t, "app", "meta", "plex", "--preview-url", deny.URL+"/", "--agent", "helper", "--data-dir", dir); errCode(err) != "preview_not_embeddable" {
		t.Fatalf("a refusing page: %v", err)
	}
	// The address and the orientation in one write.
	if out, err = run(t, "app", "meta", "plex", "--preview-url", deny.URL+"/", "--preview-orientation", "landscape", "--agent", "helper", "--data-dir", dir); errCode(err) != "preview_not_embeddable" {
		t.Fatalf("a refusing page with the orientation: %v", err)
	}
	if out, err = run(t, "app", "meta", "plex", "--preview-url", open.URL+"/tv/", "--preview-orientation", "landscape", "--agent", "helper", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "applied chg_") {
		t.Fatalf("set: %q, %v", out, err)
	}
	if out, err = run(t, "app", "context", "plex", "--prompt", "--data-dir", dir); err != nil ||
		!strings.Contains(out, "- 预览: 外部地址 "+open.URL+"/tv/，能否被嵌入未检查") || !strings.Contains(out, "画幅 横屏。") {
		t.Fatalf("prompt after the set = %q, err = %v", out, err)
	}
	if out, err = run(t, "app", "preview-check", "plex", "--data-dir", dir); err != nil || out != "plex: external "+open.URL+"/tv/ — can be embedded\n" {
		t.Fatalf("preview-check of the set page = %q, err = %v", out, err)
	}
	if _, err = run(t, "app", "meta", "plex", "--preview-orientation", "square", "--data-dir", dir); errCode(err) != "invalid_orientation" {
		t.Fatalf("a bad orientation: %v", err)
	}

	// A dry run with the address and a name is not a rename alone, and its
	// --json carries the address in the plan.
	if out, err = run(t, "app", "meta", "plex", "--name", "Plex 2", "--preview-url", open.URL+"/", "--dry-run", "--data-dir", dir); err != nil || out != "dry run: 修改 Plex 的信息\n" {
		t.Fatalf("dry run = %q, err = %v", out, err)
	}
	if out, err = run(t, "app", "meta", "plex", "--preview-url", open.URL+"/", "--dry-run", "--json", "--data-dir", dir); err != nil || !strings.Contains(out, `"preview_url": "`+open.URL+`/"`) {
		t.Fatalf("dry run --json = %q, err = %v", out, err)
	}

	// A hosted page: set by its path, needing no request, and one that is
	// gone is said to be gone.
	if out, err = run(t, "app", "meta", "plex", "--preview-url", "/w/other/preview", "--data-dir", dir); errCode(err) != "invalid_url" {
		t.Fatalf("another app's hosted page: %v", err)
	}
	if out, err = run(t, "app", "meta", "plex", "--preview-url", "/w/plex/preview", "--agent", "helper", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "applied chg_") {
		t.Fatalf("a hosted path: %q, %v", out, err)
	}
	if out, err = run(t, "app", "preview-check", "plex", "--data-dir", dir); err != nil ||
		out != "plex: hosted /w/plex/preview — the page is no longer registered\nfix: register the page again with widget_set as_preview, or clear the preview address with app_set_meta preview_url \"\"\n" {
		t.Fatalf("preview-check of a hosted page that is gone = %q, err = %v", out, err)
	}

	// A page that names hosts in frame-ancestors is kept only when asked from
	// one of them; the refusal says so.
	listed := previewServer(t, map[string]string{"Content-Security-Policy": "frame-ancestors http://192.168.1.20:7700"})
	_, err = run(t, "app", "meta", "plex", "--preview-url", listed.URL+"/", "--agent", "helper", "--data-dir", dir)
	if errCode(err) != "preview_not_embeddable" || !strings.Contains(herr.From(err).FixHint, "--preview-from") {
		t.Fatalf("asked from nowhere: %v", err)
	}
	if _, err = run(t, "app", "meta", "plex", "--preview-url", listed.URL+"/", "--preview-from", "192.168.1.20:7700", "--agent", "helper", "--data-dir", dir); errCode(err) != "invalid_argument" {
		t.Fatalf("--preview-from without a scheme: %v", err)
	}
	if out, err = run(t, "app", "meta", "plex", "--preview-url", listed.URL+"/", "--preview-from", "http://192.168.1.20:7700", "--agent", "helper", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "applied chg_") {
		t.Fatalf("asked from the listed origin: %q, %v", out, err)
	}
	if out, err = run(t, "app", "preview-check", "plex", "--from", "http://192.168.1.20:7700", "--data-dir", dir); err != nil || out != "plex: external "+listed.URL+"/ — can be embedded\n" {
		t.Fatalf("preview-check from the listed origin = %q, err = %v", out, err)
	}

	// Empty puts the default preview back.
	if out, err = run(t, "app", "meta", "plex", "--preview-url", "", "--agent", "helper", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "applied chg_") {
		t.Fatalf("clear: %q, %v", out, err)
	}
	if out, err = run(t, "app", "context", "plex", "--prompt", "--data-dir", dir); err != nil || !strings.Contains(out, "- 预览: 未设置预览地址，") {
		t.Fatalf("prompt after the clear = %q, err = %v", out, err)
	}
}

// TestCLIPreviewCheckText: what the text says of each outcome.
func TestCLIPreviewCheckText(t *testing.T) {
	xfo, fa := "DENY", "'self'"
	for _, tc := range []struct {
		name string
		in   previewCheckTextIn
		want string
	}{
		{"ok", previewCheckTextIn{source: "external", url: "http://192.168.1.10:32400/", reason: "ok"}, "plex: external http://192.168.1.10:32400/ — can be embedded\n"},
		{"xfo", previewCheckTextIn{source: "external", url: "u", reason: "x_frame_options", xfo: &xfo, hint: "h"}, "plex: external u — cannot be embedded (X-Frame-Options: DENY)\nfix: h\n"},
		{"frame ancestors", previewCheckTextIn{source: "default", url: "u", reason: "frame_ancestors", fa: &fa}, "plex: default u — cannot be embedded (Content-Security-Policy: frame-ancestors 'self')\n"},
		{"unreachable", previewCheckTextIn{source: "external", url: "u", reason: "unreachable"}, "plex: external u — not reached from this machine, or it went on to another address; not a verdict\n"},
		{"invalid", previewCheckTextIn{source: "external", url: "ftp://x/", reason: "invalid_url"}, "plex: external ftp://x/ — not an http(s) address\n"},
		{"no address", previewCheckTextIn{source: "default", reason: "no_address"}, "plex: default — the app has no page to look at\n"},
		{"unknown", previewCheckTextIn{source: "hosted", url: "/w/plex/preview", reason: "later"}, "plex: hosted /w/plex/preview — later\n"},
	} {
		var out service.PreviewCheck
		out.Source, out.FixHint, out.URL = tc.in.source, tc.in.hint, tc.in.url
		out.Reason, out.XFrameOptions, out.FrameAncestors = tc.in.reason, tc.in.xfo, tc.in.fa
		var b strings.Builder
		if err := printPreviewCheck(&b, "plex", out); err != nil {
			t.Fatal(err)
		}
		if b.String() != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, b.String(), tc.want)
		}
	}
}

// previewCheckTextIn is a PreviewCheck to print.
type previewCheckTextIn struct {
	source, url, reason, hint string
	xfo, fa                   *string
}
