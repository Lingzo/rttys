# Agent Guidance for rttys

## Project Overview

rttys is the server component of [rtty](https://github.com/zhaojh329/rtty). It provides a web UI and API for remote terminal access.

- **Backend**: Go (module `github.com/zhaojh329/rttys/v5`), Gin framework
- **Frontend**: Vue 3 + Vite in `ui/` subdirectory
- **Build artifact**: Embedded into Go binary via `assets/dist`

## Build Order (Critical)

The UI **must** be built before the Go binary:

```
cd ui && npm install && npm run build && mv dist ../assets
```

Then build the Go binary:
```
./build.sh <os> <arch>   # e.g., ./build.sh linux amd64
```

`build.sh` checks for `assets/dist` and fails if missing.

## Key Commands

```bash
# UI development
cd ui && npm run dev      # Vite dev server on :5173, proxies /groups,/devs,/signin etc. to :5913

# UI production build
cd ui && npm run build

# Go build (requires assets/dist)
./build.sh linux amd64
./build.sh linux arm64
./build.sh windows amd64

# Ubuntu package build (requires fpm: gem install fpm)
./build-deb.sh amd64
./build-deb.sh arm64
```

## Version

Version is defined as `const RttysVersion` in `main.go:22`. Build scripts extract it with:
```sh
VERSION=$(grep 'const RttysVersion' main.go | cut -d'"' -f2 | sed 's/^v//')
```

## Architecture Notes

- Device listener: default `:5912`
- User/web listener: default `:5913`
- The `assets/` directory (containing built UI) is gitignored and created at build time

## CI Workflow

- `build.yml`: Tests builds on push to any branch (linux amd64/arm64, windows amd64)
- `release.yml`: Runs on version tags (`v*`), builds everything including .deb packages
- CI does **not** run lint, typecheck, or tests—only compilation verification

## Go Dependencies

- Uses `go mod` (Go 1.24.4)
- No vendoring
- No golangci-lint or staticcheck in CI

## Frontend Stack

- Vue 3 (Composition API), Element Plus, xterm.js
- Vite with gzip compression plugin
- ESLint flat config (`ui/eslint.config.js`)
- i18n via vue-i18n (configs in `ui/src/i18n/`)
