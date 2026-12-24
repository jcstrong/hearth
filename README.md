<div align="center">

<p><b>English</b> · <a href="README.zh-CN.md">简体中文</a></p>

<img src="web/public/icon-512.png" width="112" alt="Hearth" />

# Hearth

**Just vibe. Hearth handles the rest.**

Tell your Agent to grow live widgets, quick previews, and notifications for any Hearth app—and push important alerts straight to your phone, at home or away.<br>
Automatically discovers local ports and Docker self-hosted services, hosts the mini-apps you and AI build, and turns any web page into a Hearth app.

![License](https://img.shields.io/badge/License-Apache--2.0-211F1C) ![Platform](https://img.shields.io/badge/Platform-Linux%20%C2%B7%20Single%20Binary-D9581A) ![Network](https://img.shields.io/badge/Network-LAN%20%2F%20Tailscale-B7791F) ![Agent](https://img.shields.io/badge/Agent-MCP%20%2F%20CLI-2B6CB0)

[Website](https://gethearth.pages.dev/en/) · [Docs](https://gethearth.pages.dev/en/docs/) · [Quick Start](#quick-start)

<img src="docs/images/home-desktop.png" alt="Hearth desktop home screen: built-in System and Containers widgets, Agent-built live widgets for SSL expiry, daily backup checks, and home power usage, plus self-hosted service icons" />

</div>

---

## Just Vibe. Hearth Handles the Rest.

Getting an AI to write a handy tool is easy; the messy part is what happens after: a web page running on a temporary port whose URL you forget in two weeks, and old chat logs you have to dig through just to find its directory, port, and APIs next time you want to tweak it.

Hearth runs persistently on your host and takes over hosting and maintenance:

- **Centralized hosting, zero clutter**: Static pages are hosted directly by Hearth (retaining the last 3 versions). Backend services listen only on `127.0.0.1`, while Hearth assigns a fixed LAN port and proxies traffic (including WebSocket and SSE), placing the app straight onto your home screen. Enable Tailscale to get a remote `https://` address automatically.
- **App profiles instead of chat archaeology**: Every app's description, source directory, systemd unit, and data sources (APIs, CLI commands, local files, or databases) are recorded under **App Settings… › Data Sources & Integrations**. In a brand-new Agent session, the Agent reads that profile and picks up right where you left off.
- **Data management & secret isolation**: Build Hearth apps and widgets backed by **APIs, CLI commands, or local files**. External API keys are stored centrally by Hearth as **write-only** across the UI, CLI, MCP, and REST APIs—never written into page code, logs, or prompts. Pages and widgets fetch data safely through Hearth's same-origin read-only proxy.
- **Bring Your Own Agent (BYOA)**: Hearth bundles no LLM and requires no model API key. It exposes standard MCP / CLI tools so the Coding Agent you already use can publish, document, and iterate on your apps in one sentence.

## More Than Web Apps: All Your Self-Hosted Services in One Place

Over time, an always-on Linux box accumulates Docker containers and home-grown services scattered across bookmarks, port numbers, and memory—and new tools easily collide with existing ports. Hearth brings order to all of it:

- **Read-only discovery, plus any web page as an app**: Scans local listening ports and Docker containers read-only, recognizes hundreds of common self-hosted services with names and icons, and queues them under **Add App › Discovered · Ports / Docker**. Nothing lands on your home screen until you choose it. You or your Agent can also add **any web page** as a Hearth app, complete with widgets, previews, and notifications.
- **Clean port partitioning**: Existing host services, internal static sites (`17800–17899`), LAN proxy ports (`8500–8599`), and Tailscale remote ports (`8443–8499`) are cleanly separated and never collide. Every port allocation is visible in Settings and each app's profile. When Tailscale remote access is enabled, Hearth only manages the `tailscale serve` entries it created and never touches your manual rules.
- **One always-on board across every screen**: Desktop landscape, portrait iPad (shared with desktop vertical), phone portrait, and phone landscape each keep an independent layout. With Light, Dark, and pure-black Night modes plus four restrained color schemes, a phone mounted on a stand as a PWA becomes a clean, distraction-free desk dashboard.

## Beyond Bookmarks: Widgets, Previews, and Notifications

Traditional dashboards only link out. Hearth lets your board show live data—and reach out to you when something needs attention:

- **Live widgets**: Never limited to a fixed list of built-in integrations. Connect an **API**, host **CLI**, or **local file**, right-click to copy the prompt for your Agent, and generate S / M / L / XL live cards (template widgets, sandboxed custom HTML pages, or cropped web embeds). Hearth includes visual guidelines, static lint checks, and headless Chrome rendering checks so widgets stay sharp and never break layout; every change supports undo and automatic snapshot restore.
- **Spacebar quick preview**: Select a card on desktop and press **Space**—or **long-press** on phone/tablet—to open an interactive, scrollable, filterable preview overlay. Browse recent additions in your media library and resume playback, or check recent photos without leaving the board.
- **Unified notification hub**: Scripts, cron checks, and web apps only need one notification target (HTTP API, `hearth notify send`, or a drop-in Bark URL replacement). One alert delivers simultaneously to **Bark (LAN-friendly), PWA Web Push (HTTPS), and the top-right Notification Center**, with retry and local proxy auto-detection. Manage unread alerts, quiet hours (with automatic end-of-quiet digest), per-app mute, and deduplication in one place—and tapping a notification opens the LAN or Tailscale URL that works from where you are.

## Quick Start

**Requirements**: Linux (`amd64` / `arm64`) with `systemd --user`. No root required, and no Go, Node, or Docker needed.

**Option 1: Let your Agent install it (Recommended)**. Send this to your Coding Agent:

> Follow this Skill to install Hearth on my Linux host and connect MCP for me.<br>
> Skill URL: https://gethearth.pages.dev/skill.md

Your Agent detects whether it's running locally or over SSH. If passwordless SSH isn't set up yet, it will only ask you to run a single `ssh-copy-id` command in your own terminal—never your server password.

**Option 2: One-line install**. On your Linux host, run:

```bash
curl -fsSL https://gethearth.pages.dev/install.sh | sh
```

The script downloads the latest release, verifies `sha256`, installs to `~/.local/bin/hearth`, registers a user service, and starts it (listening on `0.0.0.0:7700`, data in `~/.local/share/hearth`).

Open `http://<HOST_IP>:7700` in your browser, then go to **Settings › General › Connect AI Agent** to copy the one-click setup prompt—or follow the [Connect Agent guide](https://gethearth.pages.dev/en/docs/agent.html) to configure MCP manually.

> [!IMPORTANT]
> **Headless SSH-only hosts (no desktop login)**: User services stop shortly after your last SSH session closes unless `linger` is enabled. If the installer notes that `linger` is off, run once:
> ```bash
> sudo loginctl enable-linger $USER
> ```

> [!WARNING]
> **V0.1 has no login or access password**: any device that can reach the port has full control. Use Hearth only on a trusted LAN or private Tailscale tailnet—**never** expose it to the public internet via port forwarding, FRP, Cloudflare Tunnel, or Tailscale Funnel. See [`SECURITY.md`](SECURITY.md).

## Getting Started Guide

### 1. Gather local services and arrange your first board

Click **Add App** on the home screen and adopt services from **Discovered · Ports** or **Discovered · Docker**. Removing an app from the home screen keeps it in Add App so you can restore it anytime; only **Delete App** moves it to **Discovered · Dismissed**.

<img src="docs/images/step1-discover.png" alt="Opening Add App while editing the home screen: Discovered · Ports and Discovered · Docker show recognized icons and names, with existing apps below" />

### 2. Ask your Agent for live widgets and preview pages

Right-click any app › **Copy Prompt for Agent**, add what you want, and send it to your Agent. For example:

> Build an S widget for the Photos app on Hearth showing total photos and additions this week, and place it on the first row.
>
> Build an L widget for my media library listing recently added movies, plus an interactive preview page where I can scroll and click to resume playback.

Once ready, select a widget on desktop and press **Space**—or **long-press** on mobile—to open the preview overlay.

<table><tr>
<td><img src="docs/images/step2-before.png" alt="Before: the media library is a plain icon with Copy Prompt for Agent in its context menu" /></td>
<td><img src="docs/images/step2-after.png" alt="After: the same slot becomes an Agent-built L-sized Recently Added widget" /></td>
</tr></table>

> [!TIP]
> Not happy with an edit? Press `⌘Z` / `Ctrl+Z` to undo. After 10 minutes of inactivity, Hearth also saves an automatic layout snapshot (keeping the last 10) under **Settings › General › Layout Snapshots**.

### 3. Publish your own mini-app

Click **Ask Agent to Create** inside **Add App**, copy the prompt to your Agent, or simply say:

> Build a domain & SSL certificate expiry monitor page, publish it to Hearth, attach an S countdown widget, and notify me 7 days before any certificate expires.

Your Agent publishes the app to Hearth and populates its profile—source path, assigned port, APIs, CLI commands, and local files are all saved under **App Settings… › Data Sources & Integrations**, with API keys stored write-only on the server. When you want to add features later, a fresh Agent session can read that profile directly.

<img src="docs/images/step3-app-settings.png" alt="App Settings · Data Sources & Integrations: Certificate Expiry Monitor records HTTP API, local CLI, and local file sources" />

### 4. Connect notifications and put Hearth on your phone

- **Notification Center & mobile push**: Once an app sends alerts to the Hearth notify API, notifications reach **the home screen Notification Center, Bark (configured in Settings), and PWA Web Push** simultaneously. Quiet hours and per-app mute are managed in the top-right Notification Center.
- **Install as a PWA**: Open your Hearth URL in Safari on iPhone or iPad and tap **Share › Add to Home Screen**. In iPhone landscape, the top bar tucks into a compact side rail—ideal for an always-on desk stand.
- **Remote access**: With **Tailscale** installed on the host, enable it in **Settings › Network & Remote Access** to give Hearth and each published app its own `https://` address.

<img src="docs/images/step4-iphone-landscape.png" alt="iPhone landscape · 8 columns × 4 rows, top bar tucked into the left rail: System, Containers, Certificate Expiry Monitor, and Daily Backup Check widgets" />

<details>
<summary><b>Diagnostics, Upgrading & Uninstalling</b></summary>

**Diagnostics**: Run `~/.local/bin/hearth doctor` to check the systemd service, linger, notification outlets, Tailscale, Docker, port discovery, and more.

**Optional dependencies**: Tailscale (remote HTTPS), Docker (container discovery & status), Bark App (LAN-capable iOS push notifications), and Chrome / Chromium (headless rendering checks when Agents build widgets; if absent, checks complete the next time you open the board in a browser).

**Upgrade**: Re-run the install script; your data is preserved.

**Uninstall**: If remote access was enabled, run `hearth app unexpose <id>` on exposed apps first, then run `~/.local/bin/hearth service uninstall`. Your data directory `~/.local/share/hearth` and binary are kept unless you remove them manually.

</details>

## V0.1 Scope & Security Notes

- No login or access password—intended only for trusted LANs or private Tailscale tailnets.
- Requires Linux `systemd --user`. NAS systems that strip user-level systemd (such as Synology DSM or QNAP QTS) currently need to run `hearth serve` manually.
- External API keys are strictly write-only across all interfaces, though the SQLite database file itself is unencrypted and relies on `0700` directory permissions.

Access passwords, official Docker images, macOS daemon support, and more are planned for V0.2—see [`docs/roadmap.md`](docs/roadmap.md).

## Documentation

- [Online Docs](https://gethearth.pages.dev/en/docs/): Covers installation, home screen layouts, live widgets, app publishing, notifications, and remote access.
- [`skills/hearth/SKILL.en.md`](skills/hearth/SKILL.en.md) ([中文版](skills/hearth/SKILL.md)): The canonical installation, integration, publishing, and widget specification for AI Agents.

## Contributing & License

- See [`CONTRIBUTING.md`](CONTRIBUTING.md) for local build and test instructions; bug reports and feature ideas are welcome via [Issues](https://github.com/jcstrong/hearth/issues).
- Please do **not** report security vulnerabilities in public issues—follow [`SECURITY.md`](SECURITY.md) via GitHub Security Advisories.
- Built-in app icons are sourced from [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons) (Apache-2.0).
- Hearth is open-source under the [Apache-2.0](LICENSE) license.
- Hearth recognizes and participates in the [LINUX DO](https://linux.do) community.
