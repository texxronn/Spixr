# Spixr

Spixr is a keyboard-first, strictly read-only image viewer for Linux, written in Go. The same binary runs in two modes:

- **Desktop viewer** — a native [Gio](https://gioui.org) window for Wayland and X11. Point it at a folder, move through images with the arrow keys or mouse wheel, zoom around the pointer, pan, and rotate in memory, without ever touching an image file on disk.
- **Headless web viewer** — `spixr --headless` starts a small local web server and prints a URL. Open it in any browser, including on a phone or another machine on your Tailscale network. The browser UI is embedded in the binary, only allowed folders are served, and images are streamed read-only for the browser to render. It proxies cleanly through Caddy; see [Headless web mode](#headless-web-mode) and [docs/headless.md](docs/headless.md).

## Two ways to run Spixr

| | Desktop window | Headless web server |
| --- | --- | --- |
| **Start with** | `spixr ~/Pictures` | `spixr --headless ~/Pictures` |
| **Runs where** | On your Linux desktop (Wayland or X11) | Anywhere on your network that can reach the server; browser can be local, on a phone, or on another Tailnet device |
| **UI** | Native Gio window, event-driven and GPU-rendered | Embedded HTML/CSS/TypeScript client in your browser, Canvas-rendered |
| **Controls** | Keyboard, mouse wheel, drag, double-click | Same controls in the browser, plus touch gestures and an auto-hiding toolbar |
| **Access** | Local desktop session | One-time token URL by default; `--headless=open` gives a persistent no-auth URL for loopback/Caddy/Tailscale |
| **Display/GPU** | Wayland/X11 display with EGL/OpenGL ES | No display server or GPU needed on the server; the browser does the rendering |
| **Details** | [Keymap](#keymap) · [Viewing](#viewing) | [Headless web mode](#headless-web-mode) · [Headless guide](docs/headless.md) |

```sh
./spixr ~/Pictures                 # desktop window
./spixr --headless ~/Pictures      # web server, one-time URL in the terminal
./spixr --headless=open ~/Pictures # web server, persistent URL, no auth (private networks only)
```

Spixr v1.0 is built around a few firm principles:

- **Keyboard-first, mouse-friendly.** Every action has a key, and `?` shows the full keymap in the window. The mouse wheel browses in Fit mode, zooms around the pointer in zoom modes, dragging pans, and double-clicking toggles Fit/1:1.
- **Strictly read-only.** Spixr never writes to image files or folders. It does not edit, save, or delete images, and in-memory rotation is never written back. Spixr only writes its own optional configuration file (`--init-config`) and a small recent-folders state file (at most four directory paths); see [Files Spixr writes](#files-spixr-writes). Headless mode adds no state files: tokens, cookies, and viewer sessions live in memory only.
- **Low resource use.** Event-driven redraw, only the current image kept at full resolution, a bounded preview cache, and background decoding that prioritises the image you are viewing. In headless mode the server streams the original image bytes and lets the browser decode and render them, so memory use on the server stays small.
- **No library, index, or network by default.** Spixr browses the folder you give it and nothing else: no thumbnail database, no file watcher, and no network listener unless you explicitly start headless web mode. The optional headless server binds to `127.0.0.1` by default and only serves the folders you allow.

## Building

### Requirements

- Go 1.27 or newer (the version declared in `go.mod`).
- A C compiler and `pkg-config` (Gio uses cgo).
- Linux development libraries for Wayland and/or X11, `xkbcommon`, and OpenGL ES/EGL. Gio's own Linux CI, for example, installs Debian/Ubuntu packages such as `libwayland-dev`, `libx11-dev`, `libx11-xcb-dev`, `libxkbcommon-dev`, `libxkbcommon-x11-dev`, `libgles2-mesa-dev`, and `libegl1-mesa-dev`. Package names differ between distributions. If the build fails on missing headers or libraries, check Gio's documentation at [gioui.org](https://gioui.org) for the current dependency list.
- Desktop mode needs a Wayland compositor or X11 server with working EGL/OpenGL ES drivers (Mesa is typical). Headless web mode needs no display server, compositor, or GPU at runtime; the unified binary still links the Gio shared libraries, and building from source still requires the development packages above.

### Build and run

```sh
go build -o spixr ./cmd/spixr
./spixr
```

To install into `GOBIN` (or `GOPATH/bin` when `GOBIN` is unset):

```sh
go install ./cmd/spixr
spixr
```

The version printed by `--version` can be stamped at build time:

```sh
go build -ldflags "-X main.version=1.0.0" -o spixr ./cmd/spixr
go install -ldflags "-X main.version=1.0.0" ./cmd/spixr
```

### Install scripts

For a per-user install into `~/.local` (no root required):

```sh
./scripts/install.sh
```

The script builds a stripped release binary from the current source tree, so Go and the Gio build dependencies above must be available. It installs:

| File | Purpose |
| --- | --- |
| `$PREFIX/bin/spixr` | Executable (mode 0755). |
| `$PREFIX/share/applications/spixr.desktop` | Desktop entry with image MIME types. |
| `$PREFIX/share/icons/hicolor/scalable/apps/spixr.svg` | Application icon. |
| `$PREFIX/share/man/man1/spixr.1` | Manual page. |

Options and environment:

- `--prefix DIR` (or `PREFIX=DIR`, default `$HOME/.local`), `--bindir DIR` (default `$PREFIX/bin`).
- `--no-desktop` skips the desktop entry and icon; `--no-man` skips the manual page.
- `VERSION=...` overrides the version stamped into the binary (by default it is read from `cmd/spixr/main.go`).
- `-h` / `--help` prints script usage.

If `$BINDIR` is not on your `PATH`, the installer prints the line to add. The desktop entry uses `Exec=spixr %f`, so keep `$BINDIR` on `PATH` for launcher integration. The installer refreshes the desktop and icon caches when the usual tools are available.

To remove installed files (configuration and recent-folder state are left untouched):

```sh
./scripts/uninstall.sh [--prefix DIR] [--bindir DIR]
```

A small `Makefile` wraps the common tasks: `make build`, `make web`, `make test`, `make race`, `make vet`, `make install [PREFIX=...]`, `make uninstall [PREFIX=...]`, and `make clean`.

### Web frontend assets

Headless web mode serves a small HTML/CSS/TypeScript frontend that is embedded into the binary from `internal/web/assets`. Prebuilt assets are committed, so a normal `go build ./cmd/spixr` does **not** need Node.js or any network access.

To rebuild the frontend after editing `web/src/`, run:

```sh
make web        # or: ./scripts/build-web.sh
```

This requires Node.js and a global TypeScript compiler (`tsc`, 6.x) on `PATH`. The script compiles `web/src/*.ts` into `web/dist/` and syncs `web/dist/` into `internal/web/assets/`; then rebuild the Go binary as usual.

### Display backend

Spixr uses Gio, which supports both Wayland and X11. Choose the backend with the `SPIXR_BACKEND` environment variable:

| Value | Behaviour |
| --- | --- |
| `auto` (default) | Prefers X11 when a reachable X display is advertised (`DISPLAY`); on a Wayland desktop this is normally XWayland. Otherwise uses native Wayland. |
| `x11` | Force X11. Requires `DISPLAY`. |
| `wayland` | Force native Wayland. Requires `WAYLAND_DISPLAY`. |

`auto` prefers X11 deliberately. Gio's native Wayland backend draws into an integer-scaled buffer that a compositor on a fractional-scaled output (125%, 150%, and so on) downsamples afterwards. That breaks true physical-pixel 1:1 and makes the native-size limit of Fit mode disagree with real display pixels. X11, including XWayland, draws directly in physical display pixels, so `1:1` means one image pixel per real display pixel and Fit behaves consistently under fractional scaling. On integer-scaled displays (100%, 200%, ...), native Wayland is pixel-exact too; set `SPIXR_BACKEND=wayland` if you prefer it. If you force native Wayland on a fractional-scaled output, expect Gio's integer buffer scaling to apply.

### Tests

```sh
go test ./...
go test -race ./...
```

The race-enabled run is slower but worthwhile when changing the background decoding and prefetch pipeline.

## Usage

```
spixr [flags] [file|folder]
```

With no path argument, desktop Spixr opens `start_dir` from the configuration, which defaults to `~/Pictures`. In headless mode with configured `[web] roots` (or `--web-root`), no-path launches start in the first allowed root instead. A leading `~` or `~/...` in a path argument, in `start_dir`, or in web roots is expanded to your home directory.

- **Folder argument:** opens that folder using the configured sort, recursive, and hidden-file settings.
- **File argument:** opens the file's containing folder with that file selected. The file must be a supported image type.
- **Default start directory:** if `~/Pictures` (the exact built-in default) is missing or is not a directory, Spixr prints a warning and falls back to your home directory. Any other missing or unreadable `start_dir` is an error.
- **Missing or unusable path argument:** reported on stderr, exit status 1.

### Flags

Command-line values override the configuration file, which overrides built-in defaults. Flags accept one or two leading dashes, following Go's `flag` package conventions. Boolean flags accept an explicit value, so `--wrap=false`, `--recursive=false`, `--hidden=false`, `--fullscreen=false`, `--fit-upscale=false`, and `--info=false` override the config file just as their positive forms do. `--random=false` selects normal mode and is treated like `--mode normal`. `--headless` also takes an optional value: bare `--headless` uses the configured `[web] mode`, while `--headless=token`, `--headless=open`, and `--headless=false` select a mode or disable headless operation for that run.

| Flag | Config key | Description |
| --- | --- | --- |
| `--config PATH` | — | Read configuration from `PATH` instead of the default location. A missing or invalid file is fatal. Combined with `--init-config`, writes the default file to `PATH`. |
| `--init-config` | — | Write a commented default configuration file to the default location (or to `--config PATH`) and exit. Refuses to overwrite an existing file. |
| `--version` | — | Print `spixr <version>` and exit. |
| `-h`, `--help` | — | Print help and exit. |
| `--mode normal\|random` | `mode` | Start in ordered (`normal`) or shuffle-bag (`random`) mode. |
| `--random` | `mode` | Shorthand for `--mode random`. Combining the two flags with conflicting values is an error. |
| `--sort natural\|name\|modified\|ctime\|ctime-oldest\|size` | `sort` | Folder sort order. `ctime` is newest inode change ("saved") time first; `ctime-oldest` is oldest saved time first. |
| `--recursive` | `recursive` | Include images in subdirectories. |
| `--hidden` | `include_hidden` | Include hidden files and directories (names starting with `.`). |
| `--wrap` | `wrap` | Wrap navigation at the ends of the folder (default true). Use `--wrap=false` to disable. |
| `--fullscreen` | `fullscreen_on_start` | Start in fullscreen. |
| `--fit-upscale` | `fit_upscale` | Allow Fit mode to upscale images smaller than the window. |
| `--info` | `show_info` | Show the info overlay on start. Use `--info=false` to hide it. |
| `--background '#rrggbb'` | `background` | Letterbox background colour; accepts `#rgb` or `#rrggbb`. Quote it in the shell. |
| `--resample auto\|linear\|nearest` | `resample` | Resampling filter; see [Resampling](#resampling). |
| `--prefetch N` | `prefetch_count` | Number of neighbouring images prefetched on each side (0-8). |
| `--workers N` | `decode_workers` | Number of decode workers (1-4). |
| `--memory-mb N` | `memory_budget_mb` | Preview cache budget in MiB (32-4096). |
| `--max-megapixels N` | `max_image_megapixels` | Reject images above this size in megapixels (1-1000). |
| `--headless[=VALUE]` | `[web] mode` (with explicit value) | Run the headless web server instead of a desktop window. Bare `--headless` uses the configured `web.mode` (default `token`). `--headless=token` or `--headless=open` sets the mode and overrides `web.mode` for this run. `--headless=false` disables headless mode. Any other value is a usage error. |
| `--web-bind ADDR` | `[web] bind` | IP address or hostname for the headless HTTP listener (default `127.0.0.1`). |
| `--web-port N` | `[web] port` | Port for the headless HTTP listener (1-65535, default `7749`). |
| `--web-public-url URL` | `[web] public_url` | Public `http`/`https` base URL printed in the startup link when running behind Caddy or Tailscale (optional). |
| `--web-root DIR` | `[web] roots` | Allowed root folder for web clients. Repeatable; the first occurrence replaces any configured `web.roots` and further occurrences add to the list. With no positional `PATH`, headless mode starts in the first allowed root (for example, `spixr --headless --web-root=.` serves the current folder). When omitted, only the startup folder is allowed. |

At most one positional `file|folder` argument is accepted; extra positional arguments are a usage error.

### Examples

```sh
spixr                                    # open ~/Pictures
spixr ~/Photos/2026                      # open a folder
spixr ~/Photos/2026/trip.jpg             # open the folder with trip.jpg selected
spixr --mode random --sort modified      # random order, newest modified files first
spixr --sort ctime ~/Downloads           # newest saved/ctime files first
spixr --sort ctime-oldest ~/Downloads    # oldest saved/ctime files first
spixr --recursive --hidden ~/Pictures    # include subfolders and dot-files
spixr --wrap=false --resample nearest    # stop at folder ends, crisp pixels when zoomed
spixr --background '#000000' --fit-upscale
spixr --config ~/.config/spixr/alt.toml
spixr --init-config                      # write ~/.config/spixr/config.toml
spixr --headless ~/Pictures              # serve ~/Pictures with a one-time URL
spixr --headless=open --web-port 8080 ~/Pictures
spixr --headless --web-root ~/Pictures --web-root ~/Downloads ~/Pictures
```

### Exit status

| Status | Meaning |
| --- | --- |
| `0` | Normal exit, including `--help`, `--version`, and `--init-config`. |
| `1` | Startup, configuration, filesystem, or window error. |
| `2` | Command-line usage error. |

## Headless web mode

`spixr --headless` runs the same viewer as a small local HTTP server instead of opening a Gio window. A browser loads the interface; the server scans the allowed folders, streams the original image bytes, and keeps per-tab viewer state. The browser decodes and renders the images, so the server needs no display server (Wayland/X11), GPU, or image decode workers, and keeps very little in memory. Images are never uploaded, modified, or deleted, and rotation stays in memory per browser session. The full guide, including Caddy and Tailscale examples, systemd setup, and troubleshooting, is in [docs/headless.md](docs/headless.md).

### Quick start (token mode, default)

```sh
spixr --headless ~/Pictures
spixr --headless --web-root=.        # start in the first allowed root (the current folder)
```

Startup prints the listen address and a one-time URL:

```
Spixr headless (token mode)
Listening on 127.0.0.1:7749
Open this one-time URL: http://127.0.0.1:7749/#t=<token>
One-time link: the first browser to open it claims it. Restart Spixr for a new link.
```

- **Token in the URL fragment.** The random 256-bit token is generated at startup and appears only in the URL fragment (`#t=...`). Browsers never send fragments to the server or to a reverse proxy. The page exchanges the token once with `POST /api/auth` for an `HttpOnly`, `SameSite=Strict` session cookie (also marked `Secure` when served over HTTPS, or through a loopback proxy that sends `X-Forwarded-Proto: https`).
- **Single use.** The first browser to open the link consumes the token; other browsers trying the same link are rejected. Restarting Spixr generates a new link and invalidates all previous cookies and viewer sessions, because the token, cookie values, and sessions live in memory only.
- **Independent tabs.** Each browser tab gets its own viewer session (current image, order, rotation, open folder). Up to 16 sessions are kept; idle sessions expire after 30 minutes. A same-tab reload usually resumes its existing session.
- **Stop** with `Ctrl+C` or `SIGTERM`; the server shuts down gracefully.

### Open mode (no authentication)

```sh
spixr --headless=open ~/Pictures
```

Open mode prints a persistent URL (`http://127.0.0.1:7749/`) with no token and no cookie. The server warns clearly at startup: anyone who can reach the URL can view and control the allowed folders. Open mode is intended only for loopback or a private, access-controlled network such as a Tailnet with ACLs, never for the public internet. It is still read-only with respect to images.

### Allowed folders (roots)

- By default, web clients may browse only the **startup folder**: the positional `file|folder` argument (or its containing folder if you pass an image file), `start_dir` when no path and no web roots are given, or the **first allowed root** when no path is given and `[web] roots`/`--web-root` is configured.
- To allow more folders, list them in `[web] roots` in the config file or pass `--web-root DIR` (repeatable; the first occurrence replaces configured roots). `~` and `~/...` are expanded. For example, `spixr --headless --web-root=.` from a folder serves that folder as the first root, and `spixr --headless --web-root ~/Pictures --web-root ~/Downloads` starts in `~/Pictures` with both folders allowed.
- Every root must exist and be a directory. A positional `PATH` must be equal to or inside one of the roots; otherwise Spixr exits with an error before listening (the configured roots are never silently expanded by a positional path). Symlinks are resolved to canonical real paths before the containment check, so a symlink cannot escape an allowed root. Folder opening, completion suggestions, image requests, and recents are all checked against the roots.
- Recent folders (`$XDG_STATE_HOME/spixr/recent.json`) are shared with desktop Spixr; opening a folder from the browser updates them (best effort), and suggestions only show entries inside the allowed roots.

### Bind address, port, and public URL

| Setting | Config key | Flag | Default |
| --- | --- | --- | --- |
| Listen address | `[web] bind` | `--web-bind ADDR` | `127.0.0.1` |
| Port | `[web] port` | `--web-port N` | `7749` |
| Printed public base URL | `[web] public_url` | `--web-public-url URL` | empty (uses local address) |

`bind` accepts an IPv4 or IPv6 literal or a hostname such as `localhost`; use `0.0.0.0` or a Tailscale interface address to listen beyond loopback. `public_url` is optional and must be an `http://` or `https://` base URL with a host and no query or fragment; it only changes the base of the printed startup URL when Spixr sits behind Caddy or Tailscale. The built-in server speaks plain HTTP only; terminate HTTPS in your reverse proxy.

Behind a reverse proxy on the same machine, run Spixr on loopback and point Caddy at it:

```caddyfile
spixr.example-tailnet.ts.net {
    reverse_proxy 127.0.0.1:7749
}
```

```sh
spixr --headless --web-public-url https://spixr.example-tailnet.ts.net ~/Pictures
```

Caddy on loopback is trusted to report `X-Forwarded-Proto: https`, so the auth cookie is marked `Secure`. Tailscale Serve (`tailscale serve https / http://127.0.0.1:7749`) is a lighter alternative. See [docs/headless.md](docs/headless.md) for complete Caddy, Tailscale, systemd, and troubleshooting instructions.

### Browser differences and limits

- **Same viewer, browser controls.** The keyboard and mouse controls match the desktop viewer, and `?` shows the help overlay. The web page also provides a compact touch-friendly toolbar with buttons for the common actions (prev/next, Fit, 1:1, rotate, random, ctime, info, open, fullscreen, help).
- **1:1 and browser zoom.** `1:1` works in canvas device pixels, so it maps one image pixel to one device pixel at browser zoom 100%; other browser zoom levels rescale the canvas. Fit and manual zoom (up to 16x, pointer-anchored) behave as on the desktop.
- **Browser shortcuts.** `f` toggles fullscreen via the browser Fullscreen API; `F11` and `F5` (rescan) can be reserved by the browser or OS and may behave differently. Use the toolbar buttons if a key is intercepted. There is no `q` shortcut: stop the server with `Ctrl+C` or your service manager.
- **Touch.** One-finger drag pans when zoomed, two-finger pinch zooms around the midpoint, and double-tap toggles Fit and 1:1, alongside the on-screen toolbar.
- **Decoding in the browser.** The server checks the image header against `max_image_megapixels` and streams the original file; the browser decodes and draws it. Very large images depend on the browser's decoder and the device's memory, and GIFs may show as a still frame depending on the browser. The server never re-encodes or thumbnails images.
- **Sessions.** One viewer session per browser tab, independent of other tabs; 30-minute idle expiry; at most 16 concurrent sessions (the least recently used is evicted when a new one is created).
- **Read-only.** There are no uploads, edits, renames, or deletes. Rotation and other state are per session and forgotten on restart or session expiry.
- **Which config settings apply.** `[web]` settings and the viewer defaults (sort, recursive, hidden, wrap, mode, fit_upscale, resample, background, show_info, prefetch_count, max_image_megapixels) apply to headless mode. Desktop-only settings such as `fullscreen_on_start`, `decode_workers`, and `memory_budget_mb` have no effect on the headless server.

## Keymap

| Key(s) | Action | Details |
| --- | --- | --- |
| `Left` | Previous image | Retraces history in random mode. |
| `Right`, `Space` | Next image | Draws from the shuffle bag in random mode. |
| `Home` | First image | First in sorted order. In random mode, starts a fresh random cycle at that image. |
| `End` | Last image | Last in sorted order. In random mode, starts a fresh random cycle at that image. |
| `r` | Toggle random order | Shuffle-bag order; keeps the current image. |
| `t` | Cycle ctime (saved-time) order | Configured sort → newest-first `ctime` → oldest-first `ctime-oldest` → configured sort. Keeps the current image, zoom, and rotation. |
| `+`, `=`, keypad `+` | Zoom in | 1.25x steps, centred on the viewport, up to 16x. |
| `-`, keypad `-` | Zoom out | 1.25x steps; see [Zoom and pan](#zoom-and-pan). |
| `0` | Fit to window | Shrinks large images to fit; does not upscale small images unless `fit_upscale` is enabled. |
| `1` | Actual pixels (1:1) | One image pixel per physical display pixel. |
| `h`, `j`, `k`, `l` | Pan | Left, down, up, right while zoomed. |
| `Shift`+arrow keys | Pan | Same directions as `h`, `j`, `k`, `l`. |
| `[` | Rotate 90° counter-clockwise | In memory only. |
| `]` | Rotate 90° clockwise | In memory only. |
| `\` | Rotate 180° | In memory only. |
| `f`, `F11` | Toggle fullscreen | |
| `Esc` | Close overlay or leave fullscreen | Closes an open prompt or help overlay first; otherwise leaves fullscreen. |
| `i` | Toggle info overlay | |
| `?` | Toggle help overlay | `Esc` or `?` closes the overlay; `q` quits Spixr. |
| `o` | Open folder prompt | `Enter` opens the typed path (or the highlighted recent folder when the input is empty), `Esc` cancels, `Backspace` deletes, `Ctrl+U` clears, `Ctrl+V` pastes, `Tab` accepts the highlighted suggestion, `Up`/`Down` move through suggestions. Also accepts an image file path. |
| `F5` | Rescan current directory | Keeps the current image if it still exists. |
| `q` | Quit | |
| Wheel (Fit mode) | Previous / next image | Scroll up/left for previous, down/right for next. |
| Wheel (zoom modes) | Zoom around the pointer | 1.25x per notch; horizontal scroll pans. |
| Primary drag (zoom modes) | Pan the image | Clamped to the image bounds. |
| Double-click | Toggle Fit / 1:1 | Fit switches to 1:1; any zoom mode returns to Fit. |

## Viewing

### Zoom and pan

Moving to another image opens it fitted to the window: zoom resets to Fit and pan resets to the centre. Any rotation you applied to that image earlier in the session is kept.

- **Fit (`0`):** scales the image to the largest size that fits the window. Small images are not upscaled unless `fit_upscale = true`. Fit is recalculated when the window is resized or the image is rotated.
- **Actual pixels (`1`):** true 1:1. Each image pixel maps to one physical display pixel, independent of window size and display scaling.
- **Manual zoom (`+`/`=` and keypad `+`, `-` and keypad `-`):** zooms in 1.25x steps from the current scale, anchored on the viewport centre so the middle of the view stays in place. Maximum zoom is 16x.
- **Zooming out:** manual zoom is bounded below by the smaller of the fit scale and 1:1.
  - With `fit_upscale = false`, one zoom-out step past the fit scale returns to Fit mode and resets the pan. Pressing `-` in Fit does nothing.
  - With `fit_upscale = true`, a small image may be fitted larger than 1:1. Zooming out stops at 1:1 in Manual mode, so manual zoom never goes below actual pixels; it does not snap to the larger Fit size. When Fit itself is at or below 1:1 (a large image), zooming out still lands back in Fit.
- **Pan (`h`, `j`, `k`, `l`, or `Shift`+arrow keys):** moves the image left, down, up, or right while zoomed. Panning is clamped to the image bounds: an image smaller than the viewport cannot be moved, and you cannot drag an edge inward past the viewport edge. Panning does not change the zoom mode. Pan resets when switching between Fit and other modes and when rotating.
- **Leaving zoom (including in fullscreen):** press `0`, or double-click, to return to Fit. In fullscreen, `0` and double-click leave zoom but keep the window fullscreen. `Esc` always leaves fullscreen; it does not reset zoom, so if you were zoomed you can press `0` or double-click afterwards to fit the image. Zooming out with `-` or the mouse wheel until the fit scale also returns to Fit.

### Mouse

Mouse actions follow the current zoom mode and are ignored while the prompt or help overlay is open.

- **Fit mode (regular browsing):** the wheel scrolls through images. Each notch moves exactly one image: down/right for next, up/left for previous, matching the `Right` and `Left` keys. Trackpad scrolling accumulates before triggering a step, and a short cooldown prevents momentum scrolling from racing through a folder.
- **Zoom modes (Actual pixels `1` and Manual zoom):** the vertical wheel zooms in and out in 1.25x steps **around the pointer**, so the spot under the cursor stays in place. Zooming out past the fit scale lands back in Fit, after which the wheel browses images again. Horizontal wheel or two-finger horizontal scrolling pans left/right (on X11, `Shift`+wheel arrives as horizontal scroll).
- **Panning by drag:** press and hold the primary (left) mouse button in a zoom mode and drag to pan. Dragging in Fit mode does nothing.
- **Double-click:** toggles between Fit and 1:1. A double-click in Fit switches to Actual pixels; a double-click in Actual or Manual zoom returns to Fit and the wheel resumes browsing.
- **One notch, one step:** Gio's X11 backend reports both the press and release of wheel buttons as scroll events. Spixr filters the duplicate release half on X11 so one physical wheel notch performs one zoom or navigation step.

### Rotation

- `[` rotates 90° counter-clockwise, `]` rotates 90° clockwise, and `\` rotates 180°. Rotations accumulate to 0, 90, 180, or 270 degrees clockwise.
- **In memory only.** Rotation changes how the decoded image is displayed. Image files are never modified or re-encoded, and rotated pixels are never saved to disk.
- **Remembered per image for the session.** Navigate away and back and the image is still shown with its rotation. Rotations are forgotten when Spixr exits.
- **Dimensions and fit.** At 90° and 270° the effective width and height swap. Fit mode recalculates for the rotated dimensions.
- **1:1 stays 1:1.** Actual-pixels mode remains one image pixel per physical display pixel after rotation.
- **Manual zoom** keeps its zoom level across a rotation where that level is still valid and clamps it into the new valid range for the rotated dimensions. Pan resets to the centre.

### Info and help overlays

- `i` toggles the info overlay for the current image. It starts visible when `show_info = true` or `--info` is given.
- `?` toggles the help overlay listing the keymap and mouse controls. `Esc` or `?` closes it; `q` quits Spixr.

## Random mode

Press `r` (or start with `--mode random` / `--random`) to browse in random order. Random mode uses a shuffle bag with history rather than independent random picks:

- **Every image once per cycle.** The bag holds every image in the folder exactly once, in shuffled order. When the bag is empty, it is refilled with a fresh shuffle that avoids immediately repeating the image just shown (when the folder has more than one image).
- **History and Back.** `Right` draws from the bag once you are at the tip of history. `Left` retraces the images you actually saw, even across cycle boundaries. At the very start of history, with `wrap = true`, `Left` pulls the last remaining image from the current bag, prepends it to history, and makes it current, so pressing `Right` afterwards returns you to where you were. With `wrap = false`, `Left` at the start of history and `Right` at the end of a finished cycle stay put.
- **Toggling keeps the current image.** Turning random mode on starts a fresh bag with the current image as its first item. Turning it off returns to sorted order with the current image selected at its sorted position.
- **Starting points.** Starting in random mode opens a random image first. `Home` and `End` jump to the first or last image in sorted order and start a fresh random cycle from that image while remaining in random mode.
- **Single image.** With only one image in the folder, `Left` and `Right` do nothing.

In normal mode, `Left` and `Right` follow sorted order and wrap around at the ends when `wrap = true`; with `wrap = false` they stop at the first and last image.

## Folders, navigation, and sorting

- **Open prompt (`o`):** type a directory path (or an image file path to open its folder with that file selected). Relative paths resolve against the folder currently open; `~` and absolute paths work as well. Validation errors are shown inside the prompt so you can correct the path. Opening a path builds a fresh sequence for that folder in the current normal or random mode, clears the session's rotation and failure state, and drops cached previews. Opening an empty folder shows the empty-state screen.

  Prompt keys: `Enter` opens the typed path (or, while the input is empty, the highlighted recent folder), `Esc` cancels, `Backspace` deletes the previous character, `Ctrl+U` clears the input, and `Ctrl+V` pastes.
- **Directory-name completion:** as you type a path, the prompt lists up to five matching subdirectories of the directory part you have typed. `Up`/`Down` (or `Shift+Tab`) move the highlight; `Tab` accepts the highlighted completion (filling in the directory name and a trailing `/`), after which the list shows that directory's subdirectories so you can keep descending. Completions work for relative paths, absolute paths, and `~/...`; hidden directories are listed only when the typed name starts with `.`; symlinks to directories are included. Typing `Enter` on a partial directory name does not auto-open the highlight: press `Tab` first, or finish the name. Files are not completed, but a typed image file path still opens normally with `Enter`.
- **Recent folders:** when the prompt input is empty it lists up to four recently opened folders, most recent first, selectable with `Up`/`Down`. `Tab` fills the highlighted path into the input; `Enter` opens it directly. Folders are remembered automatically when Spixr starts on them and whenever the open prompt switches to a new folder; entries that no longer exist are dropped. The list is stored in `$XDG_STATE_HOME/spixr/recent.json` (see [Files Spixr writes](#files-spixr-writes)).
- **Empty folders:** launching on a folder with no supported images opens the viewer with an empty-state message rather than exiting. Press `o` to open another folder or `q` to quit.
- **Rescan (`F5`):** rescans the current directory (including subdirectories when `recursive = true`) with the current settings. New images appear and removed ones disappear. If the current image still exists, it stays selected. If it vanished, normal mode selects the image now at the same sorted position (clamped to the last image if the folder shrank), and random mode selects a random image and starts a fresh cycle.
- **Hidden entries:** files and directories whose names start with `.` are skipped unless `include_hidden = true` or `--hidden` is given.
- **Subdirectories:** with `recursive = true` or `--recursive`, Spixr descends into real subdirectories. Directory symlinks are not followed, which avoids loops. Symlinks to regular image files are included; broken symlinks are skipped.
- **Unreadable directories:** during a recursive scan, unreadable subdirectories are skipped. An unreadable root folder is an error.

### Sorting

| `sort` value | Order |
| --- | --- |
| `natural` | Case-insensitive natural order: runs of digits are compared numerically, so `img2.jpg` comes before `img10.jpg`. Leading zeros, letter case, and finally the full path break ties. |
| `name` | Case-insensitive lexicographic order by file name. |
| `modified` | Newest `mtime` first (when the file content was last written), then natural order by name. |
| `ctime` | Newest inode change time first — typically when the file last landed or changed on disk; then natural order by name. |
| `ctime-oldest` | Oldest inode change time first — inverse of `ctime`; ties still break by natural order. |
| `size` | Largest file first, then natural order by name. |

`ctime` is the Linux inode status-change time. It is bumped when a file is created, written, renamed over, or has metadata changed (for example `chmod`), and unlike `mtime` it is not restored by downloaders that preserve a server's `Last-Modified` timestamp. For downloaded files, newest-first `ctime` therefore usually matches save/download order, while `modified` matches the content's last-write time. Press `t` in the viewer to cycle ctime order without editing the config; see [Switching sort order with `t`](#switching-sort-order-with-t).

### Switching sort order with `t`

`t` cycles through ctime order in the same spirit as `r` toggles random order:

1. **Newest first (`ctime`):** the current folder is ordered by inode change time, newest first. The image you are viewing stays selected, along with its zoom and rotation. This works in both normal and random mode; in random mode a fresh shuffle cycle starts from the current image. Toast: `ctime order on · newest saved first`.
2. **Oldest first (`ctime-oldest`):** pressing `t` again reverses the time direction to oldest first, still on the same image. Ties still use natural filename order, so filenames are not reversed. Toast: `ctime order reversed · oldest saved first`. (`Home` now jumps to the oldest file and `End` to the newest.)
3. **Off:** pressing `t` again returns to the configured `sort` order for the session (`natural` if `sort` itself is `ctime` or `ctime-oldest`), still on the same image. Toast: `ctime order off · …`.

- **Session scope:** the `t` cycle applies to the current session, including `F5` rescans and folders opened from the prompt. The config file is not modified. If `sort = "ctime"` or `sort = "ctime-oldest"` is set in the config (or via `--sort`), Spixr starts in that ctime order; `t` moves to the other ctime direction and then to `natural`.
- **Info overlay:** shows `ctime order (newest saved first)` or `ctime order (oldest saved first)` while either is active.
- **New downloads:** press `F5` to rescan, then `Home` (newest first) or `End` (oldest first) as appropriate.

## Supported formats

| Format | Extensions | Notes |
| --- | --- | --- |
| JPEG | `.jpg`, `.jpeg` | EXIF auto-orientation applied. |
| PNG | `.png` | Transparent areas show a subtle checkerboard blended with the `background` colour. |
| WebP | `.webp` | EXIF auto-orientation applied when an EXIF chunk is present. |
| BMP | `.bmp` | |
| TIFF | `.tif`, `.tiff` | EXIF auto-orientation applied. |
| GIF | `.gif` | First frame only; animations are not played. |

Extensions are matched case-insensitively. For JPEG, TIFF, and WebP, EXIF orientation (1-8) is applied automatically so photos display the right way up.

The pixel cap is checked from the image header before a full decode. Images larger than `max_image_megapixels` are rejected and reported with a message instead of being decoded.

## Configuration

Spixr reads TOML from `$XDG_CONFIG_HOME/spixr/config.toml`, or `~/.config/spixr/config.toml` when `XDG_CONFIG_HOME` is unset or empty.

```sh
spixr --init-config                      # write the default config to the standard location
spixr --init-config --config PATH        # write it to PATH instead
```

`--init-config` creates parent directories, writes the commented default file with mode `0644`, and refuses to overwrite an existing file.

### Precedence and error handling

**Command-line flags > config file > built-in defaults.**

- **Missing default config:** not an error. Built-in defaults are used silently.
- **Broken default config:** if the default config file has TOML syntax or type errors, Spixr prints a warning and starts with built-in defaults.
- **Explicit `--config PATH`:** a missing file or any TOML syntax or type error is fatal (exit status 1).
- **Unknown keys:** Spixr prints a warning, ignores the key, and uses the rest of the file. This includes unknown keys inside `[web]`.
- **Invalid values:** an invalid enum value, invalid colour, out-of-range integer, invalid bind address, invalid `public_url`, or empty `start_dir` in the config file produces a warning and that setting falls back to its built-in default. An invalid command-line value falls back to the value from the config file, or to the built-in default if the config value is invalid too, and warns. Empty or NUL-containing `[web] roots` entries are dropped with a warning; if a non-empty `roots` list (or `--web-root` override) has no valid entries left, the fallback is used.
- **Colours:** `background` accepts `#rgb` or `#rrggbb` in either case and is normalised to lowercase `#rrggbb` (for example `#ABC` becomes `#aabbcc`).
- **Precedence for `[web]` keys:** `--headless=token|open` overrides `[web] mode`; `--web-bind`, `--web-port`, `--web-public-url` override the matching `[web]` keys; `--web-root` occurrences replace `[web] roots`. Bare `--headless` uses the resolved config mode.

### Default file

This is the file written by `spixr --init-config`:

```toml
# Spixr configuration.
#
# Default location: $XDG_CONFIG_HOME/spixr/config.toml
#                   (~/.config/spixr/config.toml when XDG_CONFIG_HOME is unset)
#
# Command-line flags override values in this file.

# Directory opened when Spixr starts without a path argument.
# Supports "~" and "~/..." for the current user's home directory.
start_dir = "~/Pictures"

# Navigation mode: "normal" or "random".
mode = "normal"

# Sort order: "natural", "name", "modified", "ctime", "ctime-oldest", or "size".
sort = "natural"

# Include images in subdirectories.
recursive = false

# Include hidden files and directories (names starting with a dot).
include_hidden = false

# Wrap around at the start and end of the folder.
wrap = true

# Start the viewer in fullscreen mode.
fullscreen_on_start = false

# Allow fit mode to upscale images smaller than the window.
fit_upscale = false

# Letterbox background colour as "#rgb" or "#rrggbb".
background = "#12141a"

# Resampling filter: "auto", "linear", or "nearest".
resample = "auto"

# Show the image info overlay on start.
show_info = false

# Number of neighbouring images to prefetch on each side (0-8).
prefetch_count = 1

# Number of image decode workers (1-4).
decode_workers = 1

# Preview cache memory budget in MiB (32-4096).
memory_budget_mb = 64

# Maximum image size in megapixels (1-1000); larger images are skipped.
max_image_megapixels = 80

# Headless web mode (spixr --headless). See docs/headless.md.
[web]
# Authentication: "token" (one-time URL) or "open" (persistent URL, no auth).
mode = "token"
# Interface/IP and port for the built-in HTTP server.
bind = "127.0.0.1"
port = 7749
# Public base URL printed when running behind Caddy/Tailscale (optional).
public_url = ""
# Folders web clients may browse; empty means only the startup folder.
# Supports "~" and "~/...".
# roots = ["~/Pictures", "~/Downloads"]
```

### Key settings

| Key | Default | Allowed values | Notes |
| --- | --- | --- | --- |
| `start_dir` | `"~/Pictures"` | Non-empty path | `~` and `~/...` expand to your home directory. The missing-default fallback to home applies only when this is left at the exact default. |
| `mode` | `"normal"` | `"normal"`, `"random"` | Initial navigation mode. |
| `sort` | `"natural"` | `"natural"`, `"name"`, `"modified"`, `"ctime"`, `"ctime-oldest"`, `"size"` | See [Sorting](#sorting). `t` in the viewer cycles newest ctime → oldest ctime → configured sort. |
| `recursive` | `false` | `true`, `false` | Scan subdirectories. |
| `include_hidden` | `false` | `true`, `false` | Include dot-files and dot-directories. |
| `wrap` | `true` | `true`, `false` | Wrap `Left`/`Right` at folder ends; also controls Back at the start of random history. |
| `fullscreen_on_start` | `false` | `true`, `false` | Start fullscreen. |
| `fit_upscale` | `false` | `true`, `false` | Let Fit upscale small images; keeps manual zoom at or above 1:1 when Fit is larger than 1:1. |
| `background` | `"#12141a"` | `#rgb` or `#rrggbb` | Letterbox colour around the image; normalised to lowercase `#rrggbb`. |
| `resample` | `"auto"` | `"auto"`, `"linear"`, `"nearest"` | See [Resampling](#resampling). |
| `show_info` | `false` | `true`, `false` | Show the info overlay on start. |
| `prefetch_count` | `1` | 0-8 | Neighbouring images to prefetch on each side (one previous and one next when set to 1; 0 disables prefetching). |
| `decode_workers` | `1` | 1-4 | Number of background decode workers. |
| `memory_budget_mb` | `64` | 32-4096 | Budget for the preview cache only. The current full-resolution image is not part of this cache; it is bounded by `max_image_megapixels`. |
| `max_image_megapixels` | `80` | 1-1000 | Images above this pixel limit are rejected before full decoding. |
| `[web] mode` | `"token"` | `"token"`, `"open"` | Headless authentication mode. `token` issues a single-use one-time URL; `open` is persistent and unauthenticated (trusted networks only). See [Headless web mode](#headless-web-mode). |
| `[web] bind` | `"127.0.0.1"` | IP literal or hostname | Interface the headless HTTP server listens on. `0.0.0.0` listens on all IPv4 interfaces; IPv6 literals are accepted. |
| `[web] port` | `7749` | 1-65535 | Port for the headless HTTP server. |
| `[web] public_url` | `""` | Empty, or `http(s)://host[:port]` | Base URL printed in the startup link when running behind Caddy/Tailscale. Normalised without a trailing `/`; must have a host and no query or fragment. Use a dedicated hostname at the root path. |
| `[web] roots` | unset (startup folder only) | Array of non-empty directory paths | Extra folders web clients may browse. Supports `~` and `~/...`. When unset or empty, only the startup folder is allowed. When non-empty and no `PATH` argument is given, headless mode starts in the first root; an explicit `PATH` must lie inside the roots. |

### Resampling

- `auto`: uses nearest-neighbour once zoomed to at least 2x native (two or more physical display pixels per image pixel), keeping pixel art crisp when magnified, and linear filtering at lower scales (Fit, 1:1, and moderate zoom).
- `linear`: always uses linear filtering.
- `nearest`: always uses nearest-neighbour sampling.

## Files Spixr writes

Spixr is strictly read-only with respect to images. The only files it writes are its own small state files:

| File | When | Contents |
| --- | --- | --- |
| `$XDG_CONFIG_HOME/spixr/config.toml` (or `~/.config/spixr/config.toml`) | Only when you run `spixr --init-config` (or install a custom config yourself). | Commented default configuration. Spixr reads the file at startup but never rewrites it. |
| `$XDG_STATE_HOME/spixr/recent.json` (or `~/.local/state/spixr/recent.json`) | Automatically at startup and when the open prompt switches to a new folder; in headless mode at server startup and when a web client opens a folder. | JSON array of at most four existing directory paths, most recent first. Written atomically with mode 0644. Delete it at any time to clear recent folders. |

Missing or corrupt recent-folder state is ignored. Unwritable state locations never prevent viewing images. `scripts/uninstall.sh` removes only installed program files and leaves both files untouched. Image files are never written, renamed, or deleted.

Headless web mode creates no additional files: the one-time token, authentication cookies, and viewer sessions exist only in server memory and are discarded on exit or restart. The recent-folders file is the only state shared between desktop and headless runs.

## Resource model

Spixr is designed to stay small and responsive on large folders and large images:

- **Event-driven redraw.** The window redraws in response to input, resizes, and completed decodes. There is no continuous render loop while the viewer is idle.
- **Full resolution only for the current image.** Only the image on screen is kept at full resolution. Neighbours are decoded in the background and reduced to previews immediately, so their full-resolution buffers are not retained. The current image's memory use is bounded by `max_image_megapixels`, which is checked from the image header before decoding.
- **Screen-sized previews for neighbours.** Up to `prefetch_count` images on each side are decoded in the background into reduced-size previews and kept in a bounded LRU cache sized by `memory_budget_mb`. A preview appears immediately on navigation while the full-resolution decode finishes.
- **Worker pool with cancellation.** Decoding runs on `decode_workers` background workers. The current image always takes priority over prefetches, and when you move to another image, pending work and results for the previous image are discarded. A decode already in progress cannot be interrupted mid-flight, but its result is dropped if it is no longer wanted.
- **Nothing persistent beyond small state files.** No disk thumbnail cache, no index or database, no filesystem watcher, and no network listener unless headless web mode is started explicitly. Persistent state is limited to the optional configuration file and the recent-folders list (at most four paths); see [Files Spixr writes](#files-spixr-writes).
- **Headless mode stays light.** The web server keeps no decoded images in memory: it streams original file bytes on demand and lets each browser decode and render them. Only small per-tab session state (up to 16 tabs, 30-minute idle expiry) and allowed-root metadata live on the server.

## Project layout

| Path | Purpose |
| --- | --- |
| `cmd/spixr/` | Program entry point: flags, configuration loading, display backend selection, start-directory resolution, `--init-config`. |
| `internal/cli/` | Command-line flag parsing and usage text. |
| `internal/config/` | Defaults, TOML loading, validation, override merging, default config generation. |
| `internal/scan/` | Folder scanning, extension filtering, hidden and symlink rules, sorting. |
| `internal/sequence/` | Ordered and random (shuffle-bag with history) navigation state. |
| `internal/view/` | Pure zoom, pan, and rotation state machine. |
| `internal/imaging/` | Decoding, EXIF auto-orientation, preview downscaling, transparency detection. |
| `internal/loader/` | Background decode and prefetch workers with a bounded preview LRU cache. |
| `internal/recent/` | XDG recent-folders state file (load, add, atomic save, max 4). |
| `internal/ui/` | Gio window, keyboard/mouse input, rendering, overlays, open prompt, completion, and recent folders. |
| `internal/web/` | Headless web server: auth, per-tab sessions, allowed roots, HTTP API, and embedded frontend assets (`internal/web/assets/`). |
| `web/` | Frontend sources (`web/src/` TypeScript and CSS) and compiled output (`web/dist/`). |
| `scripts/` | `install.sh` and `uninstall.sh` for per-user installation of the binary, desktop entry, icon, and man page; `build-web.sh` builds and syncs the frontend assets. |
| `packaging/` | Freedesktop desktop entry (`spixr.desktop`) and systemd user unit template for headless mode (`spixr.service`). |
| `assets/` | Application icon (`spixr.svg`). |
| `docs/` | Manual page (`spixr.1`) and headless web mode guide (`headless.md`). |
| `ROADMAP.md` | Planned feature requests (Browse mode, Wayland native mode) with design notes and TODO checklists. |
| `Makefile` | Convenience targets: `build`, `web`, `test`, `race`, `vet`, `install`, `uninstall`, `clean`. |

## Roadmap and non-goals

### Planned feature requests

Detailed requirements, design notes, and TODO checklists live in [ROADMAP.md](ROADMAP.md):

- **Browse mode** — keyboard-first grid/thumbnail browser for desktop and headless web, with a bounded memory-only thumbnail cache, virtualised rendering, and the same sort/random/ctime order semantics.
- **Wayland native mode** — native Wayland by default with true physical-pixel 1:1 and Fit support under fractional scaling (125%, 150%, …), removing the XWayland preference while keeping X11 as fallback.

### v1 non-goals

Spixr 1.0 is deliberately narrow. The following are out of scope for v1:

- A grid or thumbnail browser (planned — see [ROADMAP.md](ROADMAP.md))
- Slideshows or autoplay
- Editing, saving, or deleting images (including delete-to-trash)
- Image formats beyond JPEG, PNG, WebP, BMP, TIFF, and GIF
- A persistent library, index, disk thumbnail cache, or database
- Plugins, and remote editing, uploads, or multi-user accounts in headless web mode

These are possible directions for later releases, not commitments. In-memory-only rotation is a permanent design rule: Spixr does not write to image files.

## License

Spixr is released under the MIT License. Copyright (c) 2026 Spixr contributors. See [LICENSE](LICENSE) for the full license text.
