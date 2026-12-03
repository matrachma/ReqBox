.PHONY: all build web run dev test test-go test-web android linux-arm64 release clean

all: build

build:            ## Build frontend + native binary (./reqbox)
	./build.sh

web:              ## Build only the frontend into internal/webui/dist
	cd web && npm run build

run: build        ## Build and run on :3000
	./reqbox

dev:              ## Run Go API on :3000; run `cd web && npm run dev` for the hot-reloading UI on :5173
	go run ./cmd/reqbox

test: test-go test-web

test-go:
	go vet ./...
	go test ./...

test-web:
	cd web && npm run typecheck && npm test

android:          ## Cross-compile for Termux (android/arm64)
	./build.sh android-arm64

linux-arm64:
	./build.sh linux-arm64

release:          ## All release binaries into ./dist
	./build.sh all

clean:
	rm -rf reqbox dist internal/webui/dist/assets internal/webui/dist/icons internal/webui/dist/*.html internal/webui/dist/*.js internal/webui/dist/*.webmanifest
