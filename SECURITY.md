<p><b>English</b> · <a href="SECURITY.zh-CN.md">简体中文</a></p>

# Security Policy

## Supported Versions

Only the latest official release (Latest Release) receives security fixes. Development commits on `main` and older releases do not receive backported security maintenance.

## Deployment Boundaries (V0.1)

**Hearth V0.1 does not include user authentication or an access password.**

- Run Hearth **only** on loopback (`127.0.0.1`), a fully trusted home/private LAN, or a private Tailscale tailnet.
- **Never expose Hearth's main port or its reverse-proxied app ports directly to the public internet** (including router port forwarding, FRP, Cloudflare Tunnel, or Tailscale Funnel).
- `hearth serve` listens only on `127.0.0.1:7700` by default. When bound to `0.0.0.0:7700` (the default when installed as a service via `install.sh` or `hearth service install`), any device on the same LAN can access Hearth and its hosted apps.
- Without authentication in V0.1, any device that can reach the port has full read/write control over Hearth—including publishing or replacing hosted pages, removing apps, changing settings, reading notification history, and calling the read-only integration proxy. "Trusted LAN" means you trust every device on that network segment.

When installed via `hearth service install`, the generated `systemd --user` unit enables `NoNewPrivileges=yes`, `PrivateTmp=yes`, and `ProtectSystem=strict` sandboxing by default, preventing writes outside Hearth's data directory.

## Cross-Site Request Forgery (CSRF) & Coverage

- **Browser same-origin write protection**: All browser write requests (`POST`, `PUT`, `PATCH`, `DELETE`) must pass both same-origin validation (`Sec-Fetch-Site` is `same-origin` / `none`, or `Origin` matches the target host) and `application/json` content-type checks; otherwise they are rejected (`403` or `415`) to prevent external malicious pages from mutating a LAN Hearth instance through a visitor's browser.
- **Token-authenticated exemptions**: `/bark/*`, `POST /api/notify`, and `POST /api/apps/{id}/widgets/refresh` enforce the app's `notify_key` (Bearer token or path key) and are therefore exempt from browser same-origin checks.
- **Out of scope**: HTTP `Host` headers are not currently pinned, so browser-based DNS rebinding attacks are not mitigated, nor are non-browser clients (such as scripts or `curl` on other hosts on the same LAN) that can connect directly to the listening port.

## Secret Storage & Isolation Boundaries

- **Write-only API boundary**: Third-party integration API keys are stored in a dedicated SQLite table (`app_integration_secrets`) and are never written to logs, layout/change snapshots, or AI Agent prompt context. CLI, REST, MCP, and Web UI interfaces are strictly write-only and only return a masked suffix (`key_hint`). App notification keys (`notify_key`) are similarly masked in logs and the UI.
- **At-rest plaintext note**: "Write-only" describes Hearth's external API boundary. The underlying SQLite database file `<data-dir>/hearth.db` is **not encrypted at rest**: integration secrets, app notification keys, Bark device keys, and Web Push VAPID private keys are stored in plaintext inside that file. The data directory is created with `0700` permissions; any process capable of reading the database file or executing as the same Linux user (including an Agent shell running under that user) can read its contents.

## Release Verification

- Every GitHub Release includes `hearth-linux-amd64.tar.gz`, `hearth-linux-arm64.tar.gz`, and corresponding `.sha256` checksum files. Archives are not currently signed with an independent public key and checksums are hosted alongside the release, so `.sha256` protects against download corruption rather than compromise of the release origin itself.

## Reporting a Vulnerability

If you discover a security vulnerability in Hearth, **please do not open a public GitHub Issue**.

Report it privately through [GitHub Security Advisories](https://github.com/jcstrong/hearth/security/advisories/new) on `jcstrong/hearth`, including:

- A description of the vulnerability and its potential impact
- Reproduction steps or a minimal Proof of Concept (PoC)
- Any suggested fix or mitigation, if available

We will acknowledge your report promptly and coordinate a fix before public disclosure.
