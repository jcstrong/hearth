package i18n

import (
	"context"
	"regexp"
	"slices"
	"testing"
)

func TestNormalizeLocale(t *testing.T) {
	cases := []struct {
		in   string
		want Locale
		ok   bool
	}{
		{"zh-CN", LocaleZH, true},
		{"zh_CN", LocaleZH, true},
		{"zh-Hans", LocaleZH, true},
		{"zh-TW", LocaleZH, true},
		{"zh", LocaleZH, true},
		{"en", LocaleEN, true},
		{"en-US", LocaleEN, true},
		{"en_GB", LocaleEN, true},
		{"ja-JP", "", false}, // disabled until Japanese catalog is added
		{"fr-FR", "", false},
		{"", "", false},
		{"*", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeLocale(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("NormalizeLocale(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidSetting(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"", LocaleAuto, true},
		{"auto", LocaleAuto, true},
		{"AUTO", LocaleAuto, true},
		{"en", "en", true},
		{"en-US", "en", true},
		{"zh-CN", "zh-CN", true},
		{"zh", "zh-CN", true},
		{"ja", "", false},
		{"fr", "", false},
	}
	for _, tc := range cases {
		got, ok := ValidSetting(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ValidSetting(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestNegotiateAcceptLanguage(t *testing.T) {
	cases := []struct {
		header string
		want   Locale
	}{
		{"", ""},
		{"   ", ""},
		{"en-US,en;q=0.9,zh-CN;q=0.8", LocaleEN},
		{"zh-CN,zh;q=0.9,en;q=0.8", LocaleZH},
		{"fr-CH, fr;q=0.9, en;q=0.8, de;q=0.7, *;q=0.5", LocaleEN},
		{"fr-FR,fr;q=0.9", LocaleEN},
		{"ja-JP,ja;q=0.9", LocaleEN},
		{"en;q=0,zh-CN;q=0.5", LocaleZH},
		{"zh-CN;q=0.5,en-US;q=0.9", LocaleEN},
		{"*;q=0", LocaleEN},
	}
	for _, tc := range cases {
		if got := NegotiateAcceptLanguage(tc.header); got != tc.want {
			t.Errorf("NegotiateAcceptLanguage(%q) = %q, want %q", tc.header, got, tc.want)
		}
	}
}

func TestResolvePrecedence(t *testing.T) {
	base := context.Background()
	if got := Resolve(base, ""); got != DefaultLocale {
		t.Fatalf("Resolve(bg, '') = %q, want %q", got, DefaultLocale)
	}
	if got := Resolve(base, "en"); got != LocaleEN {
		t.Fatalf("Resolve(bg, 'en') = %q, want %q", got, LocaleEN)
	}
	reqEN := WithRequestLocale(base, "", "", "en-US,en;q=0.9")
	if got := Resolve(reqEN, "auto"); got != LocaleEN {
		t.Fatalf("Resolve(reqEN, 'auto') = %q, want %q", got, LocaleEN)
	}
	if got := Resolve(reqEN, "zh-CN"); got != LocaleZH {
		t.Fatalf("Resolve(reqEN, 'zh-CN') = %q, want %q", got, LocaleZH)
	}
	reqQuery := WithRequestLocale(base, "zh-CN", "en", "en-US")
	if got := Resolve(reqQuery, "auto"); got != LocaleZH {
		t.Fatalf("Resolve(reqQuery, 'auto') = %q, want %q", got, LocaleZH)
	}
	reqHdr := WithRequestLocale(base, "", "fr-FR", "zh-CN")
	if got := Resolve(reqHdr, "auto"); got != LocaleEN {
		t.Fatalf("Resolve(reqHdr unmatched, 'auto') = %q, want %q", got, LocaleEN)
	}
	over := WithLocale(reqEN, LocaleZH)
	if got := Resolve(over, "en"); got != LocaleZH {
		t.Fatalf("Resolve(WithLocale(ZH), 'en') = %q, want %q", got, LocaleZH)
	}
}

var fmtVerbRe = regexp.MustCompile(`%(?:\[\d+\])?[-+# 0]*(?:\*|\d+)?(?:\.(?:\*|\d+))?[vTtbcdoqxXUeEfFgGsp]`)

func TestCatalogParity(t *testing.T) {
	for k, zhVal := range catalogZH {
		if zhVal == "" {
			t.Errorf("catalogZH[%q] is empty", k)
		}
		enVal, ok := catalogEN[k]
		if !ok {
			t.Errorf("catalogEN missing key %q", k)
			continue
		}
		if enVal == "" {
			t.Errorf("catalogEN[%q] is empty", k)
		}
		zhVerbs := fmtVerbRe.FindAllString(zhVal, -1)
		enVerbs := fmtVerbRe.FindAllString(enVal, -1)
		if !slices.Equal(zhVerbs, enVerbs) {
			t.Errorf("format verbs mismatch for %q: zh=%v en=%v", k, zhVerbs, enVerbs)
		}
	}
	for k := range catalogEN {
		if _, ok := catalogZH[k]; !ok {
			t.Errorf("catalogZH missing key %q", k)
		}
	}
}
