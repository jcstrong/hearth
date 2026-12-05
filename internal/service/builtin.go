package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/jcstrong/hearth/internal/builtin"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// builtinOwner is the owner on the row of an official app.
const builtinOwner = "hearth"

// shippedWidgets are the size pages the binary ships for an official app, in
// the shape the store keeps: page widgets whose page is inside the Hearth
// binary. A fresh list on every call, so that nobody holds on to the one a
// comparison was made against.
func shippedWidgets(appID string) []WidgetDecl {
	a, ok := builtin.Lookup(appID)
	if !ok {
		return nil
	}
	ws := make([]WidgetDecl, 0, len(a.Widgets))
	for _, w := range a.Widgets {
		sizes := make([]uikit.Size, 0, len(w.Sizes))
		for _, sz := range w.Sizes {
			sizes = append(sizes, uikit.Size(sz))
		}
		ws = append(ws, WidgetDecl{Name: w.Name, Source: WidgetSourcePage, Sizes: sizes, Page: &WidgetPage{Hosting: WidgetHostingBuiltin}})
	}
	return ws
}

// isBuiltinApp reports whether id is an official app's.
func isBuiltinApp(id string) bool { return builtin.Known(id) }

// isBuiltinWidget reports whether name is a size page the binary ships for appID.
func isBuiltinWidget(appID, name string) bool {
	return slices.ContainsFunc(shippedWidgets(appID), func(w WidgetDecl) bool { return w.Name == name })
}

// widgetsRaw is how a list of declarations is stored on an app.
func widgetsRaw(ws []WidgetDecl) string {
	b, err := json.Marshal(ws)
	if err != nil {
		panic("service: widget declarations are not JSON-encodable: " + err.Error())
	}
	return string(b)
}

// EnsureBuiltinApps makes sure the store holds the official apps as the
// binary ships them. hearth serve calls it when it starts; on anything that
// is already right it writes nothing.
//
// An app that is missing is written whole: its row, its own size pages and
// its icon. One that is there is left as the user made it — the name, the
// description, the icon and the widgets are theirs to change. An id that an app
// of the user's already has is not touched: the official app then stays away,
// and the log says so.
func (s *AppService) EnsureBuiltinApps(ctx context.Context) error {
	var problems []error
	for _, a := range builtin.Apps() {
		if err := s.ensureBuiltinApp(ctx, a); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", a.ID, err))
		}
	}
	return errors.Join(problems...)
}

// ensureBuiltinApp is EnsureBuiltinApps for one app, in one transaction.
func (s *AppService) ensureBuiltinApp(ctx context.Context, a builtin.App) error {
	decls := shippedWidgets(a.ID)
	return s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		now := s.d.Now().Unix()
		cur, err := tx.Reads.GetApp(ctx, a.ID)
		switch {
		case errors.Is(err, store.ErrNotFound):
			// A deleted app keeps its id: the row cannot be written over it.
			if taken, err := tx.Reads.AppIDTaken(ctx, a.ID); err != nil {
				return storeErr(err, "failed to check the app id")
			} else if taken {
				slog.Warn("builtin: the id of an official app belongs to a deleted app; the official app stays away", "app", a.ID)
				return nil
			}
			row := App{
				ID: a.ID, HostID: "local", Name: a.Name, Description: a.Description,
				Kind: "builtin", Owner: builtinOwner, Source: "builtin", Status: "active",
				CreatedAt: now, UpdatedAt: now, Widgets: widgetsRaw(decls),
			}
			if err := tx.InsertApp(ctx, row); err != nil {
				return storeErr(err, "failed to save the app")
			}
			icon := iconDefRaw(IconDef{Src: builtin.IconRef(a.ID)})
			if err := tx.SetAppAppearance(ctx, a.ID, a.Name, icon, now); err != nil {
				return storeErr(err, "failed to save the icon")
			}
			slog.Info("builtin: an official app was added", "app", a.ID)
			return nil
		case err != nil:
			return storeErr(err, "failed to read app")
		case appKind(cur) != "builtin":
			slog.Warn("builtin: the id of an official app belongs to another app; the official app stays away",
				"app", a.ID, "kind", appKind(cur), "owner", cur.Owner)
			return nil
		}
		if cur.Kind != "builtin" || cur.Source != "builtin" || cur.Owner != builtinOwner {
			slog.Warn("builtin: an official app's row is not as it should be", "app", a.ID,
				"kind", cur.Kind, "source", cur.Source, "owner", cur.Owner)
		}
		return nil
	})
}

// checkBuiltinWidgets ensures no widget claims to ship with Hearth unless it
// is one of the official app's shipped size pages. Other widgets may be
// attached, modified, or removed freely.
func checkBuiltinWidgets(appID string, ws []WidgetDecl) error {
	shipped := shippedWidgets(appID)
	if shipped == nil {
		return nil // not an official app: the general rules are the only ones
	}
	for i := range ws {
		if ws[i].EffectiveHosting() == WidgetHostingBuiltin && !isBuiltinWidget(appID, ws[i].Name) {
			return widgetBuiltinError(appID, ws[i].Name)
		}
	}
	return nil
}

func widgetBuiltinError(appID, name string) error {
	return herr.New("widget_builtin", fmt.Sprintf("size page %q of the official app %s ships with Hearth", name, appID),
		"leave it as it is and attach your widget under another name, in a size it does not use")
}
