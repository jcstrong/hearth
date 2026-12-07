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

	// ---- aliases for existing services ----
	{"pi-hole", "Pi-hole", "pi-hole"},
	{"uptimekuma", "Uptime Kuma", "uptime-kuma"},
	{"openwebui", "Open WebUI", "open-webui"},
	{"calibreweb", "Calibre-Web", "calibre-web"},

	// ---- *arr stack & media management ----
	{"sonarr", "Sonarr", "sonarr"},
	{"radarr", "Radarr", "radarr"},
	{"prowlarr", "Prowlarr", "prowlarr"},
	{"bazarr", "Bazarr", "bazarr"},
	{"lidarr", "Lidarr", "lidarr"},
	{"readarr", "Readarr", "readarr"},
	{"overseerr", "Overseerr", "overseerr"},
	{"jellyseerr", "Jellyseerr", "jellyseerr"},
	{"tautulli", "Tautulli", "tautulli"},
	{"jackett", "Jackett", "jackett"},
	{"autobrr", "autobrr", "autobrr"},
	{"tdarr", "Tdarr", "tdarr"},

	// ---- downloaders ----
	{"deluge", "Deluge", "deluge"},
	{"sabnzbd", "SABnzbd", "sabnzbd"},
	{"nzbget", "NZBGet", "nzbget"},
	{"jdownloader", "JDownloader", "jdownloader"},
	{"rutorrent", "ruTorrent", "rutorrent"},
	{"pyload", "pyLoad", "pyload"},

	// ---- books, comics & media ----
	{"komga", "Komga", "komga"},
	{"kavita", "Kavita", "kavita"},
	{"owncast", "Owncast", "owncast"},
	{"peertube", "PeerTube", "peertube"},

	// ---- files, sync & backup ----
	{"owncloud", "ownCloud", "owncloud"},
	{"seafile", "Seafile", "seafile"},
	{"dufs", "Dufs", "dufs"},
	{"minio", "MinIO", "minio"},
	{"duplicati", "Duplicati", "duplicati"},
	{"kopia", "Kopia", "kopia"},

	// ---- monitoring, logs & dashboards ----
	{"beszel", "Beszel", "beszel"},
	{"dozzle", "Dozzle", "dozzle"},
	{"glances", "Glances", "glances"},
	{"netdata", "Netdata", "netdata"},
	{"prometheus", "Prometheus", "prometheus"},
	{"gatus", "Gatus", "gatus"},
	{"healthchecks", "Healthchecks", "healthchecks"},
	{"heimdall", "Heimdall", "heimdall"},
	{"casaos", "CasaOS", "casaos"},
	{"umbrel", "Umbrel", "umbrel"},

	// ---- virtualization, NAS & routers ----
	{"proxmox", "Proxmox VE", "proxmox"},
	{"truenas", "TrueNAS", "truenas"},
	{"unraid", "Unraid", "unraid"},
	{"openmediavault", "openmediavault", "openmediavault"},
	{"synology", "Synology DSM", "synology"},
	{"openwrt", "OpenWrt", "openwrt"},
	{"opnsense", "OPNsense", "opnsense"},
	{"pfsense", "pfSense", "pfsense"},
	{"unifi", "UniFi", "unifi"},
	{"omada", "Omada", "omada"},

	// ---- notes, knowledge & reading ----
	{"memos", "Memos", "memos"},
	{"bookstack", "BookStack", "bookstack"},
	{"wikijs", "Wiki.js", "wikijs"},
	{"wiki-js", "Wiki.js", "wikijs"},
	{"trilium", "Trilium Notes", "trilium"},
	{"hedgedoc", "HedgeDoc", "hedgedoc"},
	{"freshrss", "FreshRSS", "freshrss"},
	{"miniflux", "Miniflux", "miniflux"},
	{"wallabag", "Wallabag", "wallabag"},
	{"linkding", "linkding", "linkding"},

	// ---- household & finance ----
	{"mealie", "Mealie", "mealie"},
	{"tandoor", "Tandoor Recipes", "tandoor-recipes"},
	{"grocy", "Grocy", "grocy"},
	{"homebox", "Homebox", "homebox"},
	{"firefly-iii", "Firefly III", "firefly-iii"},
	{"fireflyiii", "Firefly III", "firefly-iii"},
	{"actual-budget", "Actual Budget", "actual-budget"},
	{"actualbudget", "Actual Budget", "actual-budget"},
	{"ghostfolio", "Ghostfolio", "ghostfolio"},

	// ---- smart home, automation & AI ----
	{"zigbee2mqtt", "Zigbee2MQTT", "zigbee2mqtt"},
	{"esphome", "ESPHome", "esphome"},
	{"homebridge", "Homebridge", "homebridge"},
	{"openhab", "openHAB", "openhab"},
	{"node-red", "Node-RED", "node-red"},
	{"nodered", "Node-RED", "node-red"},
	{"changedetection", "changedetection.io", "changedetection"},
	{"comfyui", "ComfyUI", "comfyui"},
	{"lobe-chat", "LobeChat", "lobe-chat"},
	{"lobechat", "LobeChat", "lobe-chat"},
	{"flowise", "Flowise", "flowise"},
	{"localai", "LocalAI", "localai"},
	{"local-ai", "LocalAI", "localai"},

	// ---- git, auth, proxy, search, notify & utilities ----
	{"forgejo", "Forgejo", "forgejo"},
	{"gitlab", "GitLab", "gitlab"},
	{"authentik", "Authentik", "authentik"},
	{"authelia", "Authelia", "authelia"},
	{"keycloak", "Keycloak", "keycloak"},
	{"traefik", "Traefik", "traefik"},
	{"searxng", "SearXNG", "searxng"},
	{"gotify", "Gotify", "gotify"},
	{"ntfy", "ntfy", "ntfy"},
	{"it-tools", "IT-Tools", "it-tools"},
	{"excalidraw", "Excalidraw", "excalidraw"},
	{"cyberchef", "CyberChef", "cyberchef"},
	{"privatebin", "PrivateBin", "privatebin"},
	{"vikunja", "Vikunja", "vikunja"},
	{"pgadmin", "pgAdmin", "pgadmin"},
	{"guacamole", "Apache Guacamole", "guacamole"},
	{"pikvm", "PiKVM", "pikvm"},
	{"pocketbase", "PocketBase", "pocketbase"},
	{"metabase", "Metabase", "metabase"},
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
