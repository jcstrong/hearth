# The version is what git describe says at HEAD (a tag, and the commits after
# it), or HEARTH_VERSION when that is set.
VERSION ?= $(if $(HEARTH_VERSION),$(HEARTH_VERSION),$(shell git describe --tags --always --dirty 2>/dev/null || echo dev))
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
PKG     := github.com/jcstrong/hearth
LDFLAGS := -s -w -X $(PKG)/internal/version.Version=$(VERSION) -X $(PKG)/internal/version.Commit=$(COMMIT)

# -trimpath keeps the directories of the machine that builds out of the binary
# and of what it embeds; a published binary must not name them.
GOBUILD := go build -trimpath -ldflags "$(LDFLAGS)"

.PHONY: build build-linux build-linux-amd64 build-linux-arm64 test test-linux run fmt vet clean web web-dev check-web test-web dist-linux dist dist-check

build:
	$(GOBUILD) -o bin/hearth ./cmd/hearth

build-linux:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GOBUILD) -o bin/hearth-linux-amd64 ./cmd/hearth

# The same build under the name its platform has in dist/.
build-linux-amd64: build-linux

# For NAS boxes and mini PCs on arm64. The sqlite driver is pure Go, so this is
# the same build with another GOARCH.
build-linux-arm64:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GOBUILD) -o bin/hearth-linux-arm64 ./cmd/hearth

# Explicit Go roots keep `go list`, `go test`, `go vet` and `gofmt` out of
# web/node_modules/ (some npm transitive packages ship stray .go files).
GOPKGS  := ./cmd/... ./internal/... ./web ./site
GOFILES := cmd internal web/embed.go site/embed.go

test:
	go test $(GOPKGS)

# Cross-compile every package's tests into bin/tests/*.test (linux/amd64) so
# they can run on a machine without Go: ./bin/tests/service.test -test.v
test-linux:
	mkdir -p bin/tests
	@for p in $$(go list $(GOPKGS)); do \
		n=$$(echo $$p | sed 's|$(PKG)/||; s|/|_|g'); \
		GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -o bin/tests/$$n.test $$p || exit 1; \
	done
	@ls bin/tests

run: build
	bin/hearth serve --data-dir $${TMPDIR:-/tmp}/hearth-dev

fmt:
	gofmt -l -w $(GOFILES)

vet:
	go vet $(GOPKGS)

clean:
	rm -rf bin dist web/dist/app

# ---- front end (web/) ----

# Install exactly what the lockfile says, then build into web/dist/app/ (embedded by web/embed.go).
web:
	cd web && npm ci && npm run build

# Vite dev server with hot reload; proxies /api to a local hearth serve (127.0.0.1:7700).
# For a backend-free session run `cd web && npm run dev:mock`.
web-dev:
	cd web && npm run dev

# Every static check of the front end, in the order of batch plan §6.
check-web:
	cd web && npm run typecheck && npm run lint && npm run check:hex && npm run build && npm run build:tests

# Bundle the front-end tests into bin/tests/web.test.mjs; run with `node --test bin/tests/web.test.mjs`.
test-web:
	cd web && npm run build:tests

# Everything OpenClaw needs on a machine with neither Go nor npm: the front end
# is built before the Go binary so that it gets embedded.
dist-linux:
	$(MAKE) web
	$(MAKE) build-linux
	$(MAKE) test-linux
	$(MAKE) test-web

# ---- release (dist/) ----

# One archive per platform, holding the single file `hearth`, with its sha256
# next to it. The names carry no version, so that releases/latest/download/
# <name> always leads to the newest release; which version an archive holds is
# in its binary (hearth version). The front end is built once and embedded in
# both. Before there is a tag (and on a tree with uncommitted changes) the
# version has to be given: make dist VERSION=v0.1.0, or HEARTH_VERSION=v0.1.0.
DIST_PLATFORMS := amd64 arm64
SHA256 := $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo shasum -a 256)
# The archives name root as the owner of the binary, never the account of the
# machine that built it. bsdtar and GNU tar spell that differently.
TAR_VERSION := $(shell tar --version 2>/dev/null)
TAR_OWNER := $(if $(findstring bsdtar,$(TAR_VERSION)),--uid 0 --gid 0 --uname root --gname root,$(if $(findstring GNU tar,$(TAR_VERSION)),--owner=0 --group=0 --numeric-owner))
TAR_NO_MAC := $(if $(filter Darwin,$(shell uname -s)),--no-xattrs --no-mac-metadata)
# Whether the version was given rather than read from git: on the command line,
# in the environment, or in HEARTH_VERSION.
DIST_VERSION_GIVEN := $(if $(HEARTH_VERSION)$(filter-out file undefined,$(origin VERSION)),1)

dist:
	@$(MAKE) --no-print-directory dist-check
	$(MAKE) web
	$(MAKE) $(addprefix build-linux-,$(DIST_PLATFORMS))
	rm -rf dist
	mkdir -p dist
	@set -e; for a in $(DIST_PLATFORMS); do \
		n=hearth-linux-$$a; \
		cp bin/$$n dist/hearth; \
		COPYFILE_DISABLE=1 tar -czf dist/$$n.tar.gz $(TAR_OWNER) $(TAR_NO_MAC) -C dist hearth; \
		rm dist/hearth; \
		(cd dist && $(SHA256) $$n.tar.gz > $$n.tar.gz.sha256); \
	done
	@echo "==> dist: hearth $(VERSION) (commit $(COMMIT))"
	@cat dist/*.sha256

# A release is named by its version, so the version has to mean something: a
# tag on a clean tree, which is what git describe gives, or one that was given.
# Anything else stops here, before anything is built.
dist-check:
	@v='$(VERSION)'; \
	case $$v in *[!A-Za-z0-9._-]*) echo "dist: VERSION may only hold letters, digits, dot, dash and underscore: $$v" >&2; exit 1;; esac; \
	[ -n "$(DIST_VERSION_GIVEN)" ] && exit 0; \
	d=`git describe --tags --dirty 2>/dev/null` || { echo "dist: no tag found here; give the version: make dist VERSION=v0.1.0" >&2; exit 1; }; \
	case $$d in *-dirty) echo "dist: uncommitted changes ($$d); commit them, or give the version: make dist VERSION=v0.1.0" >&2; exit 1;; esac
