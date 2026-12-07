package discover

import (
	"testing"

	"github.com/jcstrong/hearth/internal/iconlib"
)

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

		// Docker image & container matches for expanded Homelab services
		{"lscr.io/linuxserver/sonarr:latest", "sonarr", "", "Sonarr", "sonarr", true},
		{"neosmemo/memos:stable", "my_memos_1", "", "Memos", "memos", true},
		{"henrygd/beszel:latest", "beszel-hub", "", "Beszel", "beszel", true},
		{"amir20/dozzle:latest", "dozzle", "", "Dozzle", "dozzle", true},
		{"gotson/komga:latest", "komga", "", "Komga", "komga", true},
		{"ghcr.io/mealie-recipes/mealie:latest", "mealie", "", "Mealie", "mealie", true},
		{"koenkk/zigbee2mqtt:latest", "zigbee2mqtt", "", "Zigbee2MQTT", "zigbee2mqtt", true},
		{"lobehub/lobe-chat:latest", "lobe-chat", "", "LobeChat", "lobe-chat", true},

		// Title matches (including aliases & common web UI titles)
		{"", "", "Proxmox Virtual Environment", "Proxmox VE", "proxmox", true},
		{"", "", "OpenWrt - LuCI", "OpenWrt", "openwrt", true},
		{"", "", "Pi-hole", "Pi-hole", "pi-hole", true},
		{"", "", "Sign in · Forgejo", "Forgejo", "forgejo", true},
		{"", "", "Memos - Login", "Memos", "memos", true},
		{"", "", "Synology DSM", "Synology DSM", "synology", true},
		{"", "", "Kavita", "Kavita", "kavita", true},
		{"", "", "Radarr", "Radarr", "radarr", true},
		{"", "", "Prowlarr", "Prowlarr", "prowlarr", true},

		// Negative / anti-false-positive title cases
		{"", "", "My Blog about Proxmox", "", "", false},
		{"", "", "How to install Memos", "", "", false},
		{"", "", "Guide to Sonarr", "", "", false},
	}
	for _, tc := range cases {
		m, ok := Fingerprint(tc.image, tc.container, tc.title)
		if ok != tc.wantOK || m.Name != tc.wantName || m.Slug != tc.wantSlug {
			t.Errorf("Fingerprint(%q, %q, %q) = %+v, %v; want %q/%q, %v",
				tc.image, tc.container, tc.title, m, ok, tc.wantName, tc.wantSlug, tc.wantOK)
		}
	}
}

func TestFingerprintSlugsExistInIconLib(t *testing.T) {
	if len(fingerprints) == 0 {
		t.Fatal("fingerprint table is empty")
	}
	seenSub := make(map[string]bool, len(fingerprints))
	for i, f := range fingerprints {
		if f.sub == "" || f.name == "" || f.slug == "" {
			t.Errorf("row %d has empty field: %+v", i, f)
		}
		if seenSub[f.sub] {
			t.Errorf("duplicate fingerprint sub %q at row %d", f.sub, i)
		}
		seenSub[f.sub] = true
		if _, _, ok := iconlib.Icon(f.slug); !ok {
			t.Errorf("fingerprint row %d (%s) references missing iconlib slug %q", i, f.name, f.slug)
		}
	}
}
