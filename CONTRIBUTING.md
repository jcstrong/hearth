<p><b>English</b> · <a href="CONTRIBUTING.zh-CN.md">简体中文</a></p>

# Contributing to Hearth

Thank you for your interest in Hearth! The project is in an early stage—feel free to open an Issue to discuss ideas, report bugs, or submit a Pull Request.

## Prerequisites

- **Go** `1.27+` (pure Go, no CGO required)
- **Node.js** `24+` (only required to build and check the `web/` frontend)

## Local Development & Verification

```bash
# 1. Install frontend dependencies and build (embedded into the Go binary)
make web

# 2. Build and run locally (uses a temporary data dir, listens on 127.0.0.1:7700)
make run

# 3. Run Go tests
make build && make test

# 4. Run frontend static checks, type-checking, lint, build, and test bundle
make check-web

# 5. Run frontend unit tests
node --test bin/tests/web.test.mjs
```

If you only need to work on the frontend UI without running the backend, use Vite mock mode:

```bash
cd web && npm run dev:mock
```

## CI & Releases

When pushed to GitHub, CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) runs `make check-web`, frontend tests, and Go tests on Linux, along with `gofmt`, `make vet`, `install.sh` syntax/dry-run checks, and `linux/arm64` cross-compilation on every push to `main` and every Pull Request.

To cut a release, push a version tag (`v` followed by semver, e.g., `v0.1.0`):

```bash
git tag v0.1.0
git push origin v0.1.0
```

[`.github/workflows/release.yml`](.github/workflows/release.yml) runs the full CI suite first, then `make dist`, creating a GitHub Release with `hearth-linux-amd64.tar.gz`, `hearth-linux-arm64.tar.gz`, and their `.sha256` checksums attached (tags containing `-rc`, `-beta`, or `-alpha` are marked as Pre-release).

## Publishing the Website

`site/` holds the official landing page and online docs. [`.github/workflows/site.yml`](.github/workflows/site.yml) deploys the same snapshot to both Cloudflare Pages (`https://gethearth.pages.dev`) and GitHub Pages (`https://jcstrong.github.io/hearth/`) whenever `site/`, `scripts/install.sh`, `scripts/site-snapshot.sh`, `scripts/site-check.sh`, or `skills/hearth/SKILL.md` changes, and on every Release. The snapshot is built by `scripts/site-snapshot.sh` (including the landing pages, `install.sh`, `skill.md`, and the latest release archives verified against their `.sha256`), and `scripts/site-check.sh` verifies the live deployment afterwards. Before enabling it for the first time on a fork:

1. Under **Settings → Secrets and variables → Actions**, add `CLOUDFLARE_API_TOKEN` (Cloudflare Account API token with `Account / Cloudflare Pages / Edit`) and `CLOUDFLARE_ACCOUNT_ID`.
2. Under **Settings → Pages → Build and deployment → Source**, choose **GitHub Actions**.

To preview the snapshot locally: `sh scripts/site-snapshot.sh /tmp/hearth-site && cd /tmp/hearth-site && npx wrangler pages dev .`.

## Pull Request Guidelines

- Before submitting a PR, make sure `make test`, `make check-web`, and `node --test bin/tests/web.test.mjs` all pass.
- When changing APIs, visual specs, Agent prompts, or the roadmap, update the corresponding files under `docs/` and `skills/hearth/SKILL*.md`.
- Never include real private/public IPs, personal domains, device names, or secrets in test fixtures, docs, or screenshots.
