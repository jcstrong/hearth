package discover

import "testing"

func TestFingerprint(t *testing.T) {
	cases := []struct {
		image, container, title string
		wantName                string
		wantSlug                string
		wantOK                  bool
	}{
		{"ghcr.io/immich-app/immich-server:release", "immich_server", "", "Immich", "immich", true},
		{"pihole/pihole:latest", "pihole", "Pi-hole Admin", "Pi-hole", "pi-hole", true},
		{"", "", "Sign in · Gitea", "Gitea", "gitea", true},
		{"homeassistant/home-assistant:stable", "homeassistant", "", "Home Assistant", "home-assistant", true},
		{"", "", "Home Assistant", "Home Assistant", "home-assistant", true},
		{"", "", "Uptime Kuma", "Uptime Kuma", "uptime-kuma", true},
		{"", "", "OpenClaw Gateway", "", "", false},
		{"", "", "迁移进度 · immich", "", "", false},
		{"", "", "Immich - Login", "Immich", "immich", true},
		{"", "", "cockpit", "Cockpit", "cockpit", true},
		{"plexinc/pms-docker", "x", "Jellyfin", "Plex", "plex", true}, // image wins over title
	}
	for _, tc := range cases {
		m, ok := Fingerprint(tc.image, tc.container, tc.title)
		if ok != tc.wantOK || m.Name != tc.wantName || m.Slug != tc.wantSlug {
			t.Errorf("Fingerprint(%q, %q, %q) = %+v, %v; want %q/%q, %v",
				tc.image, tc.container, tc.title, m, ok, tc.wantName, tc.wantSlug, tc.wantOK)
		}
	}
}

func TestFingerprintTableSize(t *testing.T) {
	if len(fingerprints) != 32 {
		t.Fatalf("fingerprint table has %d rows, want 32", len(fingerprints))
	}
}
