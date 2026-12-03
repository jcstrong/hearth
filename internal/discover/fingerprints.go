package discover

import (
	"strings"
	"unicode/utf8"
)

// Match is a fingerprint hit: a display name and an icon library slug.
type Match struct {
	Name, Slug string
}

// fingerprints maps known self-hosted services to display names and icon slugs. Rows are checked in
// order; the image is searched first, then the container name, then the page
// title (so a Plex image wins over a Jellyfin title).
var fingerprints = []struct{ sub, name, slug string }{
	{"immich", "Immich", "immich"},
	{"jellyfin", "Jellyfin", "jellyfin"},
	{"plex", "Plex", "plex"},
	{"emby", "Emby", "emby"},
	{"nextcloud", "Nextcloud", "nextcloud"},
	{"home-assistant", "Home Assistant", "home-assistant"},
	{"homeassistant", "Home Assistant", "home-assistant"},
	{"portainer", "Portainer", "portainer"},
	{"uptime-kuma", "Uptime Kuma", "uptime-kuma"},
	{"qbittorrent", "qBittorrent", "qbittorrent"},
	{"transmission", "Transmission", "transmission"},
	{"syncthing", "Syncthing", "syncthing"},
	{"vaultwarden", "Vaultwarden", "vaultwarden"},
	{"gitea", "Gitea", "gitea"},
	{"grafana", "Grafana", "grafana"},
	{"alist", "AList", "alist"},
	{"navidrome", "Navidrome", "navidrome"},
	{"photoprism", "PhotoPrism", "photoprism"},
	{"filebrowser", "File Browser", "filebrowser"},
	{"pihole", "Pi-hole", "pi-hole"},
	{"adguard", "AdGuard Home", "adguard-home"},
	{"nginx-proxy-manager", "Nginx Proxy Manager", "nginx-proxy-manager"},
	{"homarr", "Homarr", "homarr"},
	{"dockge", "Dockge", "dockge"},
	{"n8n", "n8n", "n8n"},
	{"open-webui", "Open WebUI", "open-webui"},
	{"ollama", "Ollama", "ollama"},
	{"frigate", "Frigate", "frigate"},
	{"paperless", "Paperless-ngx", "paperless-ngx"},
	{"calibre-web", "Calibre-Web", "calibre-web"},
	{"audiobookshelf", "Audiobookshelf", "audiobookshelf"},
	{"cockpit", "Cockpit", "cockpit"},
}

// Fingerprint identifies a known service: the first row whose substring
// appears in the lower-cased (or space-to-hyphen normalized) image or container
// name wins; page titles use stricter exact/prefix matching so custom pages
// that merely mention a product name are not misidentified.
func Fingerprint(image, container, title string) (Match, bool) {
	for _, src := range []string{image, container} {
		if src == "" {
			continue
		}
		low := strings.ToLower(src)
		hyphen := strings.ReplaceAll(low, " ", "-")
		for _, f := range fingerprints {
			if strings.Contains(low, f.sub) || strings.Contains(hyphen, f.sub) {
				return Match{Name: f.name, Slug: f.slug}, true
			}
		}
	}
	if title != "" {
		for _, f := range fingerprints {
			if matchTitle(title, f.sub) {
				return Match{Name: f.name, Slug: f.slug}, true
			}
		}
	}
	return Match{}, false
}

func matchTitle(title, sub string) bool {
	norm := strings.Join(strings.Fields(strings.ToLower(title)), " ")
	if norm == "" {
		return false
	}
	subSpace := strings.ReplaceAll(sub, "-", " ")
	if matchTitlePrefix(norm, sub) || (subSpace != sub && matchTitlePrefix(norm, subSpace)) {
		return true
	}
	if idx := strings.IndexAny(title, "·-–—|:"); idx >= 0 {
		left := title[:idx]
		_, size := utf8.DecodeRuneInString(title[idx:])
		right := strings.Join(strings.Fields(strings.ToLower(title[idx+size:])), " ")
		if right != "" && !IsUsableTitle(left) {
			return matchTitlePrefix(right, sub) || (subSpace != sub && matchTitlePrefix(right, subSpace))
		}
	}
	return false
}

func matchTitlePrefix(norm, kw string) bool {
	if norm == kw {
		return true
	}
	if !strings.HasPrefix(norm, kw) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(norm[len(kw):])
	return strings.ContainsRune(" -–—|:·/(", r)
}
