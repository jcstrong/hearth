# Security Policy

## Deployment Boundary (V1)

**Hearth V1 does not include user authentication or access passwords.**

- Run Hearth only on `127.0.0.1`, a trusted local area network (LAN), or a private Tailscale tailnet.
- **Never expose Hearth or its proxied app ports directly to the public internet.**
- `hearth serve` defaults to listening on `127.0.0.1:7700`. When binding to `0.0.0.0:7700` (or using `hearth service install`), any device on the same LAN can access Hearth and the apps hosted through it.

## Secret Handling

- External integration API keys are stored locally in the Hearth SQLite database (`app_integration_secrets`), never written to logs, change snapshots, or Agent prompt contexts (only a short `key_hint` is displayed).
- App notification keys are similarly masked in logs and UI output.

## Reporting a Vulnerability

If you discover a security vulnerability in Hearth, **please do not open a public issue**.

Instead, report it privately via [GitHub Security Advisories](https://github.com/jcstrong/hearth/security/advisories/new) on `jcstrong/hearth` with:

- A description of the vulnerability and its impact
- Steps to reproduce or a minimal proof of concept
- Any suggested remediation if available

We will acknowledge receipt and work on a fix before any public disclosure.
