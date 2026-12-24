package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// DefaultThemeParams is used while no theme row exists
// (ink / auto / tonal / r12 / g12 / color / system / horizontal).
var DefaultThemeParams = uikit.ThemeParams{
	Scheme: "ink", Neutral: uikit.NeutralAuto, Card: uikit.CardTonal,
	Radius: 12, Gap: 12, Icons: "color", Mode: "system", Flow: "horizontal",
}

// agentWritableParams are the theme parameters an agent may change.
var agentWritableParams = []string{"scheme", "neutral", "card", "radius", "gap", "mode"}

// ThemePatch changes some theme parameters; nil fields stay as they are.
type ThemePatch struct {
	Scheme   *string `json:"scheme,omitempty"`
	Neutral  *string `json:"neutral,omitempty"`
	Card     *string `json:"card,omitempty"`
	Radius   *int    `json:"radius,omitempty"`
	Gap      *int    `json:"gap,omitempty"`
	Icons    *string `json:"icons,omitempty"`
	Mode     *string `json:"mode,omitempty"`
	Flow     *string `json:"flow,omitempty"`
	BandRows *int    `json:"band_rows,omitempty"`
}

// ThemeTokens holds the generated tokens of the three modes.
type ThemeTokens struct {
	Light uikit.TokenSet `json:"light"`
	Dark  uikit.TokenSet `json:"dark"`
	Night uikit.TokenSet `json:"night"`
}

// TokensFor returns the tokens of one mode. A zero ThemeTokens (an older
// caller that only filled light and dark) answers the dark set for night, so
// the page is never left without colours.
func (t ThemeTokens) TokensFor(m uikit.Mode) uikit.TokenSet {
	switch m {
	case uikit.ModeLight:
		return t.Light
	case uikit.ModeNight:
		if t.Night != nil {
			return t.Night
		}
	}
	return t.Dark
}

// Swatch is one colour per mode, as hex.
type Swatch struct {
	Light string `json:"light"`
	Dark  string `json:"dark"`
}

// PaletteInfo describes one palette for pickers. The swatch of a scheme is its
// accent, the swatch of a neutral is its t3 grey.
type PaletteInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Builtin bool   `json:"builtin"`
	Swatch  Swatch `json:"swatch"`
}

// Theme is the stored parameters plus everything derived from them.
type Theme struct {
	Version  int               `json:"version"`
	Params   uikit.ThemeParams `json:"params"`
	Tokens   ThemeTokens       `json:"tokens"`
	Palettes []PaletteInfo     `json:"palettes"`
}

// paletteDef is the JSON stored in palettes.def.
type paletteDef struct {
	Neutral uikit.Neutral `json:"neutral"`
	Accent  *uikit.Accent `json:"accent,omitempty"`
}

// paletteSet implements uikit.PaletteSource over the custom palettes.
type paletteSet map[string]uikit.Palette

func (p paletteSet) Palette(id string) (uikit.Palette, bool) {
	v, ok := p[id]
	return v, ok
}

func paletteFromRow(row store.PaletteRow) (uikit.Palette, error) {
	var def paletteDef
	if err := json.Unmarshal([]byte(row.Def), &def); err != nil {
		return uikit.Palette{}, herr.Wrap(err, "store_error", fmt.Sprintf("stored palette %q is corrupted", row.ID), "remove it with palette_remove and add it again")
	}
	return uikit.Palette{ID: row.ID, Name: row.Name, Kind: row.Kind, Neutral: def.Neutral, Accent: def.Accent}, nil
}

func (s *UIService) customPalettes(ctx context.Context, r store.Reads) (paletteSet, []uikit.Palette, error) {
	rows, err := r.ListPalettes(ctx)
	if err != nil {
		return nil, nil, storeErr(err, "failed to list palettes")
	}
	set := paletteSet{}
	list := make([]uikit.Palette, 0, len(rows))
	for _, row := range rows {
		p, err := paletteFromRow(row)
		if err != nil {
			return nil, nil, err
		}
		set[p.ID] = p
		list = append(list, p)
	}
	return set, list, nil
}

// storedTheme returns the stored theme, or the default at version 0.
func (s *UIService) storedTheme(ctx context.Context, r store.Reads) (uikit.ThemeParams, int, error) {
	row, err := r.GetTheme(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return DefaultThemeParams, 0, nil
	}
	if err != nil {
		return uikit.ThemeParams{}, 0, storeErr(err, "failed to read theme")
	}
	var p uikit.ThemeParams
	if err := json.Unmarshal([]byte(row.Params), &p); err != nil {
		return uikit.ThemeParams{}, 0, herr.Wrap(err, "store_error", "stored theme is corrupted", "set the theme again with theme_set")
	}
	return p, row.Version, nil
}

func (s *UIService) themeParams(ctx context.Context, r store.Reads) (uikit.ThemeParams, error) {
	p, _, err := s.storedTheme(ctx, r)
	return p, err
}

// tokensOfAllModes builds the token set of each concrete mode for one theme.
func tokensOfAllModes(params uikit.ThemeParams, set paletteSet) (ThemeTokens, error) {
	var t ThemeTokens
	for _, m := range [3]struct {
		mode uikit.Mode
		into *uikit.TokenSet
	}{{uikit.ModeLight, &t.Light}, {uikit.ModeDark, &t.Dark}, {uikit.ModeNight, &t.Night}} {
		ts, err := uikit.Tokens(params, set, m.mode)
		if err != nil {
			return ThemeTokens{}, err
		}
		*m.into = ts
	}
	return t, nil
}

// Theme returns the parameters, the tokens of all three modes and the palette list.
func (s *UIService) Theme(ctx context.Context) (Theme, error) {
	r := s.d.Store.Reads()
	params, version, err := s.storedTheme(ctx, r)
	if err != nil {
		return Theme{}, err
	}
	return s.buildTheme(ctx, r, params, version)
}

func (s *UIService) buildTheme(ctx context.Context, r store.Reads, params uikit.ThemeParams, version int) (Theme, error) {
	set, custom, err := s.customPalettes(ctx, r)
	if err != nil {
		return Theme{}, err
	}
	tokens, err := tokensOfAllModes(params, set)
	if err != nil {
		return Theme{}, err
	}
	return Theme{
		Version: version, Params: params,
		Tokens:   tokens,
		Palettes: paletteInfos(custom, set, resolveLocale(ctx, r)),
	}, nil
}

// paletteInfos lists built-ins first, then custom palettes.
func paletteInfos(custom []uikit.Palette, set paletteSet, loc i18n.Locale) []PaletteInfo {
	all := append(uikit.BuiltinPalettes(), custom...)
	out := make([]PaletteInfo, 0, len(all))
	for _, p := range all {
		name := p.Name
		if p.Builtin {
			name = i18n.T(loc, "palette."+p.ID)
		}
		out = append(out, PaletteInfo{ID: p.ID, Name: name, Kind: p.Kind, Builtin: p.Builtin, Swatch: swatchOf(p, set)})
	}
	return out
}

func swatchOf(p uikit.Palette, set paletteSet) Swatch {
	params := DefaultThemeParams
	token := "accent"
	if p.Kind == uikit.KindNeutral {
		params.Neutral = p.ID
		token = "t3"
	} else {
		params.Scheme = p.ID
	}
	var sw Swatch
	if ts, err := uikit.Tokens(params, set, uikit.ModeLight); err == nil {
		sw.Light = ts[token]
	}
	if ts, err := uikit.Tokens(params, set, uikit.ModeDark); err == nil {
		sw.Dark = ts[token]
	}
	return sw
}

// validateParams checks ranges and that the palettes exist.
func (s *UIService) validateParams(p uikit.ThemeParams, set paletteSet) error {
	if err := uikit.ValidateTheme(p); err != nil {
		return err
	}
	_, err := uikit.Tokens(p, set, uikit.ModeLight)
	return err
}

// SetTheme changes theme parameters. Agents may only change scheme, neutral,
// card, radius, gap and mode.
func (s *UIService) SetTheme(ctx context.Context, a Actor, patch ThemePatch, dryRun bool) (WriteResult[Theme], error) {
	var zero WriteResult[Theme]
	if err := a.validate(); err != nil {
		return zero, err
	}
	if a.IsAgent() && (patch.Icons != nil || patch.Flow != nil || patch.BandRows != nil) {
		return zero, herr.New("param_not_agent_writable", "agents cannot change icons, flow or band_rows",
			"only the user can change icons and flow (or band_rows); you may change "+strings.Join(agentWritableParams, ", "))
	}
	if patch == (ThemePatch{}) {
		return zero, herr.New("empty_patch", "no theme parameter given", "pass at least one of scheme, neutral, card, radius, gap, mode")
	}
	var res WriteResult[Theme]
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		cur, version, err := s.storedTheme(ctx, tx.Reads)
		if err != nil {
			return err
		}
		next := cur
		if patch.Scheme != nil {
			next.Scheme = *patch.Scheme
		}
		if patch.Neutral != nil {
			next.Neutral = *patch.Neutral
		}
		if patch.Card != nil {
			next.Card = uikit.Card(*patch.Card)
		}
		if patch.Radius != nil {
			next.Radius = *patch.Radius
		}
		if patch.Gap != nil {
			next.Gap = *patch.Gap
		}
		if patch.Icons != nil {
			next.Icons = *patch.Icons
		}
		if patch.Mode != nil {
			next.Mode = *patch.Mode
		}
		if patch.Flow != nil {
			next.Flow = *patch.Flow
		}
		if patch.BandRows != nil {
			next.BandRows = *patch.BandRows
		}
		set, _, err := s.customPalettes(ctx, tx.Reads)
		if err != nil {
			return err
		}
		if err := s.validateParams(next, set); err != nil {
			return err
		}
		loc := resolveLocale(ctx, tx.Reads)
		names := paletteNames(set, loc)
		changeID, noChange, plan, err := s.commit(ctx, tx, a, dryRun, change{
			kind: "theme", target: "theme", summary: themeSummary(cur, next, names, loc),
			before: snap(cur), after: snap(next),
		}, func() error { return s.putTheme(ctx, tx, a, next, version+1) })
		if err != nil {
			return err
		}
		var warns []string
		newVersion := version
		if noChange {
			warns = append(warns, i18n.T(loc, "ui.noChange"))
		} else {
			newVersion = version + 1
		}
		th, err := s.buildTheme(ctx, tx.Reads, next, newVersion)
		if err != nil {
			return err
		}
		res = withPlan(newResult(dryRun, changeID, warns, th), plan)
		return nil
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	return res, nil
}

func (s *UIService) putTheme(ctx context.Context, tx *store.Tx, a Actor, p uikit.ThemeParams, version int) error {
	b, _ := json.Marshal(p)
	if err := tx.PutTheme(ctx, store.ThemeRow{Params: string(b), Version: version, UpdatedBy: string(a), UpdatedAt: s.d.Now().UnixMilli()}); err != nil {
		return storeErr(err, "failed to save the theme")
	}
	return nil
}

func paletteNames(set paletteSet, loc i18n.Locale) map[string]string {
	m := map[string]string{}
	for _, p := range uikit.BuiltinPalettes() {
		m[p.ID] = i18n.T(loc, "palette."+p.ID)
	}
	for id, p := range set {
		m[id] = p.Name
	}
	return m
}

var paletteIDRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

// UpsertPalette adds or updates a custom palette after ValidatePalette.
func (s *UIService) UpsertPalette(ctx context.Context, a Actor, p uikit.Palette, dryRun bool) (WriteResult[uikit.Palette], error) {
	var zero WriteResult[uikit.Palette]
	if err := a.validate(); err != nil {
		return zero, err
	}
	if !paletteIDRe.MatchString(p.ID) {
		return zero, herr.New("invalid_palette_id", fmt.Sprintf("palette id %q is invalid", p.ID), "use 2–32 characters from a-z, 0-9 and -")
	}
	for _, b := range uikit.BuiltinPalettes() {
		if b.ID == p.ID {
			return zero, herr.New("palette_builtin", fmt.Sprintf("%q is a built-in palette and cannot be changed", p.ID), "choose another id")
		}
	}
	p.Name = strings.TrimSpace(p.Name)
	if n := utf8.RuneCountInString(p.Name); n < 1 || n > 40 {
		return zero, herr.New("invalid_palette_name", "palette name must be 1–40 characters", "pass a short name")
	}
	p.Builtin = false
	if p.Kind == uikit.KindNeutral {
		p.Accent = nil
	}
	warnings, err := uikit.ValidatePalette(p)
	if err != nil {
		return zero, err
	}
	var res WriteResult[uikit.Palette]
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		var beforeP *uikit.Palette
		row, err := tx.GetPalette(ctx, p.ID)
		switch {
		case err == nil:
			old, perr := paletteFromRow(row)
			if perr != nil {
				return perr
			}
			beforeP = &old
		case errors.Is(err, store.ErrNotFound):
		default:
			return storeErr(err, "failed to read palette")
		}
		params, _, err := s.storedTheme(ctx, tx.Reads)
		if err != nil {
			return err
		}
		if beforeP != nil {
			if params.Scheme == p.ID && p.Kind != uikit.KindScheme || params.Neutral == p.ID && p.Kind != uikit.KindNeutral {
				return herr.New("palette_in_use", fmt.Sprintf("palette %q is in use and cannot change kind", p.ID), "switch the theme to another palette first")
			}
		}
		loc := resolveLocale(ctx, tx.Reads)
		var before *string
		summary := i18n.T(loc, "theme.palette.add", p.Name)
		if beforeP != nil {
			before = snap(*beforeP)
			summary = i18n.T(loc, "theme.palette.update", p.Name)
		}
		def, _ := json.Marshal(paletteDef{Neutral: p.Neutral, Accent: p.Accent})
		now := s.d.Now().UnixMilli()
		changeID, noChange, plan, err := s.commit(ctx, tx, a, dryRun, change{
			kind: "palette", target: "palette:" + p.ID, summary: summary, before: before, after: snap(p),
		}, func() error {
			return tx.PutPalette(ctx, store.PaletteRow{
				ID: p.ID, Kind: p.Kind, Name: p.Name, Def: string(def), CreatedBy: string(a), CreatedAt: now, UpdatedAt: now,
			})
		})
		if err != nil {
			return err
		}
		if noChange {
			warnings = append(warnings, i18n.T(loc, "ui.noChange"))
		}
		res = withPlan(newResult(dryRun, changeID, warnings, p), plan)
		return nil
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	return res, nil
}

// RemovePalette deletes a custom palette that the theme does not use.
func (s *UIService) RemovePalette(ctx context.Context, a Actor, id string) (WriteResult[struct{}], error) {
	var zero WriteResult[struct{}]
	if err := a.validate(); err != nil {
		return zero, err
	}
	for _, b := range uikit.BuiltinPalettes() {
		if b.ID == id {
			return zero, herr.New("palette_builtin", fmt.Sprintf("%q is a built-in palette and cannot be removed", id), "built-in palettes are always available")
		}
	}
	var res WriteResult[struct{}]
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		row, err := tx.GetPalette(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return herr.New("palette_not_found", fmt.Sprintf("no custom palette %q", id), "see ui_spec palettes for the available ids")
		}
		if err != nil {
			return storeErr(err, "failed to read palette")
		}
		old, err := paletteFromRow(row)
		if err != nil {
			return err
		}
		params, _, err := s.storedTheme(ctx, tx.Reads)
		if err != nil {
			return err
		}
		if params.Scheme == id || params.Neutral == id {
			return herr.New("palette_in_use", fmt.Sprintf("palette %q is used by the current theme", id), "switch the theme to another palette first")
		}
		loc := resolveLocale(ctx, tx.Reads)
		changeID, _, _, err := s.commit(ctx, tx, a, false, change{
			kind: "palette", target: "palette:" + id, summary: i18n.T(loc, "theme.palette.delete", old.Name), before: snap(old), after: nil,
		}, func() error {
			if err := tx.DeletePalette(ctx, id); err != nil {
				return storeErr(err, "failed to delete the palette")
			}
			return nil
		})
		if err != nil {
			return err
		}
		res = newResult(false, changeID, nil, struct{}{})
		return nil
	})
	if err != nil {
		return zero, wrapTx(err)
	}
	return res, nil
}

// ---- summaries -------------------------------------------------------------

func themeSummary(a, b uikit.ThemeParams, names map[string]string, loc i18n.Locale) string {
	var parts []string
	pn := func(id string) string {
		if n, ok := names[id]; ok {
			return n
		}
		return id
	}
	if a.Scheme != b.Scheme {
		parts = append(parts, i18n.T(loc, "theme.summary.scheme", pn(b.Scheme)))
	}
	if a.Neutral != b.Neutral {
		if b.Neutral == uikit.NeutralAuto {
			parts = append(parts, i18n.T(loc, "theme.summary.neutralAuto"))
		} else {
			parts = append(parts, i18n.T(loc, "theme.summary.neutral", pn(b.Neutral)))
		}
	}
	if a.Card != b.Card {
		parts = append(parts, i18n.T(loc, "theme.summary.card", i18n.T(loc, "theme.card."+string(b.Card))))
	}
	if a.Radius != b.Radius {
		parts = append(parts, i18n.T(loc, "theme.summary.radius", b.Radius))
	}
	if a.Gap != b.Gap {
		parts = append(parts, i18n.T(loc, "theme.summary.gap", b.Gap))
	}
	if a.Icons != b.Icons {
		parts = append(parts, i18n.T(loc, "theme.summary.icons", i18n.T(loc, "theme.icons."+b.Icons)))
	}
	if a.Mode != b.Mode {
		parts = append(parts, i18n.T(loc, "theme.summary.mode", i18n.T(loc, "theme.mode."+b.Mode)))
	}
	if a.Flow != b.Flow {
		parts = append(parts, i18n.T(loc, "theme.summary.flow", i18n.T(loc, "theme.flow."+string(b.Flow))))
	}
	if len(parts) == 0 {
		return i18n.T(loc, "theme.summary.none")
	}
	return strings.Join(parts, i18n.T(loc, "theme.summary.sep"))
}
