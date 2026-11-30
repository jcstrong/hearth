package service

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

// TestPhoneHorizontalLayout: the fourth layout is a phone layout that flows
// sideways in 8 x 4 bands, and until it is first saved it follows the same
// rule as phone-vertical (the desktop layout the flow setting shows, xl to l).
func TestPhoneHorizontalLayout(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)

	l := mustLayout(t, svc, LayoutPhoneHorizontal)
	if l.Version != 0 || l.Device != "phone" || l.Flow != "horizontal" || l.Grid != (uikit.Grid{Cols: 8, BandRows: 4}) {
		t.Fatalf("layout meta = %+v", l)
	}
	if !sameStrings(keys(l.Items), []string{"app:a", "app:b", "app:c"}) {
		t.Fatalf("items = %v", keys(l.Items))
	}

	// An xl on the desktop shows as l here, packed in bands of 4 rows: a icon,
	// b takes the next 4x4, c fills the hole after b.
	mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "resize", Key: "app:b", Size: uikit.SizeXL})
	l = mustLayout(t, svc, LayoutPhoneHorizontal)
	if sizeOf(l.Items, "app:b") != uikit.SizeL {
		t.Fatalf("xl should show as l on the sideways phone layout: %+v", l.Items)
	}
	want := map[string]string{
		"app:a": "0,0 1x1",
		"app:b": "1,0 4x4",
		"app:c": "5,0 1x1",
	}
	for _, p := range l.Placements {
		if got := fmt.Sprintf("%d,%d %dx%d", p.X, p.Y, p.W, p.H); got != want[p.Key] {
			t.Fatalf("placement of %s = %s, want %s", p.Key, got, want[p.Key])
		}
	}

	// The two phone layouts are independent: editing one leaves the other.
	mustOp(t, svc, LayoutPhoneVertical, LayoutOp{Op: "remove", AppID: "a"})
	if l := mustLayout(t, svc, LayoutPhoneHorizontal); !sameStrings(keys(l.Items), []string{"app:a", "app:b", "app:c"}) {
		t.Fatalf("phone-horizontal must not follow phone-vertical: %v", keys(l.Items))
	}

	// A 4-row band cannot hold two 4x4 blocks inside 8 columns with an icon in
	// front, so the second 4x4 bridges the band seam flush against app:b at x=5.
	mustOp(t, svc, LayoutPhoneHorizontal, LayoutOp{Op: "resize", Key: "app:c", Size: uikit.SizeL})
	l = mustLayout(t, svc, LayoutPhoneHorizontal)
	for _, p := range l.Placements {
		if p.Key == "app:c" && (p.X != 5 || p.Y != 0) {
			t.Fatalf("the second 4x4 block bridges the band seam flush against app:b: %+v", p)
		}
	}

	// Saving an xl brings it down to l and says so.
	r, err := svc.SaveLayout(bg, ActorUser, LayoutPhoneHorizontal, SaveLayoutReq{BaseVersion: l.Version, Items: []uikit.Item{appItem("a", uikit.SizeXL)}})
	if err != nil {
		t.Fatal(err)
	}
	if sizeOf(r.Result.Items, "app:a") != uikit.SizeL || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "xl") {
		t.Fatalf("save = %+v", r)
	}

	// copy_from works both ways between the phone layouts.
	mustOp(t, svc, LayoutPhoneHorizontal, LayoutOp{Op: "copy_from", From: LayoutPhoneVertical})
	if l := mustLayout(t, svc, LayoutPhoneHorizontal); !sameStrings(keys(l.Items), []string{"app:b", "app:c"}) {
		t.Fatalf("copy from phone-vertical = %v", keys(l.Items))
	}

	// An unknown id is refused with every layout named in the hint.
	_, err = svc.Layout(bg, "phone-sideways")
	if errCode(err) != "layout_not_found" || !strings.Contains(fixHint(err), "phone-horizontal") {
		t.Fatalf("unknown layout: %v", err)
	}
}

// TestPhoneHorizontalFollowsTheVerticalDesktop: with flow=vertical the phone
// layouts start from desktop-vertical, like phone-vertical does.
func TestPhoneHorizontalFollowsTheVerticalDesktop(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "place", AppID: "a", Index: intp(2)}) // b c a
	mustOp(t, svc, LayoutDesktopVertical, LayoutOp{Op: "place", AppID: "c", Index: intp(0)})   // c b a
	mustTheme(t, svc, ThemePatch{Flow: strp("vertical")})
	if l := mustLayout(t, svc, LayoutPhoneHorizontal); !sameStrings(keys(l.Items), []string{"app:c", "app:b", "app:a"}) {
		t.Fatalf("phone-horizontal = %v", keys(l.Items))
	}
}
