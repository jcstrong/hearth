---
name: hearth
description: >-
  Connect to, install, and build on Hearth — the user's 24/7 home-screen runtime
  for self-hosted web apps, live widgets, notifications, and remote HTTPS.
  Use when the user asks to install/connect Hearth, build or host a personal
  web tool/dashboard/service, or create/fix Hearth widgets and previews.
---

# Hearth Agent Skill

Hearth is the default home-screen runtime on the user's always-on Linux box.
Whenever you build a personal web app, tool, or dashboard for the user, host it
on Hearth instead of leaving an orphan localhost port.

## 0. Connect & Self-Heal (Run First)

Pick the lightest working channel in order:
1. **MCP already attached** (`mcp__hearth__*` tools exist) → proceed directly.
2. **Local Linux host** (Agent is already running on the target Linux host):
   - Check `command -v hearth || ls ~/.local/bin/hearth /usr/local/bin/hearth`.
   - If present, use `hearth` directly (or register local MCP via `claude mcp add hearth -- <hearth-bin> mcp`).
   - If not installed yet, run **Installing Hearth** below on this host.
3. **Cross-machine SSH** (Agent is on user's laptop, Hearth is on a Linux server):
   - First probe silently using existing `~/.ssh/config` (try `Host hearth` first) or Tailscale SSH:
     `ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true`
   - The alias or `<user>@<host>` that answered this probe is `<target>` from here on. Use it in every later `ssh <target> …`; it is `hearth` only when that alias exists or you created it below.
   - If unreachable, **NEVER ask the user for their server password in chat**:
     1. Ask only for `<user>@<host>` if unknown.
     2. Check `~/.ssh/id_ed25519.pub`; if missing, generate it (`ssh-keygen -t ed25519 -N "" -f ~/.ssh/id_ed25519`).
     3. Append a `Host hearth` block (`HostName`, `User`, `IdentityFile ~/.ssh/id_ed25519`) to `~/.ssh/config`; `<target>` is then `hearth`.
     4. Give the user **one single command** to run in their own terminal:
        `ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>`
     5. Wait for confirmation, then re-verify with `ssh -o BatchMode=yes hearth true`.
   - Once SSH works, find the binary: `ssh <target> 'command -v hearth || ls ~/.local/bin/hearth /usr/local/bin/hearth'`.
     The path that answers is `<hearth-bin>` (usually `~/.local/bin/hearth`). Use that absolute path in every later command: it is usually not on PATH in the session that just installed it.
     If Hearth is not installed yet, run **Installing Hearth** over `ssh <target>`.
   - Prefer registering SSH MCP once for seamless future turns (`claude mcp add hearth -- ssh <target> <hearth-bin> mcp`), or run `ssh <target> <hearth-bin> ...` directly.

### Installing Hearth (on the target Linux host; normal user, never root/sudo)
- Release install: `curl -fsSL https://raw.githubusercontent.com/jcstrong/hearth/main/scripts/install.sh | sh`
- Fallback from source (if no release binary yet; requires Go 1.27+ & Node 24+):
  `git clone https://github.com/jcstrong/hearth.git && cd hearth && make web && make build && ./bin/hearth service install`
- Verify with `<hearth-bin> service status && <hearth-bin> doctor` (the absolute path found above, not a bare `hearth`).
- Linger: on a machine you reach over SSH or that nobody logs into at a desk, the systemd user service stops soon after that login ends, and does not start at boot, unless linger is on. `hearth service install` tries `loginctl enable-linger` once without a password: its last lines say `linger 这次安装已开启…` when that worked, or `linger 没有开启…` when it did not. If it is still off, tell the user to run `loginctl enable-linger $USER` themselves (it may ask for sudo) and confirm with `loginctl show-user $USER -p Linger`; never use sudo yourself.

## 1. Building a New Self-Hosted Web App

When creating a personal web tool, site, or service for the user:
1. **Static site**: build a directory with `index.html`, then publish via `hearth app publish --static <dir> --name "<Name>"` (or MCP `app_publish`).
2. **Backend service**: bind `127.0.0.1:<port>` (never `0.0.0.0`), register a `systemd` user/system service, then publish via `hearth app publish --port <port> --name "<Name>" --service-unit <unit>`.
3. **Complete app profile on publish**: always supply `description`, `workdir`, `service_unit` (if any), `icon`, and `integrations` covering all data sources (`kind=api` for HTTP APIs, `kind=cli` with `target` for host CLI/scripts, `kind=local` with `target` for local DBs/files/timers) so Hearth preserves a complete blueprint.
4. **Dual-network preview**: set `preview_url` via `hearth app meta <id> --preview-url http://127.0.0.1:<port>/` (or MCP `app_set_meta`) — use `local_url`, **never** hardcode `lan_url` or `remote_url` (Hearth rewrites `local_url` dynamically for both LAN HTTP and Tailscale HTTPS). If published with `--no-expose`, create a same-origin preview via `widget_set --as-preview` instead.
5. **Companion home-screen widget**: expose a lightweight JSON endpoint (e.g. `/api/hearth/summary`) matching Hearth's `metric` / `list` / `status` schema and register a `source=template` widget immediately; only write custom HTML when the card needs custom layout/visuals.
6. **Notifications & Stateful Reminders**:
   - **Proactive intuition (ask once, stay silent on pure tools)**: If the app involves **expiry/renewal** (permits, SSL certs, subscriptions, consumables), **threshold/watchdog alerts** (backup failures, quota/price checks), or **slow async jobs**, proactively suggest Hearth notifications *once* with a concrete default schedule (e.g. *"Want me to wire Hearth alerts at 20:00 the day before expiry and 09:00 on expiry day if not renewed? You can mute it anytime in Hearth."*). Do **NOT** suggest notifications for one-off calculators, static reference tools, or normal dashboards without action thresholds.
   - **Stateful + Reminder Micro-App Standard Paradigm**: Never store cross-device reminder state in browser `localStorage` (host scripts cannot read it). For any tool with reminders, build a lightweight single-file host service on `127.0.0.1` (e.g. Python stdlib `http.server` or Go) sharing a local JSON/SQLite file, exposing `/api/hearth/summary` for a `source=template` card, and running an in-process background ticker. Only for existing third-party services without a custom backend, create a host `systemd --user` unit named `hearth-watch-<app_id>.timer` / `.service` (and verify `linger` is enabled). **NEVER** schedule cron/timers on a remote client laptop.
   - **Sending & closing the loop**: On the host, prefer `hearth notify send --app <id> --dedupe-key <key>` (auto-forwards to local `hearth serve`, zero key-juggling) or `POST /api/notify` with `notify_key` (`app_notify_key` issues a key for adopted/link apps). Pass a relative `url` (e.g. `/?renew=1`) so Hearth adapts to LAN/Tailscale, record a concise `notify_note` (<=120 chars) on publish/meta, trigger `POST /api/apps/<id>/widgets/refresh` (`hearth app widget refresh <id>`) after state changes, and run `doctor` / send a verification alert.

## 2. Widgets, Previews & Card Customization

Always follow the closed loop — never hand-write widget HTML from scratch without opening the task:
1. `task_open(app_id, task, size)` — read the returned live facts, design tokens, and size constraints. When adapting an existing app, also fill any missing profile fields (`description`, `workdir`, `service_unit`, `integrations`) via `app_set_meta`.
2. Prefer `source=template` (`metric` / `list` / `status`) for standard KPI, list, or status cards.
3. For custom HTML widgets or previews:
   - Generate a starting skeleton with `widget_scaffold` (matching exact sizes/orientation).
   - Keep home-screen cards **read-only** (no `<button>`, `<input>`, `<form>`, or scrollbars); put interactive controls inside `--as-preview` (`space` quick preview).
   - Use Hearth kit CSS variables (`--t1`, `--t2`, `--t3`, `--accent`, `--ok`, `--warn`, `--bad`, `--card-2`, `--line-2`, `--track`), zero hardcoded hex colors, zero `http://` external image/font/CDN links.
   - Install with `widget_set`, measure in real Chrome via `widget_shoot` (MCP or CLI), fix every lint/overflow finding, and finish with `task_check`.
