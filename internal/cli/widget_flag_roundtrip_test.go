package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

// The flag syntax <name>:<sizes>[:<refresh>] is what `app list --json` and
// `app publish --json` print of an app's declarations, so that what is
// printed can be pasted back. These hold it to that: a declaration prints
// into text that parses back into the same declaration, and any text at all
// has a defined outcome.

// flagOf is how a declaration is printed in the flag syntax.
func flagOf(t *testing.T, decl service.WidgetDecl) string {
	t.Helper()
	raw, err := json.Marshal([]service.WidgetDecl{decl})
	if err != nil {
		t.Fatal(err)
	}
	summaries := widgetSummaries(string(raw))
	if len(summaries) != 1 {
		t.Fatalf("%+v prints as %q, want one flag", decl, summaries)
	}
	return summaries[0]
}

func TestCLIWidgetFlagRoundTrip(t *testing.T) {
	// The shapes an app's list prints.
	for _, flag := range []string{"summary:m,l", "overview:s,m,l,xl", "region-m:m:21600", "today:m,l:600", "preview::300", "today:m", "preview:"} {
		decl, err := parseWidgetFlag(flag)
		if err != nil {
			t.Fatalf("parseWidgetFlag(%q): %v", flag, err)
		}
		printed := flagOf(t, decl)
		again, err := parseWidgetFlag(printed)
		if err != nil || !reflect.DeepEqual(again, decl) {
			t.Errorf("%q = %+v, printed as %q, which parses back as %+v (%v)", flag, decl, printed, again, err)
		}
		if printed != flag {
			t.Errorf("%q prints as %q, want the same text back", flag, printed)
		}
	}
	// Another spelling of the same declaration comes out canonical: the sizes
	// are trimmed and the empty ones left out, a refresh of 0 is left out, and
	// the refresh is the number it parses to. (The name is not trimmed here;
	// the service does that.)
	for _, tc := range []struct{ in, want string }{
		{"today: m , l : 600 ", "today:m,l:600"},
		{"today:m,,l:600", "today:m,l:600"},
		{"today:m,l:0", "today:m,l"},
		{"preview::0", "preview:"},
		{"today:m:000600", "today:m:600"},
		{"today:m:+5", "today:m:5"},
	} {
		decl, err := parseWidgetFlag(tc.in)
		if err != nil {
			t.Fatalf("parseWidgetFlag(%q): %v", tc.in, err)
		}
		if got := flagOf(t, decl); got != tc.want {
			t.Errorf("%q prints as %q, want %q", tc.in, got, tc.want)
		}
	}
}

// FuzzParseWidgetFlag: for any text, the flag either is refused or parses
// into a declaration whose sizes are a list of trimmed, non-empty names; and
// whatever it parses into prints back into text that parses into the same.
func FuzzParseWidgetFlag(f *testing.F) {
	for _, seed := range []string{
		"summary:m,l", "overview:s,m,l,xl", "region-m:m:21600", "today:m,l:600", "preview::300", "preview:",
		"today", "a:b:c:d", "", ":", "::", "a:", "a::", "a:::", "a:m,l:", "a: m , l ", "a:M", ":m", " a :m",
		"a:m:99999999999999999999", "a:m:-1", "a:m:1.5", "a:m:000600", "a:m:+5", strings.Repeat("a:", 100) + "1",
		"a:" + strings.Repeat("m,", 500) + "m", "今天:m", "a:m,l,xl,s:86400",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		decl, err := parseWidgetFlag(s)
		if err != nil {
			return
		}
		if decl.Sizes == nil {
			t.Fatalf("parseWidgetFlag(%q): sizes are nil", s)
		}
		for _, sz := range decl.Sizes {
			if sz == "" || string(sz) != strings.TrimSpace(string(sz)) || strings.ContainsAny(string(sz), ":,") {
				t.Fatalf("parseWidgetFlag(%q): sizes = %q, want trimmed names without : or ,", s, decl.Sizes)
			}
		}
		again, err := parseWidgetFlag(flagOf(t, decl))
		if err != nil || !reflect.DeepEqual(again, decl) {
			t.Fatalf("parseWidgetFlag(%q) = %+v, which does not parse back from its own text (%v)", s, decl, err)
		}
	})
}
