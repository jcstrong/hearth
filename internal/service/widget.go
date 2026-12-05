package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/jcstrong/hearth/internal/builtin"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetproxy"
	"github.com/jcstrong/hearth/web"
)

// widgetFont is the font stack of the widget kit; it must stay character for
// character identical to --font in web/src/design/base.css.
const widgetFont = `"Inter", -apple-system, BlinkMacSystemFont, "SF Pro Text", "PingFang SC", "HarmonyOS Sans SC", "Noto Sans CJK SC", "Microsoft YaHei", system-ui, sans-serif`

// ResolveWidget resolves a declared page widget to where its file is: the
// Hearth-hosted entry file on disk, a page inside the Hearth binary, or its
// local app upstream base URL.
func (s *UIService) ResolveWidget(ctx context.Context, appID, name string) (widgetproxy.Target, error) {
	app, err := s.d.Store.GetApp(ctx, appID)
	if errors.Is(err, store.ErrNotFound) {
		return widgetproxy.Target{}, widgetNotFound(appID, name)
	}
	if err != nil {
		return widgetproxy.Target{}, storeErr(err, "failed to read app")
	}
	for _, w := range parseWidgets(app.Widgets) {
		if w.Name != name {
			continue
		}
		if w.EffectiveSource() != WidgetSourcePage {
			return widgetproxy.Target{}, widgetNotFound(appID, name)
		}
		isPreview := len(w.Sizes) == 0 || app.PreviewURL == "/w/"+appID+"/"+name
		if w.EffectiveHosting() == WidgetHostingHearth {
			if s.d.DataDir == "" || w.Page == nil || w.Page.Version <= 0 {
				return widgetproxy.Target{}, widgetNotFound(appID, name)
			}
			entry := w.Page.Entry
			if entry == "" {
				entry = "index.html"
			}
			verDir := filepath.Join(s.d.DataDir, "widgets", appID, name, strconv.Itoa(w.Page.Version))
			fp := filepath.Join(verDir, filepath.FromSlash(entry))
			return widgetproxy.Target{FilePath: fp, RootDir: verDir, Entry: entry, AllowPopups: isPreview}, nil
		}
		if w.EffectiveHosting() == WidgetHostingBuiltin {
			// A page that ships inside the binary; only an official app has
			// one, and it is where its declaration says.
			if appKind(app) != "builtin" {
				return widgetproxy.Target{}, widgetNotFound(appID, name)
			}
			f, page, ok := builtin.WidgetPage(appID, name)
			if !ok {
				return widgetproxy.Target{}, widgetNotFound(appID, name)
			}
			return widgetproxy.Target{FS: f, Name: page}, nil
		}
		if kind := appKind(app); (kind == "service" || kind == "static") && app.Port > 0 {
			return widgetproxy.Target{UpstreamURL: "http://127.0.0.1:" + strconv.Itoa(app.Port), AllowPopups: isPreview}, nil
		}
		return widgetproxy.Target{}, widgetNotFound(appID, name)
	}
	return widgetproxy.Target{}, widgetNotFound(appID, name)
}

// WidgetUpstream returns the local base URL that serves an app's self-hosted
// size page: "http://127.0.0.1:<port>".
func (s *UIService) WidgetUpstream(ctx context.Context, appID, name string) (string, error) {
	tgt, err := s.ResolveWidget(ctx, appID, name)
	if err != nil {
		return "", err
	}
	if tgt.UpstreamURL == "" {
		return "", widgetNotFound(appID, name)
	}
	return tgt.UpstreamURL, nil
}

func widgetNotFound(appID, name string) error {
	return herr.New("widget_not_found", fmt.Sprintf("app %q has no size page %q", appID, name), "")
}

// kitBaseLines are the fixed base rules of the widget kit.
var kitBaseLines = []string{
	"*{box-sizing:border-box}",
	"html,body{margin:0;padding:0;height:100%;background:transparent;color:var(--t1);font-family:var(--font);font-size:13px;line-height:1.4;font-variant-numeric:tabular-nums;-webkit-font-smoothing:antialiased;overflow:hidden}",
	".w{height:100%}",
}

var kitSizeDesktopLines = []string{
	":root[data-size=s]{--pad:14px;--hero:34px}",
	":root[data-size=m],:root[data-size=l]{--pad:16px;--hero:40px}",
	":root[data-size=xl]{--pad:20px;--hero:44px}",
}

var kitSizePhoneLines = []string{
	":root[data-size=s]{--pad:12px;--hero:28px}",
	":root[data-size=m]{--pad:12px;--hero:32px}",
	":root[data-size=l],:root[data-size=xl]{--pad:14px;--hero:34px}",
}

// KitCSS renders the widget kit stylesheet for one mode and device: the theme
// tokens of that mode (so color-scheme matches the iframe element and the
// browser keeps the frame transparent), the fixed base rules and the widget
// stylesheet with the device branch resolved. Night is drawn like dark.
func (s *UIService) KitCSS(ctx context.Context, mode uikit.Mode, phone bool) (string, error) {
	th, err := s.Theme(ctx)
	if err != nil {
		return "", err
	}
	tokens := th.Tokens.TokensFor(mode)
	names := make([]string, 0, len(tokens))
	for k := range tokens {
		names = append(names, k)
	}
	sort.Strings(names)

	scheme := "light"
	if mode.Dark() {
		scheme = "dark"
	}
	var root strings.Builder
	root.WriteString(":root{color-scheme:" + scheme + ";")
	for _, k := range names {
		root.WriteString("--" + k + ":" + tokens[k] + ";")
	}
	root.WriteString("--font:" + widgetFont + ";")
	if phone {
		root.WriteString("--pad:12px;--hero:32px}")
	} else {
		root.WriteString("--pad:16px;--hero:40px}")
	}

	lines := []string{"/* Hearth widget kit v1 */", root.String()}
	lines = append(lines, kitBaseLines...)
	if phone {
		lines = append(lines, kitSizePhoneLines...)
	} else {
		lines = append(lines, kitSizeDesktopLines...)
	}
	// web/src/styles/widget.css, line by line: desktop drops the phone-only
	// rules, phone inlines them.
	for _, line := range strings.Split(web.WidgetCSS, "\n") {
		switch {
		case phone:
			lines = append(lines, strings.ReplaceAll(line, ":root[data-device=phone] ", ""))
		case !strings.Contains(line, ":root[data-device=phone]"):
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n"), nil
}
