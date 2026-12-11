package service

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/uikit"
)

const (
	// TicketVersion is the prefix of all stateless Hearth task tickets.
	TicketVersion = "HT1"
	// SettingInstanceID is the persisted random instance identifier stored in
	// settings by `hearth serve` on first startup.
	SettingInstanceID = "instance.id"
	// TaskPublish is the task kind for creating and publishing a new web app.
	TaskPublish = "publish"
	// TaskIcon is the task kind for designing and setting an app's icon.
	TaskIcon = "icon"
)

const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var crockfordEncoding = base32.NewEncoding(crockfordAlphabet).WithPadding(base32.NoPadding)

var crockfordNormalizer = strings.NewReplacer(
	"O", "0",
	"I", "1",
	"L", "1",
)

// Ticket represents a decoded stateless Hearth task handle.
type Ticket struct {
	Task     string
	Size     uikit.Size
	Instance string
	AppID    string
}

func crc20Base32(s string) string {
	v := crc32.ChecksumIEEE([]byte(s)) & 0xFFFFF
	buf := [4]byte{
		crockfordAlphabet[(v>>15)&31],
		crockfordAlphabet[(v>>10)&31],
		crockfordAlphabet[(v>>5)&31],
		crockfordAlphabet[v&31],
	}
	return string(buf[:])
}

// TicketInstanceCode derives the 4-char Crockford Base32 instance fingerprint
// from an instance seed (persisted instance.id or hostname fallback).
func TicketInstanceCode(seed string) string {
	seed = strings.TrimSpace(seed)
	if seed == "" {
		seed = "unknown"
	}
	return crc20Base32(seed)
}

// NewInstanceID generates a random instance identifier for settings["instance.id"].
func NewInstanceID() string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]))
}

// IsTicket reports whether s looks like an HT1-... task ticket.
func IsTicket(s string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(s)), TicketVersion+"-")
}

func normalizeCrockford(s string) string {
	return crockfordNormalizer.Replace(strings.ToUpper(strings.TrimSpace(s)))
}

func isValidCrockford4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		if !strings.ContainsRune(crockfordAlphabet, rune(s[i])) {
			return false
		}
	}
	return true
}

// EncodeTicket encodes a Ticket into a checksummed HT1-... string.
func EncodeTicket(t Ticket) (string, error) {
	inst := normalizeCrockford(t.Instance)
	if !isValidCrockford4(inst) {
		return "", herr.New("invalid_ticket", fmt.Sprintf("invalid instance code %q", t.Instance), "instance code must be 4 Crockford Base32 characters")
	}
	var ks string
	switch t.Task {
	case TaskWidget:
		sz := t.Size
		if sz == "" || sz == uikit.SizeIcon {
			sz = uikit.SizeM
		}
		if !sz.Valid() {
			return "", herrNewInvalidSize(sz)
		}
		var sChar byte
		switch sz {
		case uikit.SizeS:
			sChar = 'S'
		case uikit.SizeM:
			sChar = 'M'
		case uikit.SizeL:
			sChar = 'L'
		case uikit.SizeXL:
			sChar = 'X'
		default:
			return "", herrNewInvalidSize(sz)
		}
		ks = "W" + string(sChar)
	case TaskPreview:
		ks = "P0"
	case TaskAdapt:
		ks = "A0"
	case TaskIcon:
		ks = "I0"
	case TaskPublish:
		ks = "N0"
	default:
		return "", herrNewInvalidTask(t.Task)
	}

	var payload string
	if t.Task == TaskPublish {
		payload = TicketVersion + "-" + ks + "-" + inst
	} else {
		if strings.TrimSpace(t.AppID) == "" {
			return "", herr.New("invalid_argument", "app_id is required for non-publish ticket", "pass a non-empty app_id")
		}
		appEnc := crockfordEncoding.EncodeToString([]byte(t.AppID))
		payload = TicketVersion + "-" + ks + "-" + inst + "-" + appEnc
	}
	return payload + "-" + crc20Base32(payload), nil
}

// ParseTicket decodes and verifies an HT1-... task ticket.
func ParseTicket(raw string) (Ticket, error) {
	trimmed := strings.ToUpper(strings.TrimSpace(raw))
	if !strings.HasPrefix(trimmed, TicketVersion+"-") {
		return Ticket{}, herr.New("invalid_ticket", "ticket must start with "+TicketVersion+"-", "copy the complete HT1-... ticket from Hearth")
	}
	parts := strings.Split(trimmed, "-")
	if len(parts) != 4 && len(parts) != 5 {
		return Ticket{}, herr.New("invalid_ticket", "malformed task ticket", "copy the complete HT1-... ticket from Hearth without modifying or truncating it")
	}
	// Normalize Crockford confusable characters only in the Base32 segments
	// (instance, app_id, crc), never in the version prefix or task descriptor (e.g. WL).
	for i := 2; i < len(parts); i++ {
		parts[i] = normalizeCrockford(parts[i])
	}

	crcGot := parts[len(parts)-1]
	payload := strings.Join(parts[:len(parts)-1], "-")
	if crcGot != crc20Base32(payload) {
		return Ticket{}, herr.New("invalid_ticket", "task ticket checksum mismatch", "copy the complete HT1-... ticket from Hearth without modifying or truncating it")
	}

	ks := parts[1]
	if len(ks) != 2 {
		return Ticket{}, herr.New("invalid_ticket", fmt.Sprintf("invalid task descriptor %q", ks), "copy the complete HT1-... ticket from Hearth")
	}
	inst := parts[2]
	if !isValidCrockford4(inst) {
		return Ticket{}, herr.New("invalid_ticket", fmt.Sprintf("invalid instance code %q", inst), "copy the complete HT1-... ticket from Hearth")
	}

	var task string
	var size uikit.Size
	switch ks[0] {
	case 'W':
		task = TaskWidget
		switch ks[1] {
		case 'S':
			size = uikit.SizeS
		case 'M':
			size = uikit.SizeM
		case 'L':
			size = uikit.SizeL
		case 'X':
			size = uikit.SizeXL
		default:
			return Ticket{}, herr.New("invalid_ticket", fmt.Sprintf("invalid widget size code %q", ks), "copy the complete HT1-... ticket from Hearth")
		}
	case 'P':
		if ks[1] != '0' {
			return Ticket{}, herr.New("invalid_ticket", fmt.Sprintf("invalid preview ticket descriptor %q", ks), "copy the complete HT1-... ticket from Hearth")
		}
		task = TaskPreview
	case 'A':
		if ks[1] != '0' {
			return Ticket{}, herr.New("invalid_ticket", fmt.Sprintf("invalid adapt ticket descriptor %q", ks), "copy the complete HT1-... ticket from Hearth")
		}
		task = TaskAdapt
	case 'I':
		if ks[1] != '0' {
			return Ticket{}, herr.New("invalid_ticket", fmt.Sprintf("invalid icon ticket descriptor %q", ks), "copy the complete HT1-... ticket from Hearth")
		}
		task = TaskIcon
	case 'N':
		if ks[1] != '0' {
			return Ticket{}, herr.New("invalid_ticket", fmt.Sprintf("invalid publish ticket descriptor %q", ks), "copy the complete HT1-... ticket from Hearth")
		}
		if len(parts) != 4 {
			return Ticket{}, herr.New("invalid_ticket", "publish ticket must have 4 segments", "copy the complete HT1-... ticket from Hearth")
		}
		return Ticket{Task: TaskPublish, Instance: inst}, nil
	default:
		return Ticket{}, herr.New("invalid_ticket", fmt.Sprintf("unknown task code %q", ks), "copy the complete HT1-... ticket from Hearth")
	}

	if len(parts) != 5 {
		return Ticket{}, herr.New("invalid_ticket", "app task ticket must have 5 segments", "copy the complete HT1-... ticket from Hearth")
	}
	appBytes, err := crockfordEncoding.DecodeString(parts[3])
	if err != nil || len(appBytes) == 0 {
		return Ticket{}, herr.New("invalid_ticket", "invalid app_id encoding in ticket", "copy the complete HT1-... ticket from Hearth")
	}
	return Ticket{
		Task:     task,
		Size:     size,
		Instance: inst,
		AppID:    string(appBytes),
	}, nil
}

// instanceSeed returns the persisted instance.id if available, otherwise falls
// back to the machine hostname without mutating the store.
func (s *UIService) instanceSeed(ctx context.Context) string {
	if s.d.Store != nil {
		if v, ok, err := s.d.Store.Reads().Setting(ctx, SettingInstanceID); err == nil && ok {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				return trimmed
			}
		}
	}
	return s.d.hostname()
}
