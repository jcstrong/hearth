package builtin

import (
	"io/fs"
	"strings"
	"testing"
)

// TestAppsAreWhole: every official app has its full page and every size page
// it declares, and the tree holds no file that belongs to none of them — a
// page nobody serves, or a declaration whose file is misspelt.
func TestAppsAreWhole(t *testing.T) {
	want := map[string]bool{}
	for _, a := range Apps() {
		if a.ID == "" || a.Name == "" || len(a.Widgets) == 0 {
			t.Errorf("app %+v is not whole", a)
		}
		want["pages/"+a.ID+"/index.html"] = true
		for _, w := range a.Widgets {
			if w.Name == "" || len(w.Sizes) == 0 {
				t.Errorf("%s: widget %+v is not whole", a.ID, w)
			}
			for _, sz := range w.Sizes {
				// The icon size has no page of its own: the home screen draws it.
				if sz != "s" && sz != "m" && sz != "l" && sz != "xl" {
					t.Errorf("%s/%s: size %q", a.ID, w.Name, sz)
				}
			}
			want["pages/"+a.ID+"/w/"+w.Name+".html"] = true
		}
	}
	var have []string
	err := fs.WalkDir(pages, "pages", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			have = append(have, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range have {
		if !want[p] {
			t.Errorf("%s is in the tree but nothing serves it", p)
		}
		delete(want, p)
	}
	for p := range want {
		t.Errorf("%s is declared but not in the tree", p)
	}
}

func TestLookup(t *testing.T) {
	if len(Apps()) != 2 {
		t.Fatalf("%d official apps: %+v", len(Apps()), Apps())
	}
	if a, ok := Lookup(SystemID); !ok || a.ID != SystemID || a.Name != "机器状态" {
		t.Fatalf("system: %+v, %v", a, ok)
	}
	if _, ok := Lookup("weather"); ok {
		t.Fatal("an app of the user's is official")
	}
	if !Known(ContainersID) || Known("") || Known("System") {
		t.Errorf("Known: %v %v %v", Known(ContainersID), Known(""), Known("System"))
	}
	if Apps()[0].Name = "changed"; Apps()[0].Name != "机器状态" {
		t.Fatal("Apps handed out the package's own slice")
	}
	if IconRef(SystemID) != "builtin:system" {
		t.Errorf("IconRef = %q", IconRef(SystemID))
	}
}

// TestPagesAreFoundByTheirNamesOnly: a full page and a size page are found
// by app id and widget name; anything that is not one of those, a path in
// particular, is not.
func TestPagesAreFoundByTheirNamesOnly(t *testing.T) {
	f, name, ok := FullPage(SystemID)
	if !ok || name != "pages/system/index.html" {
		t.Fatalf("full page: %v, %q, %v", f, name, ok)
	}
	if b, err := fs.ReadFile(f, name); err != nil || !strings.Contains(string(b), `data-builtin="system"`) {
		t.Fatalf("the full page of the machine status: %v", err)
	}
	if _, _, ok := FullPage("weather"); ok {
		t.Error("an app of the user's has a full page")
	}
	if _, name, ok := WidgetPage(ContainersID, "summary"); !ok || name != "pages/containers/w/summary.html" {
		t.Errorf("size page: %q, %v", name, ok)
	}
	for _, tc := range [][2]string{{SystemID, "summary"}, {SystemID, ""}, {SystemID, "../index"}, {"../system", "overview"}, {SystemID, "overview.html"}} {
		if _, _, ok := WidgetPage(tc[0], tc[1]); ok {
			t.Errorf("WidgetPage(%q, %q) found a page", tc[0], tc[1])
		}
	}
	if _, _, ok := FullPage("system/index"); ok {
		t.Error("FullPage found a page for a path")
	}
}

// TestSystemPagesAreSelfContainedAndSafe verifies that the machine status
// widget and full page share identical @@common CSS/JS blocks, never use
// innerHTML/insertAdjacentHTML/outerHTML, and contain no external URLs.
func TestSystemPagesAreSelfContainedAndSafe(t *testing.T) {
	fullBytes, err := fs.ReadFile(pages, "pages/system/index.html")
	if err != nil {
		t.Fatal(err)
	}
	widgetBytes, err := fs.ReadFile(pages, "pages/system/w/overview.html")
	if err != nil {
		t.Fatal(err)
	}
	full, widget := string(fullBytes), string(widgetBytes)

	// Shared @@common CSS and JS blocks must stay identical between widget and full page.
	splitCommon := func(src string) (css, js string) {
		first := strings.Index(src, "/* @@common")
		firstEnd := strings.Index(src[first:], "/* @@end-common */")
		second := strings.Index(src[first+firstEnd:], "/* @@common")
		if first < 0 || firstEnd < 0 || second < 0 {
			t.Fatalf("missing @@common blocks")
		}
		cssStart := first + strings.Index(src[first:], "\n") + 1
		css = src[cssStart : first+firstEnd]
		jsOff := first + firstEnd + second
		jsEnd := strings.Index(src[jsOff:], "/* @@end-common */")
		if jsEnd < 0 {
			t.Fatalf("missing JS @@end-common")
		}
		jsStart := jsOff + strings.Index(src[jsOff:], "\n") + 1
		js = src[jsStart : jsOff+jsEnd]
		return css, js
	}
	fCSS, fJS := splitCommon(full)
	wCSS, wJS := splitCommon(widget)
	if fCSS != wCSS {
		t.Errorf("CSS @@common block differs between index.html and w/overview.html")
	}
	if fJS != wJS {
		t.Errorf("JS @@common block differs between index.html and w/overview.html")
	}

	for name, src := range map[string]string{"system/index.html": full, "system/w/overview.html": widget} {
		// Allow the standard W3C SVG XML namespace URI; forbid any other http(s):// URLs.
		cleaned := strings.ReplaceAll(src, "http://www.w3.org/2000/svg", "")
		for _, forbidden := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "http://", "https://"} {
			if strings.Contains(cleaned, forbidden) {
				t.Errorf("%s contains forbidden token %q", name, forbidden)
			}
		}
		if !strings.Contains(src, "/apps/system/api/metrics") {
			t.Errorf("%s missing metrics endpoint", name)
		}
	}
	if !strings.Contains(widget, `<div class="w">`) {
		t.Errorf("system/w/overview.html must contain `<div class=\"w\">`")
	}
	if !strings.Contains(widget, "var(--exited") {
		t.Errorf("system/w/overview.html must use semantic token --exited")
	}
	if !strings.Contains(full, `href: '/apps/containers/'`) {
		t.Errorf("system/index.html must link to /apps/containers/")
	}
}

func TestBuiltinFullPagesHaveHomeBrandLink(t *testing.T) {
	for _, id := range []string{SystemID, ContainersID} {
		b, err := fs.ReadFile(pages, "pages/"+id+"/index.html")
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		if !strings.Contains(src, `href: '/'`) || !strings.Contains(src, `返回 Hearth 主屏`) {
			t.Errorf("%s full page missing home brand link", id)
		}
	}
}
