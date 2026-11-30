package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
)

// Quiet hours (免打扰): one switch and one to several windows in the
// machine's local time. Inside a window every notification above passive is
// lowered to passive, and once the window has ended a summary says what was
// silenced.

const (
	settingDNDOn      = "dnd.enabled"
	settingDNDWindows = "dnd.windows" // a JSON list of DNDWindow

	// MaxDNDWindows is how many windows quiet hours keep at most.
	MaxDNDWindows = 12
)

// DNDWindow is one quiet-hours window in the machine's local time. End may
// come before Start: the window then runs past midnight. A window whose
// start and end are the same never applies.
type DNDWindow struct {
	Start string `json:"start"` // HH:MM
	End   string `json:"end"`   // HH:MM
}

// DND is the quiet-hours setting as the settings page and the CLI see it.
type DND struct {
	Enabled bool        `json:"enabled"`
	Windows []DNDWindow `json:"windows"`
	// Silenced is how many notifications quiet hours lowered that the
	// summary has not gone out for yet.
	Silenced int `json:"silenced_count"`
}

var defaultDNDWindows = []DNDWindow{{Start: "00:30", End: "07:30"}}

// ---- reading and writing the setting ---------------------------------------

// setting is the switch and the windows, without the count.
func (s *NotifyService) setting(ctx context.Context) (DND, error) {
	d := DND{Enabled: true, Windows: slices.Clone(defaultDNDWindows)}
	raw, ok, err := s.d.Store.GetSetting(ctx, settingDNDWindows)
	if err != nil {
		return d, herr.Wrap(err, "store_error", "failed to read quiet hours", "")
	}
	if ok {
		var ws []DNDWindow
		if json.Unmarshal([]byte(raw), &ws) != nil || validateWindows(ws) != nil {
			return d, herr.New("store_error", "the stored quiet hours are not a list of windows",
				"save them again with `hearth dnd set --window HH:MM-HH:MM` or from the notification settings page")
		}
		d.Windows = ws
	}
	v, ok, err := s.d.Store.GetSetting(ctx, settingDNDOn)
	if err != nil {
		return d, herr.Wrap(err, "store_error", "failed to read quiet hours", "")
	}
	if ok {
		d.Enabled = v == "true"
	}
	return d, nil
}

// GetDND returns the quiet-hours setting; the default is on, 00:30–07:30.
func (s *NotifyService) GetDND(ctx context.Context) (DND, error) {
	d, err := s.setting(ctx)
	if err != nil {
		return d, err
	}
	if d.Silenced, err = s.d.Store.Reads().CountPendingDigest(ctx); err != nil {
		return d, herr.Wrap(err, "store_error", "failed to count the silenced notifications", "")
	}
	return d, nil
}

// SetDND validates and stores the quiet-hours setting. One to twelve
// windows; two windows may overlap, but two that are exactly the same are
// refused. It answers the setting as GetDND does.
func (s *NotifyService) SetDND(ctx context.Context, d DND) (DND, error) {
	d.Windows = slices.Clone(d.Windows)
	if err := validateWindows(d.Windows); err != nil {
		return DND{}, err
	}
	for i := range d.Windows {
		d.Windows[i] = DNDWindow{Start: normHM(d.Windows[i].Start), End: normHM(d.Windows[i].End)}
	}
	raw, err := json.Marshal(d.Windows)
	if err != nil {
		return DND{}, herr.Wrap(err, "internal", "could not encode the quiet hours", "")
	}
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		if err := tx.PutSetting(ctx, settingDNDOn, strconv.FormatBool(d.Enabled)); err != nil {
			return err
		}
		return tx.PutSetting(ctx, settingDNDWindows, string(raw))
	})
	if err != nil {
		return DND{}, herr.Wrap(err, "store_error", "failed to save quiet hours", "")
	}
	return s.GetDND(ctx)
}

// validateWindows refuses what cannot be stored; nil when the list will do.
func validateWindows(ws []DNDWindow) error {
	switch {
	case len(ws) == 0:
		return herr.New("invalid_argument", "quiet hours need at least one window; switch them off instead",
			`send one window, e.g. {"enabled":false,"windows":[{"start":"00:30","end":"07:30"}]}`)
	case len(ws) > MaxDNDWindows:
		return herr.New("invalid_argument", fmt.Sprintf("quiet hours keep at most %d windows", MaxDNDWindows), "remove some and send the list again")
	}
	for i, w := range ws {
		if _, err := parseHM(w.Start); err != nil {
			return err
		}
		if _, err := parseHM(w.End); err != nil {
			return err
		}
		// The first one that repeats an earlier one is named.
		if j := slices.IndexFunc(ws[:i], func(prev DNDWindow) bool { return sameMinute(prev.Start, w.Start) && sameMinute(prev.End, w.End) }); j >= 0 {
			return herr.New("invalid_argument", fmt.Sprintf("window %d and window %d are exactly the same (%s–%s)", j+1, i+1, normHM(w.Start), normHM(w.End)),
				"change one of them or remove it; overlapping windows are fine")
		}
	}
	return nil
}

// sameMinute says whether two times of day are the same moment, however they
// are spelled.
func sameMinute(a, b string) bool {
	return parseHMValue(a) == parseHMValue(b)
}

// ---- judging a moment ------------------------------------------------------

func parseHM(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, herr.New("invalid_argument", "time "+strconv.Quote(s)+" is not HH:MM", "use 24-hour HH:MM, e.g. 00:30")
	}
	return t.Hour()*60 + t.Minute(), nil
}

// parseHMValue is parseHM for a time that was validated already.
func parseHMValue(s string) int {
	m, _ := parseHM(s)
	return m
}

// formatHM writes minutes since midnight as HH:MM.
func formatHM(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

// normHM is a validated time of day in its stored spelling, HH:MM.
func normHM(s string) string {
	return formatHM(parseHMValue(s))
}

// inWindow reports whether now falls inside [start, end), which may wrap
// midnight. start == end means an empty window.
func inWindow(now time.Time, start, end int) bool {
	m := now.Hour()*60 + now.Minute()
	switch {
	case start == end:
		return false
	case start < end:
		return m >= start && m < end
	default:
		return m >= start || m < end
	}
}

// quiet reports whether now is inside any of the windows, quiet hours being
// on.
func (s *NotifyService) quiet(ctx context.Context, now time.Time) (bool, error) {
	d, err := s.setting(ctx)
	if err != nil || !d.Enabled {
		return false, err
	}
	for _, w := range d.Windows {
		if inWindow(now, parseHMValue(w.Start), parseHMValue(w.End)) {
			return true, nil
		}
	}
	return false, nil
}

// DNDUpdate is the body of PUT /api/notify/dnd: the switch and the list of
// windows. A server of an earlier shape took one window as start and end;
// that spelling is still read, as a list of that one window. Windows is raw
// so that a list that is there but empty tells from one that is not there.
type DNDUpdate struct {
	Enabled *bool           `json:"enabled"`
	Windows json.RawMessage `json:"windows"`
	Start   string          `json:"start"`
	End     string          `json:"end"`
}

// Dnd is the setting the body asks for; what cannot be read is an invalid_argument.
func (u DNDUpdate) Dnd() (DND, error) {
	const example = `send {"enabled":true,"windows":[{"start":"00:30","end":"07:30"}]}`
	single := u.Start != "" || u.End != ""
	switch {
	case u.Enabled == nil:
		return DND{}, herr.New("invalid_argument", "enabled is required", example)
	case len(u.Windows) > 0 && string(u.Windows) != "null" && single:
		return DND{}, herr.New("invalid_argument", "send windows, or start and end for one window, not both", example)
	case len(u.Windows) > 0 && string(u.Windows) != "null":
		var ws []DNDWindow
		if err := json.Unmarshal(u.Windows, &ws); err != nil {
			return DND{}, herr.New("invalid_argument", "windows must be a list of {start, end}", example)
		}
		return DND{Enabled: *u.Enabled, Windows: ws}, nil
	case u.Start != "" && u.End != "":
		return DND{Enabled: *u.Enabled, Windows: []DNDWindow{{Start: u.Start, End: u.End}}}, nil
	}
	return DND{}, herr.New("invalid_argument", "windows is required", example)
}
