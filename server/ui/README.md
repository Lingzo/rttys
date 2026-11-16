# rttys web UI

Vue 3 + Vite frontend for the server in `../`. Components use `<script setup>`,
Element Plus and xterm.js; translations are in `src/i18n/`.

From the repository root:

```sh
npm --prefix server/ui install
npm --prefix server/ui run dev    # Backend API proxied to localhost:5913
npm --prefix server/ui test       # Node test runner
make ui                          # Build and install into server/assets/dist/
```

`npm --prefix server/ui run build` builds into `server/ui/dist/` only. The Go
server embeds `server/assets/`, so use `make ui` / `make server` to install the
output for a server build. Large JS/CSS assets are gzip-compressed and their
uncompressed originals are removed.

The login page and device list offer **简体中文 / English** selectors in the
upper-right corner. The preference is stored as `rttys.language` in localStorage;
without a saved choice, browser language determines the initial language.
Element Plus, the page title and the HTML language follow the global locale.

Device selections, notes and history operations use `(group, device ID)`.
Encode IDs in URL paths and pass the group explicitly for device operations.
For history GET, no group parameter means all authorized groups; `group=` means
ungrouped devices only.

Keep the UI quiet by default: selection actions appear only when devices are
selected; execution/history explanations live in collapsed details. Keep the
non-cancellation warning and destructive-action confirmations visible. Storage
warnings indicate a failed save, not the normal debounce interval. Successful
copy/paste and immediately visible note updates do not need success toasts.

See the root [`README.md`](../../README.md) for workspace commands and
[`server/MIGRATIONS.md`](../MIGRATIONS.md) for upgrade/API compatibility notes.
