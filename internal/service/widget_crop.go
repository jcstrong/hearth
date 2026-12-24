package service

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// embedURLChangedWarning comes back when a declaration's embed url changed
// while it had crops: they were framed on the old page and are not kept.
const embedURLChangedWarning = "嵌入地址变了，已有的框选不再保留"

// carryCrops gives a declaration the crops of the one it replaces when it
// arrives without them: an omitted default crop and an omitted crops map are
// filled in from prev. A crops map that is present, an empty one included, is
// what the caller wants and replaces the old one. Nothing is carried over once
// the embed url differs; dropped then says that prev had crops.
func carryCrops(next WidgetEmbed, prev *WidgetEmbed) (kept WidgetEmbed, dropped bool) {
	if prev == nil {
		return next, false
	}
	if next.URL != prev.URL {
		return next, prev.hasCrops()
	}
	if next.Crop == nil {
		next.Crop = prev.Crop
	}
	if next.Crops == nil {
		next.Crops = prev.Crops
	}
	return next, false
}

// keepWidgetsCrops is carryCrops for a whole widget list that replaces the
// stored one, matched by name. The result is a copy; dropped says that some
// embed url changed under a declaration that had crops.
func keepWidgetsCrops(prev, next []WidgetDecl) (kept []WidgetDecl, dropped bool) {
	old := make(map[string]*WidgetEmbed, len(prev))
	for i := range prev {
		if prev[i].Embed != nil {
			old[prev[i].Name] = prev[i].Embed
		}
	}
	kept = slices.Clone(next)
	for i := range kept {
		if kept[i].Embed == nil || kept[i].EffectiveSource() != WidgetSourceEmbed {
			continue
		}
		emb, d := carryCrops(*kept[i].Embed, old[kept[i].Name])
		kept[i].Embed, dropped = &emb, dropped || d
	}
	return kept, dropped
}

// withCrop returns the declaration with the crop of size set to c, or without
// one when c is nil. Taking the crop away also takes the default out of its
// way, so the size really ends up uncropped: the default is first written into
// every other declared size that still relied on it.
func (e *WidgetEmbed) withCrop(size uikit.Size, c *WidgetCrop, sizes []uikit.Size) *WidgetEmbed {
	next := *e
	next.Crops = maps.Clone(e.Crops)
	if c != nil {
		if next.Crops == nil {
			next.Crops = map[uikit.Size]WidgetCrop{}
		}
		next.Crops[size] = *c
		return &next
	}
	delete(next.Crops, size)
	if next.Crop == nil {
		return &next
	}
	for _, sz := range sizes {
		if sz == size {
			continue
		}
		if _, ok := next.Crops[sz]; ok {
			continue
		}
		if next.Crops == nil {
			next.Crops = map[uikit.Size]WidgetCrop{}
		}
		next.Crops[sz] = *next.Crop
	}
	next.Crop = nil
	return &next
}

func joinSizes(sizes []uikit.Size) string {
	out := make([]string, 0, len(sizes))
	for _, sz := range sizes {
		out = append(out, string(sz))
	}
	return strings.Join(out, ", ")
}

// WidgetCropRequest sets or clears the crop of one size of an embed widget.
type WidgetCropRequest struct {
	Size uikit.Size  `json:"size"` // s | m | l | xl, one the widget covers
	Crop *WidgetCrop `json:"crop"` // omitted or null clears the size's crop
}

// SetWidgetCrop stores the region the user framed for one size of an embed
// widget, or clears it when req.Crop is nil. It is recorded the way UpsertWidget
// records a declaration, as change kind "app" with the whole widget list
// before and after, so the change log undoes a crop like any other write.
func (s *UIService) SetWidgetCrop(ctx context.Context, a Actor, appID, name string, req WidgetCropRequest, dryRun bool) (WriteResult[HomeApp], error) {
	var zero WriteResult[HomeApp]
	if err := a.validate(); err != nil {
		return zero, err
	}
	size := uikit.Size(strings.TrimSpace(string(req.Size)))
	if !slices.Contains(cropSizes, size) {
		return zero, herr.New("invalid_size", fmt.Sprintf("size %q is invalid", req.Size), "use one of s, m, l, xl")
	}
	if req.Crop != nil {
		if err := validateCrop(req.Crop); err != nil {
			return zero, err
		}
	}
	var (
		app      App
		nextDef  IconDef
		nextMeta store.AppMeta
		changeID string
		noChange bool
		plan     *WritePlan
	)
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		if app, err = getApp(ctx, tx.Reads, appID); err != nil {
			return err
		}
		rawDef, err := tx.AppIconDef(ctx, appID)
		if err != nil {
			return storeErr(err, "failed to read icon definition")
		}
		if nextDef, err = parseIconDef(rawDef); err != nil {
			return err
		}
		cur, err := tx.AppMeta(ctx, appID)
		if err != nil {
			if err == store.ErrNotFound {
				return appNotFound(appID)
			}
			return storeErr(err, "failed to read app meta")
		}
		ws := parseWidgets(cur.Widgets)
		i := slices.IndexFunc(ws, func(w WidgetDecl) bool { return w.Name == name })
		if i < 0 {
			return widgetNotFound(appID, name)
		}
		w := ws[i]
		if w.EffectiveSource() != WidgetSourceEmbed || w.Embed == nil {
			return notAnEmbed(name, w)
		}
		if !slices.Contains(w.Sizes, size) {
			return herr.New("invalid_size",
				fmt.Sprintf("widget %q does not cover size %s (it covers %s)", name, size, joinSizes(w.Sizes)),
				fmt.Sprintf("add size %s to the widget first, or frame one of: %s", size, joinSizes(w.Sizes)))
		}
		w.Embed = w.Embed.withCrop(size, req.Crop, w.Sizes)
		ws[i] = w
		nextMeta = cur
		b, _ := json.Marshal(ws)
		nextMeta.Widgets = string(b)

		before, after := appSnapOf(cur), appSnapOf(nextMeta)
		before.Icon, after.Icon = nextDef, nextDef
		loc := resolveLocale(ctx, tx.Reads)
		// The summary says a user framed the region, which "配置 … 的组件" does not.
		summary := i18n.T(loc, "widget.summary.crop", cur.Name, name, strings.ToUpper(string(size)))
		if req.Crop == nil {
			summary = i18n.T(loc, "widget.summary.clearCrop", cur.Name, name, strings.ToUpper(string(size)))
		}
		changeID, noChange, plan, err = s.commit(ctx, tx, a, dryRun, change{
			kind: "app", target: "app:" + appID, summary: summary,
			before: snap(before), after: snap(after),
		}, func() error {
			if err := tx.PutAppMeta(ctx, appID, nextMeta, s.d.Now().Unix()); err != nil {
				if err == store.ErrNotFound {
					return appNotFound(appID)
				}
				return storeErr(err, "failed to save the crop")
			}
			return nil
		})
		return err
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	h, err := s.HomeApp(ctx, appID)
	if err != nil {
		return zero, err
	}
	if dryRun {
		app.Widgets = nextMeta.Widgets
		if h, err = s.homeApp(ctx, app, nextDef); err != nil {
			return zero, err
		}
	}
	var warns []string
	if noChange {
		warns = append(warns, i18n.T(s.locale(ctx), "ui.noChange"))
	}
	return withPlan(newResult(dryRun, changeID, warns, h), plan), nil
}

func parseHTTPURL(raw string) (*url.URL, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || validateLinkURL(s) != nil {
		return nil, false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	return u, true
}

func normalizedHTTPPath(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func sameHTTPURL(a, b string) bool {
	ua, okA := parseHTTPURL(a)
	ub, okB := parseHTTPURL(b)
	if !okA || !okB {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) &&
		strings.EqualFold(ua.Host, ub.Host) &&
		normalizedHTTPPath(ua.Path) == normalizedHTTPPath(ub.Path) &&
		ua.RawQuery == ub.RawQuery &&
		ua.ForceQuery == ub.ForceQuery &&
		ua.Fragment == ub.Fragment
}

func sameHTTPOrigin(a, b string) bool {
	ua, okA := parseHTTPURL(a)
	ub, okB := parseHTTPURL(b)
	if !okA || !okB {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

func rewriteURLOrigin(raw, targetOriginURL string) (string, bool) {
	u, okU := parseHTTPURL(raw)
	target, okT := parseHTTPURL(targetOriginURL)
	if !okU || !okT {
		return "", false
	}
	out := *u
	out.Scheme = target.Scheme
	out.Host = target.Host
	return out.String(), true
}

func firstNonEmptyHTTP(candidates ...string) string {
	for _, c := range candidates {
		if _, ok := parseHTTPURL(c); ok {
			return strings.TrimSpace(c)
		}
	}
	return ""
}

func appDefaultEmbedURL(m store.AppMeta) string {
	if u, ok := parseHTTPURL(m.PreviewURL); ok {
		return u.String()
	}
	if localU, ok := parseHTTPURL(m.LocalURL); ok {
		if (localU.Path == "" || localU.Path == "/") && localU.RawQuery == "" && !localU.ForceQuery && localU.Fragment == "" {
			if mainU, okM := parseHTTPURL(m.URL); okM &&
				((mainU.Path != "" && mainU.Path != "/") || mainU.RawQuery != "" || mainU.ForceQuery || mainU.Fragment != "") {
				out := *mainU
				out.Scheme = localU.Scheme
				out.Host = localU.Host
				return out.String()
			}
		}
		return localU.String()
	}
	if u, ok := parseHTTPURL(m.URL); ok {
		return u.String()
	}
	if u, ok := parseHTTPURL(m.RemoteURL); ok {
		return u.String()
	}
	return ""
}

// syncEmbedWidgetsOnAddressChange updates existing embed widgets whose URL or
// remote_url tracks an app address that changed in SetMeta, keeping their crops.
func syncEmbedWidgetsOnAddressChange(cur, next store.AppMeta, ws []WidgetDecl) ([]WidgetDecl, bool) {
	urlChanged := cur.URL != next.URL
	localChanged := cur.LocalURL != next.LocalURL
	remoteChanged := cur.RemoteURL != next.RemoteURL
	previewChanged := cur.PreviewURL != next.PreviewURL
	if !urlChanged && !localChanged && !remoteChanged && !previewChanged {
		return ws, false
	}
	if len(ws) == 0 {
		return ws, false
	}

	oldDefault := appDefaultEmbedURL(cur)
	newDefault := appDefaultEmbedURL(next)

	type addrPair struct {
		oldAddr string
		target  string
	}
	var pairs []addrPair
	if previewChanged {
		if _, ok := parseHTTPURL(cur.PreviewURL); ok {
			trimmedNextPreview := strings.TrimSpace(next.PreviewURL)
			if !strings.HasPrefix(trimmedNextPreview, "/w/") {
				target := trimmedNextPreview
				if target == "" {
					target = newDefault
				}
				if _, okT := parseHTTPURL(target); okT {
					pairs = append(pairs, addrPair{oldAddr: cur.PreviewURL, target: target})
				}
			}
		}
	}
	if localChanged {
		if _, ok := parseHTTPURL(cur.LocalURL); ok {
			if target := firstNonEmptyHTTP(next.LocalURL, newDefault); target != "" {
				pairs = append(pairs, addrPair{oldAddr: cur.LocalURL, target: target})
			}
		}
	}
	if urlChanged {
		if _, ok := parseHTTPURL(cur.URL); ok {
			if target := firstNonEmptyHTTP(next.URL, newDefault); target != "" {
				pairs = append(pairs, addrPair{oldAddr: cur.URL, target: target})
			}
		}
	}
	if remoteChanged {
		if _, ok := parseHTTPURL(cur.RemoteURL); ok {
			if target := firstNonEmptyHTTP(next.RemoteURL, newDefault); target != "" {
				pairs = append(pairs, addrPair{oldAddr: cur.RemoteURL, target: target})
			}
		}
	}

	out := slices.Clone(ws)
	changed := false
	appAddrChanged := urlChanged || localChanged || remoteChanged

	for i := range out {
		w := out[i]
		if w.EffectiveSource() != WidgetSourceEmbed || w.Embed == nil {
			continue
		}
		emb := *w.Embed
		emb.Crops = maps.Clone(w.Embed.Crops)
		nextURL := emb.URL
		nextRemote := emb.RemoteURL

		if appAddrChanged && oldDefault != "" && newDefault != "" && !sameHTTPURL(oldDefault, newDefault) && sameHTTPURL(emb.URL, oldDefault) {
			nextURL = newDefault
		} else {
			for _, p := range pairs {
				if sameHTTPURL(emb.URL, p.oldAddr) {
					nextURL = p.target
					break
				}
				if sameHTTPOrigin(emb.URL, p.oldAddr) {
					if rewritten, ok := rewriteURLOrigin(emb.URL, p.target); ok {
						nextURL = rewritten
						break
					}
				}
			}
		}

		if nextRemote != "" && remoteChanged {
			if _, ok := parseHTTPURL(cur.RemoteURL); ok {
				if sameHTTPURL(nextRemote, cur.RemoteURL) {
					nextRemote = strings.TrimSpace(next.RemoteURL)
				} else if sameHTTPOrigin(nextRemote, cur.RemoteURL) {
					if rewritten, ok := rewriteURLOrigin(nextRemote, next.RemoteURL); ok {
						nextRemote = rewritten
					} else {
						nextRemote = ""
					}
				}
			}
		}

		if nextURL == emb.URL && nextRemote == emb.RemoteURL {
			continue
		}
		if validateLinkURL(nextURL) != nil {
			continue
		}
		if nextRemote != "" && validateLinkURL(nextRemote) != nil {
			continue
		}
		emb.URL = nextURL
		emb.RemoteURL = nextRemote
		w.Embed = &emb
		out[i] = w
		changed = true
	}

	return out, changed
}
