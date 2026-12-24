package cli

import (
	"context"
	"os"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/i18n"
)

// cliLocale returns the effective CLI locale from --lang or HEARTH_LANG,
// defaulting to i18n.DefaultLocale ("zh-CN") when neither is explicitly set.
func cliLocale(cmd *cobra.Command) i18n.Locale {
	if cmd != nil {
		if raw, err := cmd.Flags().GetString("lang"); err == nil && raw != "" {
			if loc, ok := i18n.NormalizeLocale(raw); ok {
				return loc
			}
		}
	}
	if raw := os.Getenv("HEARTH_LANG"); raw != "" {
		if loc, ok := i18n.NormalizeLocale(raw); ok {
			return loc
		}
	}
	return i18n.DefaultLocale
}

// cliCtx returns cmd.Context() with an explicit locale override attached when
// --lang or HEARTH_LANG was provided.
func cliCtx(cmd *cobra.Command) context.Context {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	var raw string
	if cmd != nil {
		if v, err := cmd.Flags().GetString("lang"); err == nil && v != "" {
			raw = v
		}
	}
	if raw == "" {
		raw = os.Getenv("HEARTH_LANG")
	}
	if raw != "" {
		if loc, ok := i18n.NormalizeLocale(raw); ok {
			return i18n.WithLocale(ctx, loc)
		}
	}
	return ctx
}
