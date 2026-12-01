package service

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// UIService owns the home screen: layouts, theme, palettes, app appearance and
// the change log. CLI, REST and MCP all call it (batch plan §3.3, §3.8).
//
// Every write follows validate → (inside one transaction) write the target and
// the change record → commit. dry_run runs the same code and skips the writes.
// Code inside a transaction reads through the *store.Tx only: the pool has a
// single connection, so touching the Store there would deadlock.
type UIService struct {
	d Deps

	// widgetData carries the requests to fetch a template widget's data now
	// (RequestWidgetData) to the puller of the running server.
	widgetData chan widgetKey
}

func newUIService(d Deps) *UIService {
	return &UIService{d: d, widgetData: make(chan widgetKey, 64)}
}

// Actor says who made a change: "user", "cli" or "agent:<name>".
type Actor string

// Actors.
const (
	ActorUser Actor = "user"
	ActorCLI  Actor = "cli"
)

var agentNameRe = regexp.MustCompile(`^[a-z0-9._-]{1,32}$`)

// AgentActor builds the actor of an agent.
func AgentActor(name string) Actor { return Actor("agent:" + name) }

// IsAgent reports whether the actor is an agent.
func (a Actor) IsAgent() bool { return strings.HasPrefix(string(a), "agent:") }

func (a Actor) validate() error {
	switch {
	case a == ActorUser, a == ActorCLI:
		return nil
	case a.IsAgent() && agentNameRe.MatchString(strings.TrimPrefix(string(a), "agent:")):
		return nil
	}
	return herr.New("invalid_actor", fmt.Sprintf("actor %q is not valid", string(a)),
		`actor must be "user", "cli" or "agent:<name>" with name matching [a-z0-9._-]{1,32}`)
}

// LayoutID names one of the four layouts.
type LayoutID string

// Layout ids.
const (
	LayoutDesktopHorizontal LayoutID = "desktop-horizontal"
	LayoutDesktopVertical   LayoutID = "desktop-vertical"
	LayoutPhoneVertical     LayoutID = "phone-vertical"
	LayoutPhoneHorizontal   LayoutID = "phone-horizontal"
)

// layoutIDs lists the layouts in display order.
var layoutIDs = []LayoutID{LayoutDesktopHorizontal, LayoutDesktopVertical, LayoutPhoneVertical, LayoutPhoneHorizontal}

// layoutHint names every layout for error messages and help texts.
const layoutHint = "use desktop-horizontal, desktop-vertical, phone-vertical or phone-horizontal"

type layoutInfo struct {
	Device string
	Flow   string
	Grid   uikit.Grid
	Phone  bool
	Label  string // for change summaries
}

func layoutInfoOf(id LayoutID) (layoutInfo, error) {
	switch id {
	case LayoutDesktopHorizontal:
		return layoutInfo{"desktop", "horizontal", uikit.GridDesktopHorizontal, false, "桌面横向"}, nil
	case LayoutDesktopVertical:
		return layoutInfo{"desktop", "vertical", uikit.GridDesktopVertical, false, "桌面纵向"}, nil
	case LayoutPhoneVertical:
		return layoutInfo{"phone", "vertical", uikit.GridPhone, true, "手机"}, nil
	case LayoutPhoneHorizontal:
		return layoutInfo{"phone", "horizontal", uikit.GridPhoneHorizontal, true, "手机横屏"}, nil
	}
	return layoutInfo{}, herr.New("layout_not_found", fmt.Sprintf("unknown layout id %q", string(id)), layoutHint)
}

// WriteResult is what every UI write returns. On a dry run it also says
// what the write would have done (Plan).
type WriteResult[T any] struct {
	Status     string     `json:"status"` // "applied" | "dry_run"
	ChangeID   string     `json:"change_id,omitempty"`
	PreviewURL string     `json:"preview_url,omitempty"`
	Warnings   []string   `json:"warnings,omitempty"`
	Plan       *WritePlan `json:"plan,omitempty"`
	Result     T          `json:"result"`
}

// WritePlan is what a dry run says the write would do: the change record it
// would add — its kind, target and summary, and the target before and after
// — or that there would be nothing to record. The after is every field the
// write would store, exactly as the record keeps it for a revert: for an app
// its name, icon, description, address, code directory, widgets, integrations
// and preview settings (the integrations carry their key_hint, never a key). Each
// write's result is its own — the app, the theme, a layout — and may be the
// target as it stands; the plan is the one place where "what would this
// write" is answered whole.
type WritePlan struct {
	Kind     string          `json:"kind"`
	Target   string          `json:"target"`
	Summary  string          `json:"summary"`
	NoChange bool            `json:"no_change"`
	Before   json.RawMessage `json:"before"` // null when the target did not exist
	After    json.RawMessage `json:"after"`
}

// Write statuses.
const (
	StatusApplied = "applied"
	StatusDryRun  = "dry_run"
)

func newResult[T any](dry bool, changeID string, warnings []string, result T) WriteResult[T] {
	st := StatusApplied
	if dry {
		st = StatusDryRun
	}
	return WriteResult[T]{Status: st, ChangeID: changeID, Warnings: warnings, Result: result}
}

// withPlan is res carrying what the dry run would have recorded; a write
// that was not a dry run gets nil and answers as before.
func withPlan[T any](res WriteResult[T], plan *WritePlan) WriteResult[T] {
	res.Plan = plan
	return res
}

const noChangeWarning = "没有变化，未记录变更"

// change describes one record to write. before / after are JSON snapshots of the
// target; nil means absent.
type change struct {
	kind, target, summary string
	before, after         *string
	revertOf              string
}

func snap(v any) *string {
	b, err := json.Marshal(v)
	if err != nil {
		panic("service: snapshot is not JSON-encodable: " + err.Error())
	}
	s := string(b)
	return &s
}

func sameSnap(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// planOf is the change c as a dry run reports it.
func planOf(c change, noChange bool) *WritePlan {
	p := &WritePlan{Kind: c.kind, Target: c.target, Summary: c.summary, NoChange: noChange}
	if c.before != nil {
		p.Before = json.RawMessage(*c.before)
	}
	if c.after != nil {
		p.After = json.RawMessage(*c.after)
	}
	return p
}

// commit applies one validated write. When before and after are identical it
// does nothing and reports noChange (no version bump, no change record). On a
// dry run it also does nothing, and says instead what it would have recorded
// (plan, nil otherwise): the write has come the same way — the same checks,
// on the same inputs — and only this last step tells the two apart.
// Otherwise it calls apply (which writes the target through the same tx) and
// then appends the change record.
func (s *UIService) commit(ctx context.Context, tx *store.Tx, a Actor, dry bool, c change, apply func() error) (changeID string, noChange bool, plan *WritePlan, err error) {
	if sameSnap(c.before, c.after) {
		if dry {
			plan = planOf(c, true)
		}
		return "", true, plan, nil
	}
	if dry {
		return "", false, planOf(c, false), nil
	}
	if err := apply(); err != nil {
		return "", false, nil, err
	}
	id, err := s.insertChange(ctx, tx, a, c)
	return id, false, nil, err
}

func (s *UIService) insertChange(ctx context.Context, tx *store.Tx, a Actor, c change) (string, error) {
	id := newChangeID()
	_, err := tx.InsertChange(ctx, store.ChangeRow{
		ID: id, Actor: string(a), Kind: c.kind, Target: c.target, Summary: c.summary,
		Before: c.before, After: c.after, CreatedAt: s.d.Now().UnixMilli(), RevertOf: c.revertOf,
	})
	if err != nil {
		return "", storeErr(err, "failed to record the change")
	}
	return id, nil
}

// newChangeID returns "chg_" plus 10 base32 characters.
func newChangeID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return "chg_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]))
}

// storeErr turns a storage failure into a herr.Error; a herr.Error passes through.
func storeErr(err error, msg string) error {
	var he *herr.Error
	if errors.As(err, &he) {
		return he
	}
	return herr.Wrap(err, "store_error", msg, "check that the data directory is writable and hearth.db is not corrupted")
}

func appNotFound(id string) error {
	return herr.New("app_not_found", "no app with id "+id, "call app_list (hearth app list) to see ids")
}

// getApp reads an app, mapping a missing one to app_not_found.
func getApp(ctx context.Context, r store.Reads, id string) (App, error) {
	a, err := r.GetApp(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return App{}, appNotFound(id)
	}
	if err != nil {
		return App{}, storeErr(err, "failed to read app")
	}
	return a, nil
}

func appNames(apps []App) map[string]string {
	m := make(map[string]string, len(apps))
	for _, a := range apps {
		m[a.ID] = a.Name
	}
	return m
}

func nameOf(names map[string]string, id string) string {
	if n, ok := names[id]; ok && n != "" {
		return n
	}
	return id
}
