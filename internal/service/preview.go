package service

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Where the interactive preview loads its page from: nothing it frames
// (default), an address outside Hearth, or a page Hearth hosts for the app.
const (
	PreviewDefault  = "default"
	PreviewExternal = "external"
	PreviewHosted   = "hosted"
)

// What the space bar shows of an app: its card, the page of one of its
// widgets magnified, or the page of the preview.
const (
	PreviewShowsCard   = "card"
	PreviewShowsWidget = "widget"
	PreviewShowsPage   = "page"
)

// PreviewState is what an agent needs to know about an app's interactive
// preview, read off what is stored: where its page is loaded from, how it is
// framed, what the space bar shows, and the pages Hearth hosts for the
// preview alone. It is the home screen's rule (web/src/lib/widget.ts
// previewOf) in words, by the desktop's sizes, and no look at any page:
// whether a page can be embedded is PreviewCheck's to say.
type PreviewState struct {
	Source      string   `json:"source"`                 // default | external | hosted
	URL         string   `json:"url,omitempty"`          // the stored address; absent on default
	Orientation string   `json:"orientation"`            // auto | portrait | landscape
	Widget      string   `json:"widget,omitempty"`       // hosted: the page widget the address names
	Missing     bool     `json:"missing,omitempty"`      // hosted: that page is no longer declared
	Shows       string   `json:"shows"`                  // card | widget | page: what the space bar shows
	ShownWidget string   `json:"shown_widget,omitempty"` // shows=widget: the widget whose page it magnifies
	HostedPages []string `json:"hosted_pages"`           // pages hosted for the preview alone, by name; never null
}

// previewStateOf is the preview state of an app.
func previewStateOf(app store.App) PreviewState {
	s := PreviewState{Source: PreviewDefault, Orientation: app.PreviewOrientation, Shows: PreviewShowsCard, HostedPages: []string{}}
	if s.Orientation == "" {
		s.Orientation = previewAuto
	}
	widgets := parseWidgets(app.Widgets)
	declared := map[string]bool{}
	for _, w := range widgets {
		declared[w.Name] = true
		if isPreviewPage(w) {
			s.HostedPages = append(s.HostedPages, w.Name)
		}
	}
	if v := app.PreviewURL; v != "" {
		s.URL, s.Shows = v, PreviewShowsPage
		s.Source = PreviewExternal
		if strings.HasPrefix(v, "/w/") {
			// A write only stores /w/<app id>/<name>; a row that holds
			// another shape is read as a hosted page that is gone.
			s.Source, s.Widget = PreviewHosted, ""
			rest := strings.TrimPrefix(v, "/w/")
			if id, name, ok := strings.Cut(rest, "/"); ok && id == app.ID && !strings.Contains(name, "/") && widgetNameRe.MatchString(name) {
				s.Widget = name
			}
			s.Missing = s.Widget == "" || !declared[s.Widget]
		}
		return s
	}
	// The largest page a size shows, embed regions left out: they are the
	// app's own page in a frame, which the preview does not magnify.
	for _, sz := range []uikit.Size{uikit.SizeXL, uikit.SizeL, uikit.SizeM, uikit.SizeS} {
		for _, w := range widgets {
			if w.EffectiveSource() == WidgetSourceEmbed || !slices.Contains(w.Sizes, sz) {
				continue
			}
			s.Shows, s.ShownWidget = PreviewShowsWidget, w.Name
			return s
		}
	}
	return s
}

// isPreviewPage says whether a declaration is a page hosted for the preview
// alone: a page Hearth hosts that declares no size (widget_set with
// as_preview and no sizes), so no card shows it.
func isPreviewPage(w WidgetDecl) bool {
	return w.EffectiveSource() == WidgetSourcePage && w.EffectiveHosting() == WidgetHostingHearth && len(w.Sizes) == 0
}

// appPageAddress is the app's own page as this machine reaches it: where a
// region of it is declared from (web/src/settings/preview.ts regionAddress),
// and the page a preview address of its own would lead to. A link recognised
// as this machine's address is reached through local_url, keeping the link's
// own path; any other link by its own address; anything else by its local
// address. "" when there is none. The browser takes an address of the app's
// own machine to the one it reaches it by; the page and its headers are the
// same there.
func appPageAddress(a store.App) string {
	local := strings.TrimSpace(a.LocalURL)
	if _, ok := httpURL(local); !ok {
		return strings.TrimSpace(a.URL)
	}
	base, _ := httpURL(local)
	if base.Path != "/" || base.RawQuery != "" || base.Fragment != "" {
		return local
	}
	link := strings.TrimSpace(a.URL)
	u, ok := httpURL(link)
	if !ok {
		return local
	}
	tail := u.EscapedPath()
	if tail == "" {
		tail = "/"
	}
	if tail == "/" && u.RawQuery == "" && u.Fragment == "" {
		return local
	}
	if q := u.RawQuery; q != "" {
		tail += "?" + q
	}
	if f := u.Fragment; f != "" {
		tail += "#" + f
	}
	return base.Scheme + "://" + base.Host + tail
}

// httpURL parses an http(s) address with a host.
func httpURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	return u, true
}

// Reasons a preview check gives beyond those of an embed check.
const (
	// EmbedCheckMissing: the hosted page the preview address names is no
	// longer declared.
	EmbedCheckMissing = "missing"
	// EmbedCheckNoAddress: with no preview address, the app has no address a
	// page could be looked at.
	EmbedCheckNoAddress = "no_address"
)

// PreviewCheck is what app_preview_check answers: the source of the preview
// and what the server saw when it asked the page it loads for its response
// headers (url is the page looked at). fix_hint says what to do about a page
// that cannot be shown, and is absent when nothing is wrong.
type PreviewCheck struct {
	Source string `json:"source"` // default | external | hosted
	EmbedCheckResult
	FixHint string `json:"fix_hint,omitempty"`
}

// PreviewCheck asks the page the preview loads whether a page may frame it,
// the way the embed check of a widget does. With no preview address the page
// looked at is the app's own — nothing is framed then, but whether it could
// be is what decides between pointing the preview at it and hosting a page. A
// page Hearth hosts and the page of an official app need no request. The
// answer is a look from the machine Hearth runs on, not a verdict for the
// browser: framers are the origins Hearth is opened at, and without them
// only a page that admits every host is known to admit one; a page that
// could not be reached says nothing.
func (s *UIService) PreviewCheck(ctx context.Context, appID string, framers []string) (PreviewCheck, error) {
	app, err := getApp(ctx, s.d.Store.Reads(), appID)
	if err != nil {
		return PreviewCheck{}, err
	}
	st := previewStateOf(app)
	res := EmbedCheckResult{Reason: EmbedCheckInvalidURL, CheckedAt: s.d.Now().UnixMilli()}
	out := PreviewCheck{Source: st.Source}
	switch {
	case st.Source == PreviewHosted:
		res.URL = st.URL
		if st.Missing {
			res.Reason = EmbedCheckMissing
			out.FixHint = "register the page again with widget_set as_preview, or clear the preview address with app_set_meta preview_url \"\""
		} else {
			status := http.StatusOK
			res.Reachable, res.Status, res.Embeddable, res.Reason = true, &status, true, EmbedCheckOK
		}
	case st.Source == PreviewExternal:
		res = s.probeEmbed(ctx, EmbedCheckResult{URL: st.URL, Reason: EmbedCheckInvalidURL, CheckedAt: res.CheckedAt}, framers)
	case appKind(app) == "builtin":
		res.URL = "/apps/" + appID + "/"
		status := http.StatusOK
		res.Reachable, res.Status, res.Embeddable, res.Reason = true, &status, true, EmbedCheckOK
	default:
		page := appPageAddress(app)
		if page == "" {
			res.Reason = EmbedCheckNoAddress
			out.FixHint = "the app has no page to preview; host one with widget_set as_preview"
			break
		}
		res = s.probeEmbed(ctx, EmbedCheckResult{URL: page, Reason: EmbedCheckInvalidURL, CheckedAt: res.CheckedAt}, framers)
	}
	out.EmbedCheckResult = res
	switch res.Reason {
	case EmbedCheckXFrameOptions, EmbedCheckFrameAncestors:
		out.FixHint = refusedHint(framers)
	case EmbedCheckInvalidURL:
		out.FixHint = "use a full http(s) address"
	}
	return out, nil
}

// previewHowTo is how an agent looks at a page or changes the preview, said
// once on the prompt's preview line.
func previewHowTo(appID string) string {
	return "查看能否嵌入：hearth app preview-check " + appID + "（MCP app_preview_check）；" +
		"改地址或画幅：hearth app meta " + appID + " --preview-url <地址|/w/<app_id>/<name>，留空恢复默认> [--preview-orientation auto|portrait|landscape]（MCP app_set_meta 的 preview_url / preview_orientation）。"
}

// previewLine is what the prompt says about the interactive preview: where
// its page is loaded from, what the space bar shows, how it is framed, and
// how to look at the page and change it. What is stored only: whether a page
// can be embedded is a look at the page, which the prompt does not make.
func previewLine(st PreviewState, appID string) string {
	var text string
	switch st.Source {
	case PreviewHosted:
		text = "Hearth 托管的预览页 " + st.URL
		switch {
		case !st.Missing:
			text += "（widget_set as_preview 登记的 " + st.Widget + "），可以嵌入"
		case st.Widget != "":
			text += " 已被移除，预览会打不开"
		default:
			text += " 指向的托管页不存在，预览会打不开"
		}
	case PreviewExternal:
		text = "外部地址 " + st.URL + "，能否被嵌入未检查（主屏经 HTTPS 打开时只有 HTTPS 地址能显示）"
	default:
		text = "未设置预览地址，空格预览显示"
		if st.Shows == PreviewShowsWidget {
			text += "组件 " + st.ShownWidget + " 的页面"
		} else {
			text += "应用卡片"
		}
		text += "，不加载应用自己的页面；应用自己的页面能否被嵌入未检查"
		if len(st.HostedPages) > 0 {
			text += "；已有托管预览页 " + strings.Join(st.HostedPages, "、") + "，未设为预览地址"
		}
	}
	return "- 预览: " + text + "；画幅 " + previewAspectName(st.Orientation) + "。" + previewHowTo(appID)
}

// previewAspectName is an orientation as the prompt writes it.
func previewAspectName(v string) string {
	switch v {
	case "portrait":
		return "竖屏"
	case "landscape":
		return "横屏"
	}
	return "自动"
}
