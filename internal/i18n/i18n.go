// Package i18n provides locale negotiation, context propagation, and
// message catalogs for Hearth's server-rendered UI, prompts, and diagnostics.
package i18n

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Locale identifies a supported Hearth UI language tag.
type Locale string

const (
	// LocaleAuto follows the browser / HTTP request language when stored in settings.
	LocaleAuto = "auto"
	// LocaleZH is Simplified Chinese.
	LocaleZH Locale = "zh-CN"
	// LocaleEN is English.
	LocaleEN Locale = "en"
	// LocaleJA is Japanese (reserved; add to EnabledLocales once catalog_ja.go is populated).
	LocaleJA Locale = "ja"
)

// EnabledLocales lists the locales currently active in UI selection and negotiation.
// To enable Japanese, populate catalogJA and append LocaleJA here.
var EnabledLocales = []Locale{LocaleZH, LocaleEN}

// FallbackLocale is used whenever a browser/request language is present and unmatched.
const FallbackLocale = LocaleEN

// DefaultLocale is used when neither a stored setting nor any request language exists.
const DefaultLocale = LocaleZH

type ctxKey int

const (
	ctxKeyOverride ctxKey = iota
	ctxKeyRequest
)

// IsEnabled reports whether loc is an active user-facing locale.
func IsEnabled(loc Locale) bool {
	return slices.Contains(EnabledLocales, loc)
}

// NormalizeLocale maps a BCP-47-like tag (e.g. "zh-Hans", "en_US", "ja-JP") to an
// enabled Locale. Returns ("", false) when the tag is empty or not enabled.
func NormalizeLocale(tag string) (Locale, bool) {
	s := strings.TrimSpace(strings.ReplaceAll(tag, "_", "-"))
	if s == "" || s == "*" {
		return "", false
	}
	lower := strings.ToLower(s)
	switch {
	case lower == "zh" || strings.HasPrefix(lower, "zh-"):
		return LocaleZH, IsEnabled(LocaleZH)
	case lower == "en" || strings.HasPrefix(lower, "en-"):
		return LocaleEN, IsEnabled(LocaleEN)
	case lower == "ja" || strings.HasPrefix(lower, "ja-"):
		if IsEnabled(LocaleJA) {
			return LocaleJA, true
		}
		return "", false
	default:
		return "", false
	}
}

// ValidSetting validates and normalizes a settings.locale value.
// Empty string normalizes to "auto".
func ValidSetting(v string) (string, bool) {
	s := strings.TrimSpace(v)
	if s == "" || strings.EqualFold(s, LocaleAuto) {
		return LocaleAuto, true
	}
	if loc, ok := NormalizeLocale(s); ok {
		return string(loc), true
	}
	return "", false
}

// NegotiateAcceptLanguage parses an RFC 9110 Accept-Language header.
// If header is empty, it returns "". If header is non-empty and no enabled
// locale matches, it returns FallbackLocale (LocaleEN).
func NegotiateAcceptLanguage(header string) Locale {
	if strings.TrimSpace(header) == "" {
		return ""
	}
	type langPref struct {
		tag string
		q   float64
		idx int
	}
	parts := strings.Split(header, ",")
	prefs := make([]langPref, 0, len(parts))
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segs := strings.Split(part, ";")
		tag := strings.TrimSpace(segs[0])
		if tag == "" {
			continue
		}
		q := 1.0
		for _, param := range segs[1:] {
			param = strings.TrimSpace(param)
			if strings.HasPrefix(strings.ToLower(param), "q=") {
				if v, err := strconv.ParseFloat(strings.TrimSpace(param[2:]), 64); err == nil {
					if v < 0 {
						v = 0
					} else if v > 1 {
						v = 1
					}
					q = v
				}
			}
		}
		if q <= 0 {
			continue
		}
		prefs = append(prefs, langPref{tag: tag, q: q, idx: i})
	}
	if len(prefs) == 0 {
		return FallbackLocale
	}
	sort.SliceStable(prefs, func(i, j int) bool {
		if prefs[i].q != prefs[j].q {
			return prefs[i].q > prefs[j].q
		}
		return prefs[i].idx < prefs[j].idx
	})
	for _, p := range prefs {
		if loc, ok := NormalizeLocale(p.tag); ok {
			return loc
		}
	}
	return FallbackLocale
}

// WithLocale attaches an explicit locale override to ctx.
func WithLocale(ctx context.Context, loc Locale) context.Context {
	if !IsEnabled(loc) {
		return ctx
	}
	return context.WithValue(ctx, ctxKeyOverride, loc)
}

// WithRequestLocale resolves the request's preferred locale from ?lang=,
// X-Hearth-Locale, and Accept-Language in priority order and stores it in ctx.
// If all inputs are empty, ctx is returned unchanged.
func WithRequestLocale(ctx context.Context, queryLang, headerLocale, acceptLang string) context.Context {
	for _, raw := range []string{queryLang, headerLocale} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if loc, ok := NormalizeLocale(raw); ok {
			return context.WithValue(ctx, ctxKeyRequest, loc)
		}
		return context.WithValue(ctx, ctxKeyRequest, FallbackLocale)
	}
	if loc := NegotiateAcceptLanguage(acceptLang); loc != "" {
		return context.WithValue(ctx, ctxKeyRequest, loc)
	}
	return ctx
}

// RequestLocale returns the request locale stored in ctx, if any.
func RequestLocale(ctx context.Context) (Locale, bool) {
	if ctx == nil {
		return "", false
	}
	if loc, ok := ctx.Value(ctxKeyRequest).(Locale); ok && IsEnabled(loc) {
		return loc, true
	}
	return "", false
}

// Resolve determines the effective locale given ctx and the stored ui.locale setting.
// Precedence:
//  1. Explicit locale override in ctx (WithLocale)
//  2. Explicit enabled storedSetting ("zh-CN" or "en")
//  3. Request locale from ctx (?lang=, X-Hearth-Locale, Accept-Language)
//  4. DefaultLocale (LocaleZH for headerless internal calls)
func Resolve(ctx context.Context, storedSetting string) Locale {
	if ctx != nil {
		if loc, ok := ctx.Value(ctxKeyOverride).(Locale); ok && IsEnabled(loc) {
			return loc
		}
	}
	if s := strings.TrimSpace(storedSetting); s != "" && !strings.EqualFold(s, LocaleAuto) {
		if loc, ok := NormalizeLocale(s); ok {
			return loc
		}
	}
	if loc, ok := RequestLocale(ctx); ok {
		return loc
	}
	return DefaultLocale
}

var catalogs = map[Locale]map[string]string{
	LocaleZH: catalogZH,
	LocaleEN: catalogEN,
}

// T looks up key in loc's catalog (falling back to English, then key itself)
// and formats with args when provided.
func T(loc Locale, key string, args ...any) string {
	cat, ok := catalogs[loc]
	var msg string
	if ok {
		msg = cat[key]
	}
	if msg == "" {
		msg = catalogEN[key]
	}
	if msg == "" {
		msg = key
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}
