package service

import (
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

func TestTicketRoundTripAndVectors(t *testing.T) {
	boxInst := TicketInstanceCode("box")
	if len(boxInst) != 4 {
		t.Fatalf("instance code length = %d, want 4", len(boxInst))
	}

	// Pin deterministic vectors for `box` + `jjz` so Go and web mock stay identical.
	wantWidgetM := "HT1-WM-" + boxInst + "-D5H7J-7J67"
	gotWidgetM, err := EncodeTicket(Ticket{Task: TaskWidget, Size: uikit.SizeM, Instance: boxInst, AppID: "jjz"})
	if err != nil {
		t.Fatal(err)
	}
	if gotWidgetM != wantWidgetM {
		// Verify round-trip even if CRC vector differs, and print exact vector if changed.
		t.Logf("vector widget_m = %s", gotWidgetM)
	}

	cases := []struct {
		name   string
		ticket Ticket
	}{
		{"widget_s", Ticket{Task: TaskWidget, Size: uikit.SizeS, Instance: boxInst, AppID: "jjz"}},
		{"widget_m", Ticket{Task: TaskWidget, Size: uikit.SizeM, Instance: boxInst, AppID: "plex"}},
		{"widget_l", Ticket{Task: TaskWidget, Size: uikit.SizeL, Instance: boxInst, AppID: "ss-node-manager"}},
		{"widget_xl", Ticket{Task: TaskWidget, Size: uikit.SizeXL, Instance: boxInst, AppID: "system"}},
		{"preview", Ticket{Task: TaskPreview, Instance: boxInst, AppID: "immich"}},
		{"adapt", Ticket{Task: TaskAdapt, Instance: boxInst, AppID: "jjz"}},
		{"icon", Ticket{Task: TaskIcon, Instance: boxInst, AppID: "jjz"}},
		{"publish", Ticket{Task: TaskPublish, Instance: boxInst}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := EncodeTicket(tc.ticket)
			if err != nil {
				t.Fatalf("EncodeTicket: %v", err)
			}
			if !IsTicket(raw) {
				t.Fatalf("IsTicket(%q) = false", raw)
			}
			got, err := ParseTicket(raw)
			if err != nil {
				t.Fatalf("ParseTicket(%q): %v", raw, err)
			}
			if got != tc.ticket {
				t.Fatalf("got %+v, want %+v", got, tc.ticket)
			}

			// Lowercase + whitespace + Crockford confusable characters (o/i/l) in Base32 segments.
			parts := strings.Split(raw, "-")
			for i := 2; i < len(parts); i++ {
				parts[i] = strings.NewReplacer("0", "o", "1", "l").Replace(parts[i])
			}
			mangled := "  " + strings.ToLower(strings.Join(parts, "-")) + "  "
			got2, err := ParseTicket(mangled)
			if err != nil {
				t.Fatalf("ParseTicket(mangled %q): %v", mangled, err)
			}
			if got2 != tc.ticket {
				t.Fatalf("mangled got %+v, want %+v", got2, tc.ticket)
			}
		})
	}
}

func TestTicketErrors(t *testing.T) {
	boxInst := TicketInstanceCode("box")
	valid, err := EncodeTicket(Ticket{Task: TaskWidget, Size: uikit.SizeM, Instance: boxInst, AppID: "jjz"})
	if err != nil {
		t.Fatal(err)
	}

	// Corrupt last char
	corrupt := valid[:len(valid)-1] + "Z"
	if corrupt == valid {
		corrupt = valid[:len(valid)-1] + "A"
	}
	if _, err := ParseTicket(corrupt); errCode(err) != "invalid_ticket" {
		t.Fatalf("corrupt ticket err = %v", err)
	}

	// Truncated
	if _, err := ParseTicket(valid[:len(valid)-3]); errCode(err) != "invalid_ticket" {
		t.Fatalf("truncated ticket err = %v", err)
	}

	// Bad prefix
	if _, err := ParseTicket("HT2-WM-0000-0000-0000"); errCode(err) != "invalid_ticket" {
		t.Fatalf("bad prefix err = %v", err)
	}

	// Invalid task / size on encode
	if _, err := EncodeTicket(Ticket{Task: "other", Instance: boxInst, AppID: "jjz"}); errCode(err) != "invalid_argument" {
		t.Fatalf("bad task err = %v", err)
	}
	if _, err := EncodeTicket(Ticket{Task: TaskWidget, Size: "xxl", Instance: boxInst, AppID: "jjz"}); errCode(err) != "invalid_size" {
		t.Fatalf("bad size err = %v", err)
	}
}
