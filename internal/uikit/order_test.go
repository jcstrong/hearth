package uikit

import (
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
)

func keysOf(items []Item) string {
	ks := make([]string, len(items))
	for i, it := range items {
		ks[i] = strings.TrimPrefix(it.Key, "app:")
	}
	return strings.Join(ks, ",")
}

func icons(ids ...string) []Item {
	var out []Item
	for _, id := range ids {
		out = append(out, app(id, SizeIcon))
	}
	return out
}

func TestMove(t *testing.T) {
	tests := []struct {
		name string
		key  string
		to   int
		want string
	}{
		{"forward", "app:a", 2, "b,c,a,d"},
		{"to the front", "app:d", 0, "d,a,b,c"},
		{"past the end clamps", "app:b", 99, "a,c,d,b"},
		{"negative clamps to the front", "app:b", -5, "b,a,c,d"},
		{"to its own place", "app:a", 0, "a,b,c,d"},
		{"unknown key", "app:zzz", 1, "a,b,c,d"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := icons("a", "b", "c", "d")
			orig := clone(in)
			if got := keysOf(Move(in, tt.key, tt.to)); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
			if !reflect.DeepEqual(in, orig) {
				t.Errorf("Move modified its input")
			}
		})
	}
}

func TestMoveFollowsInsertIndexAt(t *testing.T) {
	// Twelve columns, icons a b c d at x = 0 1 2 3. Dragging b onto cell (2, 0):
	// with b removed that cell holds d, so b lands in front of d.
	items := icons("a", "b", "c", "d")
	to := InsertIndexAt(items, GridDesktopVertical, false, "app:b", 2, 0)
	if got := keysOf(Move(items, "app:b", to)); got != "a,c,b,d" {
		t.Errorf("drop on d's cell: got %s, want a,c,b,d", got)
	}
	// Dragging a onto cell (1, 0): without a, that cell holds c.
	to = InsertIndexAt(items, GridDesktopVertical, false, "app:a", 1, 0)
	if got := keysOf(Move(items, "app:a", to)); got != "b,a,c,d" {
		t.Errorf("drop on c's cell: got %s, want b,a,c,d", got)
	}
}

func TestResize(t *testing.T) {
	in := icons("a", "b")
	orig := clone(in)
	out := Resize(in, "app:b", SizeL)
	if out[1].Size != SizeL || out[0].Size != SizeIcon {
		t.Errorf("got %+v", out)
	}
	if !reflect.DeepEqual(in, orig) {
		t.Errorf("Resize modified its input")
	}
	for name, got := range map[string][]Item{
		"invalid size": Resize(in, "app:b", Size("xxl")),
		"unknown key":  Resize(in, "app:nope", SizeXL),
	} {
		if !reflect.DeepEqual(got, in) {
			t.Errorf("%s: want unchanged, got %+v", name, got)
		}
	}
}

func TestRemove(t *testing.T) {
	in := icons("a", "b", "c")
	if got := keysOf(Remove(in, "app:b")); got != "a,c" {
		t.Errorf("got %s", got)
	}
	if got := keysOf(Remove(in, "app:zzz")); got != "a,b,c" {
		t.Errorf("unknown key: got %s", got)
	}
	if keysOf(in) != "a,b,c" {
		t.Errorf("Remove modified its input")
	}
}

func TestRestore(t *testing.T) {
	tests := []struct {
		name  string
		app   string
		index int
		want  string
	}{
		{"in the middle", "c", 1, "a,c,b"},
		{"at the front", "c", 0, "c,a,b"},
		{"index past the end appends", "c", 99, "a,b,c"},
		{"negative index appends", "c", -1, "a,b,c"},
		{"already present is a no-op", "a", 1, "a,b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Restore(icons("a", "b"), tt.app, tt.index)
			if keysOf(got) != tt.want {
				t.Errorf("got %s, want %s", keysOf(got), tt.want)
			}
		})
	}
	got := Restore(nil, "c", 0)
	if len(got) != 1 || got[0] != (Item{Key: "app:c", Kind: KindApp, AppID: "c", Size: SizeIcon}) {
		t.Errorf("restored item should be an icon app item, got %+v", got)
	}
}

func TestAddSpacer(t *testing.T) {
	in := icons("a", "b")
	got := AddSpacer(in, "spacer:abcd1234", SizeS, 1)
	if len(got) != 3 || got[1] != (Item{Key: "spacer:abcd1234", Kind: KindSpacer, Size: SizeS}) {
		t.Errorf("got %+v", got)
	}
	if got := AddSpacer(in, "spacer:abcd1234", SizeIcon, 99); len(got) != 3 || got[2].Key != "spacer:abcd1234" {
		t.Errorf("out of range index should append, got %+v", got)
	}
	for name, bad := range map[string][]Item{
		"size m":        AddSpacer(in, "spacer:1", SizeM, 0),
		"size xl":       AddSpacer(in, "spacer:1", SizeXL, 0),
		"duplicate key": AddSpacer(AddSpacer(in, "spacer:1", SizeS, 0), "spacer:1", SizeS, 0),
	} {
		wantLen := 2
		if name == "duplicate key" {
			wantLen = 3
		}
		if len(bad) != wantLen {
			t.Errorf("%s: want %d items, got %d", name, wantLen, len(bad))
		}
	}
	if len(in) != 2 {
		t.Errorf("AddSpacer modified its input")
	}
}

func TestNewSpacerKey(t *testing.T) {
	re := regexp.MustCompile(`^spacer:[0-9a-f]{8}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		k := NewSpacerKey()
		if !re.MatchString(k) {
			t.Fatalf("bad spacer key %q", k)
		}
		seen[k] = true
	}
	if len(seen) < 49 {
		t.Errorf("spacer keys collide: only %d unique of 50", len(seen))
	}
	if AppKey("immich") != "app:immich" {
		t.Errorf("AppKey = %q", AppKey("immich"))
	}
}

func TestArrangeWidgetsFirst(t *testing.T) {
	in := []Item{
		app("a", SizeIcon), app("b", SizeM), app("c", SizeIcon), app("d", SizeS), app("e", SizeXL),
		spacer("spacer:00000001", SizeIcon), spacer("spacer:00000002", SizeS),
	}
	got, err := Arrange(in, ArrangeWidgetsFirst, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "b,d,e,spacer:00000002,a,c,spacer:00000001"
	if keysOf(got) != want {
		t.Errorf("got %s, want %s", keysOf(got), want)
	}
	if keysOf(in) != "a,b,c,d,e,spacer:00000001,spacer:00000002" {
		t.Errorf("Arrange modified its input")
	}
}

func TestArrangeByName(t *testing.T) {
	in := []Item{
		spacer("spacer:00000001", SizeS),
		app("a", SizeIcon), app("b", SizeM), app("c", SizeIcon), app("d", SizeIcon),
		app("e", SizeIcon), app("f", SizeIcon), app("g", SizeIcon),
		spacer("spacer:00000002", SizeIcon),
	}
	names := map[string]string{
		"a": "banana", "b": "Zeta widget", "c": "Apple", "d": "cherry", "e": "Éclair", "f": "apple",
		// g has no name: it sorts by its id "g".
	}
	got, err := Arrange(in, ArrangeByName, names)
	if err != nil {
		t.Fatal(err)
	}
	// widgets first; then apple(c), apple(f) in original order, banana, cherry,
	// g, Éclair (É is above z in code point order); spacers last.
	want := "b,c,f,a,d,g,e,spacer:00000001,spacer:00000002"
	if keysOf(got) != want {
		t.Errorf("got %s, want %s", keysOf(got), want)
	}
}

func TestArrangeEmptyAndErrors(t *testing.T) {
	for _, mode := range []string{ArrangeWidgetsFirst, ArrangeByName} {
		got, err := Arrange(nil, mode, nil)
		if err != nil || len(got) != 0 {
			t.Errorf("%s on empty: %v, %v", mode, got, err)
		}
	}
	_, err := Arrange(icons("a"), "shuffle", nil)
	var he *herr.Error
	if !errors.As(err, &he) || he.Code != "invalid_arrange_mode" || he.FixHint == "" {
		t.Errorf("want invalid_arrange_mode with a hint, got %v", err)
	}
}

func TestCopyForDevice(t *testing.T) {
	in := []Item{app("a", SizeXL), app("b", SizeL), app("c", SizeIcon), spacer("spacer:1", SizeS)}
	phone := CopyForDevice(in, true)
	wantPhone := []Size{SizeL, SizeL, SizeIcon, SizeS}
	for i, it := range phone {
		if it.Size != wantPhone[i] {
			t.Errorf("phone[%d] = %q, want %q", i, it.Size, wantPhone[i])
		}
	}
	desk := CopyForDevice(in, false)
	if !reflect.DeepEqual(desk, in) {
		t.Errorf("desktop copy should be unchanged, got %+v", desk)
	}
	if in[0].Size != SizeXL {
		t.Errorf("CopyForDevice modified its input")
	}
	if len(CopyForDevice(nil, true)) != 0 {
		t.Errorf("empty input should give an empty copy")
	}
}
