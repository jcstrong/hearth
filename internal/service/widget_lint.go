package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
)

// The lint of one hosted page is kept for the settings page under a key of
// its own in the settings table: widget.lint.<app id>.<widget name>. It is
// written when the page is installed and read by the widget's check.
const widgetLintSetting = "widget.lint."

// lintWarningMax is how many lint findings the warnings of one write spell
// out. The rest is where the findings always are, in the widget's check.
const lintWarningMax = 50

// WidgetLintRecord is the lint of one version of a page Hearth hosts, as it
// is kept for the settings page.
type WidgetLintRecord struct {
	App       string               `json:"app"`
	Widget    string               `json:"widget"`
	Version   int                  `json:"version"`
	Sizes     []uikit.Size         `json:"sizes"`      // what the page was judged against
	CheckedAt int64                `json:"checked_at"` // ms
	Findings  []widgetlint.Finding `json:"findings"`   // never null
}

// lintRun is the lint of a page that is being installed, or that a dry run
// would install: the record to keep, and what the warnings say about it.
type lintRun struct {
	record WidgetLintRecord
	lines  []string
}

func lintSettingKey(appID, name string) string {
	return widgetLintSetting + appID + "." + name
}

// lintWarning is how one finding reads among the warnings of a write. The
// warnings are plain lines, so a finding brings all of itself: its code,
// where it is, what is wrong and what to do instead.
func lintWarning(loc i18n.Locale, f widgetlint.Finding) string {
	return i18n.T(loc, "lint.warn.finding", f.Code, f.File, f.Line, f.Message, f.FixHint)
}

// lintPage checks the entry of a widget page against the sizes the widget is
// declared for. nil when there is no HTML page to check.
func (s *UIService) lintPage(ctx context.Context, files pageFiles, appID, name, entry string, version int, sizes []uikit.Size, preview bool, previewOrientation string) *lintRun {
	if ext := strings.ToLower(filepath.Ext(entry)); ext != ".html" && ext != ".htm" {
		return nil
	}
	src, ok := files.read(entry)
	if !ok {
		return nil
	}
	// The record says what the page was judged against; a page for the
	// preview alone was judged against none of the sizes (the widest canvas,
	// see widgetlint.Options), and that is an empty list on the wire, not null.
	if sizes == nil {
		sizes = []uikit.Size{}
	}
	loc := s.locale(ctx)
	findings := widgetlint.HTML(entry, src, widgetlint.Options{
		Sizes:              sizes,
		Preview:            preview,
		PreviewOrientation: previewOrientation,
		Read:               files.read,
		Lang:               string(loc),
	})
	if findings == nil {
		findings = []widgetlint.Finding{}
	}
	run := &lintRun{record: WidgetLintRecord{
		App: appID, Widget: name, Version: version, Sizes: sizes,
		CheckedAt: s.d.Now().UnixMilli(), Findings: findings,
	}}
	for i, f := range findings {
		if i == lintWarningMax {
			run.lines = append(run.lines, i18n.T(loc, "lint.warn.more",
				len(findings)-i, lintWarningMax))
			break
		}
		run.lines = append(run.lines, lintWarning(loc, f))
	}
	return run
}

// widgetLint returns the lint kept for the version of a hosted page that is
// current, nil when there is none: the widget is no page Hearth hosts, or
// the page was never checked, or what is kept is of a version gone by.
func widgetLint(ctx context.Context, r store.Reads, appID string, w WidgetDecl) (*WidgetLintRecord, error) {
	if w.EffectiveSource() != WidgetSourcePage || w.EffectiveHosting() != WidgetHostingHearth || w.Page == nil || w.Page.Version <= 0 {
		return nil, nil
	}
	raw, ok, err := r.Setting(ctx, lintSettingKey(appID, w.Name))
	if err != nil {
		return nil, storeErr(err, "failed to read the widget's lint")
	}
	var rec WidgetLintRecord
	if !ok || json.Unmarshal([]byte(raw), &rec) != nil || rec.App != appID || rec.Widget != w.Name || rec.Version != w.Page.Version {
		return nil, nil
	}
	if rec.Findings == nil {
		rec.Findings = []widgetlint.Finding{}
	}
	// A record kept before the rule, of a page for the preview alone.
	if rec.Sizes == nil {
		rec.Sizes = []uikit.Size{}
	}
	return &rec, nil
}

// pageFiles reads the files of a widget page: as it is hosted, or on a dry
// run as it would be. Names are "/"-separated from the root of the package.
type pageFiles struct {
	html []byte // an inline page: the package is the one file index.html
	root string // a directory holding the package
	zip  string // a zip archive holding the package
}

// pageFilesOf is where a page's files are before it is installed: the inline
// page itself, or wherever static_path points.
func pageFilesOf(src, html string) pageFiles {
	if html != "" {
		return pageFiles{html: []byte(html)}
	}
	fi, err := os.Stat(src)
	if err != nil {
		return pageFiles{}
	}
	switch {
	case fi.IsDir():
		return pageFiles{root: src}
	case fi.Mode().IsRegular() && strings.EqualFold(filepath.Ext(src), ".zip"):
		return pageFiles{zip: src}
	case fi.Mode().IsRegular() && fi.Size() <= widgetLimits.MaxFileBytes:
		b, _ := os.ReadFile(src)
		return pageFiles{html: b}
	}
	// Nothing that can be read: not there, not a file of a kind Install
	// knows, or one over the limit of a single file.
	return pageFiles{}
}

// read returns a file of the package. One over the limit of a single file is
// not read: it could not be hosted.
func (p pageFiles) read(name string) ([]byte, bool) {
	if len(p.html) > 0 {
		if name != "index.html" {
			return nil, false
		}
		return p.html, true
	}
	if p.root != "" {
		if !plainFileName(name) {
			return nil, false
		}
		b, err := os.ReadFile(filepath.Join(p.root, filepath.FromSlash(name)))
		if err != nil || int64(len(b)) > widgetLimits.MaxFileBytes {
			return nil, false
		}
		return b, true
	}
	if p.zip == "" || !plainFileName(name) {
		return nil, false
	}
	return readZipMember(p.zip, name)
}

// plainFileName says whether name is a plain path inside the package: not
// empty, not absolute, and without a way up.
func plainFileName(name string) bool {
	return name != "" && !strings.Contains(name, "\\") && path.Clean(name) == name &&
		!strings.HasPrefix(name, "/") && name != ".." && !strings.HasPrefix(name, "../")
}

// zipMember is one file of a zip archive, under its name from the root of
// the package.
type zipMember struct {
	f    *zip.File
	name string
}

// readZipMember reads one file of a zip archive that holds a widget page. A
// directory every file of the archive shares is the folder it was made from,
// and is no part of the names.
func readZipMember(zipPath, name string) ([]byte, bool) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, false
	}
	defer zr.Close()
	var members []zipMember
	for _, f := range zr.File {
		n := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if n == "." || strings.HasPrefix(n, "/") || n == ".." || strings.HasPrefix(n, "../") {
			continue
		}
		members = append(members, zipMember{f, n})
	}
	if len(members) == 0 {
		return nil, false
	}
	if top, _, found := strings.Cut(members[0].name, "/"); found && sharedTop(members, top) {
		for i := range members {
			members[i].name = strings.TrimPrefix(members[i].name, top+"/")
		}
	}
	for _, m := range members {
		if m.name != name {
			continue
		}
		rc, err := m.f.Open()
		if err != nil {
			return nil, false
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, widgetLimits.MaxFileBytes+1))
		if err != nil || int64(len(b)) > widgetLimits.MaxFileBytes {
			return nil, false
		}
		return b, true
	}
	return nil, false
}

// sharedTop says whether every member of the archive is inside top.
func sharedTop(members []zipMember, top string) bool {
	for _, m := range members {
		if !strings.HasPrefix(m.name, top+"/") {
			return false
		}
	}
	return true
}
