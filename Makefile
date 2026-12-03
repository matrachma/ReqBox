.PHONY: all build web run dev preview test test-go test-web test-theme check android linux-arm64 release clean

all: build

build:            ## Build frontend + native binary (./reqbox)
	./build.sh

web:              ## Build only the frontend into internal/webui/dist
	cd web && npm run build

run: build        ## Build and run on :3000
	./reqbox

dev:              ## Run Go API on :3000; run `cd web && npm run dev` for the hot-reloading UI on :5173
	go run ./cmd/reqbox

preview: build    ## Run built ./reqbox on 127.0.0.1:3456 with an ephemeral temp DB
	@tmp=$$(mktemp -d); \
	trap 'rm -rf "$$tmp"' EXIT INT TERM; \
	REQBOX_HOST=127.0.0.1 REQBOX_PORT=$${REQBOX_PORT:-3456} REQBOX_DB="$$tmp/reqbox.db" ./reqbox

test: test-go test-web test-theme

test-go:
	go vet ./...
	go test ./...

test-web:
	@[ -d web/node_modules ] || { echo "error: web/node_modules missing. Run 'cd web && npm ci' (or symlink web/node_modules in a worktree)." >&2; exit 1; }
	cd web && npm run typecheck && npm test

test-theme:
	./scripts/check-theme-tokens.sh

check: test build ## Full verification: tests, typecheck, theme-token check, and production build

android:          ## Cross-compile for Termux (android/arm64)
	./build.sh android-arm64

linux-arm64:
	./build.sh linux-arm64

release:          ## All release binaries into ./dist
	./build.sh all

clean:
	rm -rf reqbox dist internal/webui/dist/assets internal/webui/dist/icons internal/webui/dist/*.html internal/webui/dist/*.js internal/webui/dist/*.webmanifest
