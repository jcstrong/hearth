package service

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
)

// Settings are the home screen settings.
type Settings struct {
	DisplayName string `json:"display_name"`
	Favicon     string `json:"favicon"`
	FaviconHref string `json:"favicon_href"`
	Locale      string `json:"locale"`
	Hostname    string `json:"hostname"`
	Version     int    `json:"version"`
}

// SettingsPatch changes settings; nil keeps a field.
type SettingsPatch struct {
	DisplayName *string `json:"display_name,omitempty"`
	Favicon     *string `json:"favicon,omitempty"`
	Locale      *string `json:"locale,omitempty"`
}

const maxDisplayName = 40

// hostname reads the machine's host name, "unknown" when it cannot.
func hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "unknown"
	}
	return h
}

// readSetting reads one settings key through r, mapping errors to store_error.
func readSetting(ctx context.Context, r store.Reads, key string) (string, bool, error) {
	v, ok, err := r.Setting(ctx, key)
	if err != nil {
		return "", false, storeErr(err, "failed to read settings")
	}
	return v, ok, nil
}

// settingsVersion reads ui.settings_version; missing or broken means 0.
func settingsVersion(ctx context.Context, r store.Reads) (int, error) {
	v, ok, err := readSetting(ctx, r, settingSettingsVersion)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, nil
	}
	return n, nil
}

// resolveLocale resolves the effective UI locale from ctx and the stored ui.locale setting.
func resolveLocale(ctx context.Context, r store.Reads) i18n.Locale {
	stored := ""
	if v, ok, err := r.Setting(ctx, settingLocale); err == nil && ok {
		stored = v
	}
	return i18n.Resolve(ctx, stored)
}

// Locale returns the effective UI locale for ctx.
func (s *UIService) Locale(ctx context.Context) i18n.Locale {
	return resolveLocale(ctx, s.d.Store.Reads())
}

func (s *UIService) locale(ctx context.Context) i18n.Locale {
	return s.Locale(ctx)
}

// Settings returns the home screen settings: unset keys come back empty, the
// version counts every applied change.
func (s *UIService) Settings(ctx context.Context) (Settings, error) {
	r := s.d.Store.Reads()
	name, favicon := "", ""
	locale := i18n.LocaleAuto
	if v, ok, err := readSetting(ctx, r, settingDisplayName); err != nil {
		return Settings{}, err
	} else if ok {
		name = strings.TrimSpace(v)
	}
	if v, ok, err := readSetting(ctx, r, settingFavicon); err != nil {
		return Settings{}, err
	} else if ok {
		favicon = v
	}
	if v, ok, err := readSetting(ctx, r, settingLocale); err != nil {
		return Settings{}, err
	} else if ok {
		if norm, valid := i18n.ValidSetting(v); valid {
			locale = norm
		}
	}
	version, err := settingsVersion(ctx, r)
	if err != nil {
		return Settings{}, err
	}
	return Settings{DisplayName: name, Favicon: favicon, FaviconHref: faviconHref(favicon),
		Locale: locale, Hostname: hostname(), Version: version}, nil
}

// SetSettings changes the home screen settings. Every write is recorded as a
// change of kind "settings" with a {display_name, favicon, locale} snapshot and bumps
// ui.settings_version, so a revert restores them.
func (s *UIService) SetSettings(ctx context.Context, a Actor, p SettingsPatch, dryRun bool) (WriteResult[Settings], error) {
	var zero WriteResult[Settings]
	if err := a.validate(); err != nil {
		return zero, err
	}
	if p.DisplayName == nil && p.Favicon == nil && p.Locale == nil {
		return zero, herr.New("empty_patch", "nothing to change", "pass display_name, favicon, and/or locale")
	}
	var name *string
	if p.DisplayName != nil {
		n := strings.TrimSpace(*p.DisplayName)
		if c := utf8.RuneCountInString(n); c > maxDisplayName {
			return zero, herr.New("invalid_settings",
				fmt.Sprintf("display name is %d characters, over the %d limit", c, maxDisplayName),
				"display name must be at most 40 characters")
		}
		name = &n
	}
	if p.Favicon != nil && *p.Favicon != "" {
		if err := validateIconRef("favicon", *p.Favicon, true); err != nil {
			return zero, err
		}
	}
	var locale *string
	if p.Locale != nil {
		norm, ok := i18n.ValidSetting(*p.Locale)
		if !ok {
			return zero, herr.New("invalid_settings",
				fmt.Sprintf("unsupported locale %q", *p.Locale),
				"locale must be auto, zh-CN, or en")
		}
		locale = &norm
	}
	var (
		before, after settingsSnap
		version       int
		changeID      string
		noChange      bool
		plan          *WritePlan
	)
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		var err error
		cur := settingsSnap{Locale: i18n.LocaleAuto}
		if v, ok, err := readSetting(ctx, tx.Reads, settingDisplayName); err != nil {
			return err
		} else if ok {
			cur.DisplayName = strings.TrimSpace(v)
		}
		if v, ok, err := readSetting(ctx, tx.Reads, settingFavicon); err != nil {
			return err
		} else if ok {
			cur.Favicon = v
		}
		if v, ok, err := readSetting(ctx, tx.Reads, settingLocale); err != nil {
			return err
		} else if ok {
			if norm, valid := i18n.ValidSetting(v); valid {
				cur.Locale = norm
			}
		}
		v, vErr := settingsVersion(ctx, tx.Reads)
		if vErr != nil {
			return vErr
		}
		version = v
		next := cur
		if name != nil {
			next.DisplayName = *name
		}
		if p.Favicon != nil {
			next.Favicon = *p.Favicon
		}
		if locale != nil {
			next.Locale = *locale
		}
		before, after = cur, next
		loc := i18n.Resolve(ctx, after.Locale)
		summary := i18n.T(loc, "settings.summary.update")
		host := hostname()
		changedFields := 0
		if before.DisplayName != after.DisplayName {
			changedFields++
		}
		if before.Favicon != after.Favicon {
			changedFields++
		}
		if before.Locale != after.Locale {
			changedFields++
		}
		if changedFields == 1 {
			switch {
			case before.DisplayName != after.DisplayName:
				shown := after.DisplayName
				if shown == "" {
					shown = host
				}
				summary = i18n.T(loc, "settings.summary.name", shown)
			case before.Favicon != after.Favicon:
				summary = i18n.T(loc, "settings.summary.favicon")
			case before.Locale != after.Locale:
				summary = i18n.T(loc, "settings.summary.locale", i18n.T(loc, "settings.locale."+after.Locale))
			}
		}
		changeID, noChange, plan, err = s.commit(ctx, tx, a, dryRun, change{
			kind: "settings", target: "settings", summary: summary,
			before: snap(before), after: snap(after),
		}, func() error {
			if before.DisplayName != after.DisplayName {
				if err := tx.PutSetting(ctx, settingDisplayName, after.DisplayName); err != nil {
					return storeErr(err, "failed to save settings")
				}
			}
			if before.Favicon != after.Favicon {
				if err := tx.PutSetting(ctx, settingFavicon, after.Favicon); err != nil {
					return storeErr(err, "failed to save settings")
				}
			}
			if before.Locale != after.Locale {
				if err := tx.PutSetting(ctx, settingLocale, after.Locale); err != nil {
					return storeErr(err, "failed to save settings")
				}
			}
			if err := tx.PutSetting(ctx, settingSettingsVersion, strconv.Itoa(version+1)); err != nil {
				return storeErr(err, "failed to save the settings version")
			}
			return nil
		})
		return err
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	res := Settings{DisplayName: after.DisplayName, Favicon: after.Favicon,
		FaviconHref: faviconHref(after.Favicon), Locale: after.Locale, Hostname: hostname(), Version: version}
	if !noChange {
		res.Version = version + 1
	}
	var warns []string
	if noChange {
		warns = append(warns, i18n.T(s.locale(ctx), "ui.noChange"))
	}
	return withPlan(newResult(dryRun, changeID, warns, res), plan), nil
}

// faviconHref turns a favicon reference into the href of <link rel="icon">:
// empty → the Hearth logo, lib: → the icon library, data:image/
// and http(s) pass through, a single emoji becomes an inline SVG.
func faviconHref(f string) string {
	switch {
	case f == "":
		return "/logo.svg"
	case strings.HasPrefix(f, "lib:"):
		return "/api/iconlib/" + strings.TrimPrefix(f, "lib:")
	case strings.HasPrefix(f, "data:image/"), strings.HasPrefix(f, "http://"), strings.HasPrefix(f, "https://"):
		return f
	case isSingleEmoji(f):
		svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><text x="50" y="54" font-size="84" text-anchor="middle" dominant-baseline="middle">%s</text></svg>`, f)
		return "data:image/svg+xml," + encodeURIComponent(svg)
	default:
		return "/logo.svg"
	}
}

// encodeURIComponent encodes exactly like JavaScript's encodeURIComponent: only
// A–Z a–z 0–9 - _ . ! ~ * ' ( ) survive; every other byte becomes %XX.
func encodeURIComponent(s string) string {
	const unreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'()"
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(unreserved, s[i]) >= 0 {
			b.WriteByte(s[i])
		} else {
			fmt.Fprintf(&b, "%%%02X", s[i])
		}
	}
	return b.String()
}
