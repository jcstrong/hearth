# Security Policy

## Supported Versions

Only the latest release receives security fixes. Builds from `main` and older releases are not supported.

## Deployment Boundary (V1)

**Hearth V1 does not include user authentication or access passwords.**

- Run Hearth only on `127.0.0.1`, a trusted local area network (LAN), or a private Tailscale tailnet.
- **Never expose Hearth or its proxied app ports directly to the public internet.**
- `hearth serve` defaults to listening on `127.0.0.1:7700`. When binding to `0.0.0.0:7700` (or using `hearth service install`), any device on the same LAN can access Hearth and the apps hosted through it.
- There is no authentication of any kind: a device that can reach the port has full read and write control of Hearth, including publishing pages it will host, deleting apps, changing settings, reading the notification history, and calling the read-only integration proxy. "Trusted LAN" means you trust every device on it.

When installed with `hearth service install`, the systemd user unit runs with `NoNewPrivileges`, `PrivateTmp` and `ProtectSystem=strict`; the data directory is the only place the service can write.

## Cross-site Requests

- A write (POST, PUT, PATCH, DELETE) from a browser is accepted only when the browser reports it as same-origin (`Sec-Fetch-Site`) or its `Origin` matches the host, and its body is JSON. Anything else is refused (`403`, `415`). This keeps a page on another site from making a visitor's browser write to Hearth.
- Exempt from that check, because they are authenticated by a key: `/bark/*`, `POST /api/notify` and `POST /api/apps/{id}/widgets/refresh`, each with the app's `notify_key` as a Bearer token.
- Not covered: DNS rebinding (Hearth does not check the `Host` header), and any non-browser client that can reach the port.

## Secret Handling

- External integration API keys are stored locally in the Hearth SQLite database (`app_integration_secrets`), never written to logs, change snapshots, or Agent prompt contexts (only a short `key_hint` is displayed).
- App notification keys are similarly masked in logs and UI output.
- "Write-only" describes what Hearth's interfaces (CLI, REST, MCP, web) return. The database file itself is not encrypted: integration keys, app notification keys, Bark device keys and the Web Push private key are stored in plain text in `<data directory>/hearth.db`. Anyone who can read that file, or run `hearth` / `hearth mcp` as the same system user, can read them. The data directory is created with mode `0700`.

## Release Artifacts

- Each release holds `hearth-linux-amd64.tar.gz`, `hearth-linux-arm64.tar.gz` and a `.sha256` file for each. The archives are not signed, and the checksums come from the same release, so they protect against a corrupted download, not against a tampered release.

## Reporting a Vulnerability

If you discover a security vulnerability in Hearth, **please do not open a public issue**.

Instead, report it privately via [GitHub Security Advisories](https://github.com/jcstrong/hearth/security/advisories/new) on `jcstrong/hearth` with:

- A description of the vulnerability and its impact
- Steps to reproduce or a minimal proof of concept
- Any suggested remediation if available

We will acknowledge receipt and work on a fix before any public disclosure.
