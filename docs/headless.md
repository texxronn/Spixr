# Spixr headless web mode

`spixr --headless` runs the Spixr viewer as a small local HTTP server instead of opening a desktop window. You browse your images in a web browser, using the same keyboard and mouse controls as the desktop app (plus a touch-friendly toolbar), while Spixr keeps its strict read-only behaviour: files are never edited, saved, re-encoded, or deleted.

The server is deliberately thin. It lists only allowed folders, serves the original image bytes on demand, and keeps a little per-tab viewer state in memory. The browser decodes and renders the images, and rotation is in memory per browser session only. No display server, Wayland/X11 session, or GPU is required on the machine running Spixr.

For a short overview see the [Headless web mode](../README.md#headless-web-mode) section of the README; this guide covers configuration, remote access with Caddy or Tailscale, systemd, security, and troubleshooting.

## Quick start

From a terminal on the machine that holds the images:

```sh
spixr --headless ~/Pictures
```

Spixr prints the listening address and a one-time URL:

```
Spixr headless (token mode)
Listening on 127.0.0.1:7749
Open this one-time URL: http://127.0.0.1:7749/#t=<token>
One-time link: the first browser to open it claims it. Restart Spixr for a new link.
```

Open that URL in a browser on the same machine. When you are done, stop Spixr with `Ctrl+C` (or `SIGTERM` from your service manager); it shuts down gracefully.

With no path argument, Spixr starts in the first configured allowed root when `[web] roots` or `--web-root` is non-empty (so `spixr --headless --web-root=.` from a folder serves that folder). With no roots configured, it resolves the startup folder as in desktop mode (`start_dir`, which defaults to `~/Pictures`). Passing an image file opens its containing folder, which becomes the allowed root. See [Allowed roots](#allowed-roots) to serve more folders.

Useful variations:

```sh
spixr --headless --web-port 8080 ~/Pictures
spixr --headless --web-root=.                 # serve and start in the current folder
spixr --headless --web-root ~/Pictures --web-root ~/Downloads
                                               # start in ~/Pictures, allow both folders
spixr --headless --web-root ~/Pictures --web-root ~/Downloads ~/Downloads
                                               # start in ~/Downloads (explicit PATH)
spixr --headless=open ~/Pictures            # no auth; trusted networks only
spixr --headless --config ~/.config/spixr/config.toml ~/Pictures
```

If the folder has no supported images you still get the viewer's empty-state screen; press `o` in the browser to open another allowed folder or `F5` to rescan.

## Token and URL lifecycle (default `token` mode)

Token mode is the default. On every start Spixr generates a fresh random 256-bit token and prints it only in the URL fragment:

```
http://127.0.0.1:7749/#t=<token>
```

- **The fragment never reaches the server or a proxy.** Browsers do not include `#...` fragments in HTTP requests. The page's JavaScript reads the fragment and sends the token once to `POST /api/auth` as a JSON body, then strips it from the address bar with `history.replaceState`.
- **The token is single-use.** The server stores only a SHA-256 hash of the token in memory and consumes it atomically on the first successful exchange. Two simultaneous attempts cannot both succeed. The browser that succeeds receives an `HttpOnly`, `SameSite=Strict` session cookie (`Max-Age=2592000`, 30 days), marked `Secure` when the connection is HTTPS.
- **Only one browser can claim a link.** Any later browser opening the same URL sees "This one-time link is invalid or has already been used. Restart Spixr to generate a new link." To sign in another browser or device, restart Spixr and use the new URL.
- **Everything is in memory.** The token, valid authentication cookies, and viewer sessions vanish on exit or restart. Restarting Spixr invalidates every existing browser cookie as well as the old link.
- **HTTPS detection.** The cookie is marked `Secure` when the request arrives over TLS directly, or when the connection comes from a loopback peer and the proxy sends `X-Forwarded-Proto: https`. Forwarded headers from non-loopback peers are not trusted.
- **No request logging.** Spixr does not log request paths or tokens; startup prints the listen address, the URL, and the mode banner only.

Each browser tab creates its own independent viewer session when it loads the page: a separate current image, order, open folder, and rotation map. Tabs do not interfere with each other. Sessions are refreshed on activity, expire after 30 minutes idle, and at most 16 are kept; creating a new session evicts the least recently used one. Reloading the same tab normally resumes its session while it is still alive.

The page and API enforce a strict Content Security Policy and same-origin rules: `POST` requests to the API must use `Content-Type: application/json`, and an `Origin` header, when present, must match the request host. No CORS headers are sent, so other origins cannot call the API. The server never returns directory listings; it serves only the embedded viewer on `/` and `/assets/*` plus the authenticated JSON/image API.

## Open mode (no authentication)

```sh
spixr --headless=open ~/Pictures
```

or permanently in the config file:

```toml
[web]
mode = "open"
```

Open mode has no token and no cookie. The URL `http://127.0.0.1:7749/` is persistent across restarts and always works. Every start prints a warning:

```
Spixr headless (open mode — no authentication)
Anyone who can reach this URL can view and control the allowed folders. Use Caddy/Tailnet ACLs; do not expose it to the internet.
```

Anyone who can reach the listening socket can browse every allowed folder, open other folders inside the roots, rescan, and otherwise drive the viewer. Open mode is still read-only with respect to your files, but it has no login: restrict it with a loopback bind, a reverse proxy with access controls, or Tailnet ACLs, and never expose it to the public internet. When in doubt, use the default token mode.

## Configuration

Headless mode uses the same configuration file as desktop Spixr (`$XDG_CONFIG_HOME/spixr/config.toml`, or `~/.config/spixr/config.toml`). `spixr --init-config` writes the full commented default file, including the `[web]` table.

### `[web]` reference

```toml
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

| Key | Type | Default | Validation and behaviour | CLI override |
| --- | --- | --- | --- | --- |
| `mode` | string | `"token"` | Exactly `"token"` or `"open"` after trimming surrounding whitespace. Anything else warns and falls back to the default/config value. | `--headless=token`, `--headless=open` (overrides `mode` for this run) |
| `bind` | string | `"127.0.0.1"` | Trimmed, must be non-empty. Accepts an IPv4 or IPv6 literal, or a hostname made of letters, digits, hyphens, and dots without spaces, slashes, brackets, or a port. Values containing `:` are accepted only as a valid IPv6 literal. Invalid values warn and fall back. | `--web-bind ADDR` |
| `port` | integer | `7749` | 1-65535. Out-of-range values warn and fall back. | `--web-port N` |
| `public_url` | string | `""` | Empty, or an `http://`/`https://` URL with a non-empty host and no query or fragment. A trailing `/` is stripped. Invalid values warn and fall back. It changes only the printed startup URL; serve Spixr at the root of a dedicated hostname (no path prefix). | `--web-public-url URL` |
| `roots` | array of strings | unset | List of folders web clients may browse. Empty or whitespace-only entries, and entries containing NUL, are dropped with a warning. `~` and `~/...` are expanded at startup. If unset or empty, only the startup folder is allowed. If a non-empty list has no valid entries left, the fallback is used. | `--web-root DIR` (repeatable; replaces configured roots) |

Configuration file handling is the same as desktop mode: flags override the file, which overrides built-in defaults; unknown keys (including inside `[web]`) warn and are ignored; invalid values warn and fall back to the default (or for a bad CLI override, to the config value if valid). A missing default config file is not an error.

Other config settings that shape the headless viewer:

- **Sorting and filtering:** `sort`, `recursive`, `include_hidden`, and `wrap` control folder scans, initial order, and navigation boundaries.
- **Viewer defaults:** `mode` (normal/random shuffle bag), `fit_upscale`, `resample`, `background`, `show_info`, `prefetch_count`, and `max_image_megapixels` are sent to each browser session or enforced by the server. `t` (ctime cycle), `r` (random), `0`/`1` (Fit / 1:1), and `[`/`]`/`\` rotation work as on the desktop.
- **Desktop-only settings:** `fullscreen_on_start`, `decode_workers`, and `memory_budget_mb` have no effect in headless mode. `max_image_megapixels` is still enforced from the image header on the server before an image is offered to the browser.

CLI details for these flags:

- `--headless` without a value uses the resolved `web.mode` (config or default `token`). `--headless=token` or `--headless=open` sets the mode and overrides `web.mode` for this run. `--headless=false` disables headless mode and starts the desktop viewer, regardless of `web.mode`. Any other value is a usage error.
- `--web-root` is repeatable. The first occurrence replaces any configured `web.roots`; later occurrences append. An omitted flag leaves the config value in effect.
- `--web-bind`, `--web-port`, and `--web-public-url` override the matching `[web]` keys for this run only.

## Allowed roots

The allowed roots are the security boundary for web clients. Images outside them can never be listed, streamed, suggested, or opened through the browser.

- **Default:** the startup folder only. This is the resolved positional argument (or its containing folder for an image file), the resolved `start_dir` when no path and no roots are given, or the first configured root when no path is given but `[web] roots`/`--web-root` is set. No configuration is needed for the common case of serving one folder.
- **Explicit roots:** set `[web] roots = [...]` in the config file, or pass one or more `--web-root DIR` flags. `~` and `~/...` are expanded for the current user. Each root is cleaned, made absolute, and resolved through symlinks (`EvalSymlinks`), and must be an existing directory; duplicates are removed. A missing or non-directory root is a startup error.
- **Startup folder selection:** with no positional path and non-empty roots, Spixr automatically starts in the **first** configured root (so `spixr --headless --web-root=.` serves and starts in the current folder). When a positional `PATH` is given, that path (or an image file's containing folder) must be equal to or inside one of the roots; otherwise Spixr refuses to start with an error such as `startup folder /home/you/Photos is outside web.roots; pass a path inside an allowed root or add it to [web] roots / --web-root`. Put the folder in the roots list or pass a path inside an existing root. With no roots configured, the positional path or `start_dir` is used as both startup folder and the single allowed root.
- **Symlink containment.** Path containment is checked against canonical real paths. A symlink inside an allowed root that points to an image or directory outside the roots is rejected for image requests, folder opening, scanning, completion, and recents. Symlinks that stay inside the roots work normally.
- **Scanning.** Folder scans apply the same containment filter to every entry, so even a recursive scan cannot surface an image whose real path leaves the roots.
- **Opening folders and images.** The browser's `o` prompt mirrors the desktop prompt: it accepts a directory path or image file path, expands `~`, resolves relative paths against the session's current folder, shows friendly validation errors inline, and rejects anything outside the roots with `Outside allowed folders: <path>`.
- **Recents and completion are filtered too.** Up to four recent folders are loaded from `$XDG_STATE_HOME/spixr/recent.json` and shown only if they still exist and are within the allowed roots. Directory completion suggests at most five matching subdirectories inside the roots; symlinked directories are included only when their real target stays inside the roots, and hidden directories appear only when the typed name starts with `.`. Opening a folder from the browser updates the shared recents file (best effort).

## Reverse proxy and private access

The built-in server speaks plain HTTP and is meant to sit behind a TLS-terminating proxy on the same machine, or to be reached directly only over loopback or a private network. Two common setups for remote access are Caddy on a Tailnet hostname and Tailscale Serve.

### Caddy in front of loopback

Keep Spixr bound to loopback (`127.0.0.1:7749`, the default), give it the public URL it should print, and let Caddy terminate HTTPS on a dedicated hostname:

```sh
spixr --headless --web-public-url https://spixr.example-tailnet.ts.net ~/Pictures
```

`/etc/caddy/Caddyfile` (or a user-managed Caddyfile):

```caddyfile
spixr.example-tailnet.ts.net {
    reverse_proxy 127.0.0.1:7749
}
```

- **Dedicated subdomain.** Use a hostname that serves only Spixr (for example `spixr.<tailnet>.ts.net` or `spixr.example.com`), not a path prefix on a shared site. The app assumes it is mounted at `/` and uses absolute `/assets/...` and `/api/...` URLs.
- **HTTPS for a Tailnet name.** `*.ts.net` certificates come from Tailscale (MagicDNS and HTTPS enabled in the tailnet admin console). Either terminate TLS with Tailscale Serve (below), or obtain the certificate files with `tailscale cert spixr.example-tailnet.ts.net` and point Caddy at them:

  ```caddyfile
  spixr.example-tailnet.ts.net {
      tls /path/to/spixr.example-tailnet.ts.net.crt /path/to/spixr.example-tailnet.ts.net.key
      reverse_proxy 127.0.0.1:7749
  }
  ```

  For a regular public domain you control, Caddy can obtain and renew certificates automatically (for example with a DNS challenge). Restrict access with Tailscale ACLs and/or Caddy access controls so the site is not open to the internet.
- **`X-Forwarded-Proto` and loopback trust.** Caddy connects to Spixr from loopback and sets `X-Forwarded-Proto: https`. Spixr trusts that header only from loopback peers, so the auth cookie gets its `Secure` attribute; direct HTTP clients cannot spoof it.
- **Do not cache or rewrite the API.** Let Caddy pass all paths through unchanged. Spixr sets its own `Cache-Control` headers (HTML is `no-store`, images are private with an ETag and support range requests). No CORS is configured, so no extra headers are needed.
- **Websockets are not used.** Only plain HTTP requests are involved.

`--web-public-url` (or `[web] public_url`) only controls the base of the URL printed at startup, so it should be exactly the HTTPS origin users type in the browser, for example `https://spixr.example-tailnet.ts.net`. It must not include a query or fragment; a trailing slash is normalised away.

### Tailscale Serve alternative

If Tailscale is already running on the host, Tailscale Serve can publish a tailnet-only HTTPS endpoint without installing Caddy:

```sh
tailscale serve --bg 7749
```

(or the equivalent `tailscale serve https / http://127.0.0.1:7749`, depending on your Tailscale version). This exposes `https://<machine>.<tailnet>.ts.net/` to devices allowed by your tailnet ACLs and proxies to Spixr on loopback. Add `--web-public-url https://<machine>.<tailnet>.ts.net` when starting Spixr if you want the printed one-time link to use that address. The token fragment still never leaves the browser, and recent Tailscale Serve versions forward `X-Forwarded-Proto: https` so the cookie is marked `Secure`; if yours does not, the app still works but the cookie lacks the `Secure` flag.

## Running as a systemd user service

A commented template is included at [packaging/spixr.service](../packaging/spixr.service). It is a template and is not installed automatically.

```sh
mkdir -p ~/.config/systemd/user
cp packaging/spixr.service ~/.config/systemd/user/spixr.service
$EDITOR ~/.config/systemd/user/spixr.service
systemctl --user daemon-reload
systemctl --user enable --now spixr
```

Edit `ExecStart` to match your binary location, startup folder, and flags. The template starts:

```ini
ExecStart=%h/.local/bin/spixr --headless %h/Pictures
```

where `%h` expands to your home directory. To serve multiple roots, add `--web-root %h/Downloads` and point the startup folder at the first root:

```ini
ExecStart=%h/.local/bin/spixr --headless --web-root %h/Pictures --web-root %h/Downloads %h/Pictures
```

Because the default token mode generates a new one-time URL on every start, read it from the user journal after starting or restarting the service:

```sh
journalctl --user -u spixr -n 30 --no-pager
```

Look for the line beginning `Open this one-time URL:`. The first browser to open it is signed in. To get a fresh link later:

```sh
systemctl --user restart spixr
```

Other useful commands:

```sh
systemctl --user status spixr
journalctl --user -u spixr -f          # follow logs while starting
systemctl --user disable --now spixr
```

By default a user service runs only while you are logged in. To keep it running while logged out, enable lingering once: `loginctl enable-linger "$USER"`. If you want to reach the service from other devices, keep `--web-bind` on loopback and front it with Caddy or Tailscale Serve as described above, or bind explicitly to the Tailscale interface address.

## Security checklist

- **Keep the default loopback bind.** `127.0.0.1:7749` is reachable only from the same machine. Reach it remotely through Caddy or Tailscale Serve rather than binding to `0.0.0.0` unless you understand the exposure.
- **Never expose Spixr directly to the internet.** The built-in server is plain HTTP, single-user, and has no rate limiting, account system, or brute-force protection. In token mode the link is single-use and random, but the HTTP traffic itself is unencrypted; use TLS at a proxy if traffic crosses any network you do not trust.
- **Use token mode by default.** If you need open mode, confine it to loopback or a Tailnet with ACLs that restrict who can reach the port, and remember anyone who can reach it can browse all allowed roots.
- **Restart to rotate access.** Restarting invalidates the old one-time link, all auth cookies, and all viewer sessions. Clearing the browser cookie or restarting also helps if you suspect a link was shared or a browser was left signed in. Tokens and cookies are never written to disk.
- **Limit allowed roots.** Grant only the folders you need. Configured `roots` replace the startup-folder default; with no positional path Spixr starts in the first root, and an explicit path must lie inside the roots. Symlinks leading outside the roots are rejected.
- **Read-only by design.** Spixr never writes to image folders; the only file it writes is the shared recent-folders file (`$XDG_STATE_HOME/spixr/recent.json`), updated when folders are opened. There is no upload, rename, or delete endpoint.
- **Browser hardening.** Responses send `Content-Security-Policy` (`default-src 'self'; script-src 'self'; ...; frame-ancestors 'none'`), `X-Content-Type-Options: nosniff`, and `Referrer-Policy: no-referrer`. The frontend loads no external scripts, fonts, or styles. Mutating API calls require JSON content types and same-origin `Origin` headers, and no CORS headers are emitted.
- **Tailnet ACLs.** If you publish through Tailscale, use ACLs to limit which users and devices can reach the Spixr hostname. Tailscale identity is independent of Spixr's own one-time-token or open-mode auth; both layers apply.
- **Untrusted local users.** Loopback access is shared by all local users on the machine. On a multi-user host, anyone local can connect to the port; in token mode they still need the token, but in open mode loopback is enough. The token is printed to stdout/journal, which is readable by that user and, depending on system configuration, administrators.

## Browser support and limitations

- **Modern browsers.** Use a current evergreen browser with ES modules, `fetch`, Canvas 2D, Pointer Events, `ImageBitmap`, and the Fullscreen API (recent Chrome/Chromium, Firefox, Edge, Safari, iOS/iPadOS Safari). Very old browsers are not supported. No plugins, CDNs, or network downloads are needed; the page works fully offline on a LAN or Tailnet.
- **Same viewer controls.** Keyboard and mouse behaviour matches the desktop app, and `?` opens the shortcuts overlay. A compact on-screen toolbar provides buttons for prev/next, Fit, 1:1, rotate, random, ctime, info, open, fullscreen, and help, and is usable on touch screens.
- **Keyboard differences.** Browser-reserved shortcuts can be intercepted by the browser or OS: `f` toggles fullscreen through the Fullscreen API (use that or the toolbar if `F11` is reserved), `F5` requests a rescan but the browser reload may win depending on focus. There is no `q` quit; stop Spixr with `Ctrl+C` or `systemctl --user stop spixr`. `Esc` closes overlays and exits fullscreen.
- **1:1 and zoom.** The canvas backing store is sized in device pixels (CSS size times `devicePixelRatio`). Actual pixels (`1`) maps one image pixel to one device pixel, which is physically 1:1 at browser zoom 100%; other browser zoom levels rescale the view. Fit (`0`) and pointer-anchored manual zoom up to 16x match the desktop rules, including `fit_upscale`.
- **Touch.** Drag with one finger to pan when zoomed, pinch with two fingers to zoom around the midpoint, double-tap to toggle Fit and 1:1, and use the toolbar for navigation and actions.
- **Images and decoding.** The server validates the header, enforces `max_image_megapixels`, and streams the original file with its content type, `ETag`, and range support. The browser decodes it, so memory and decode time depend on the client device; very large images can be slow or unsupported there. Supported server-side headers: JPEG, PNG, WebP, BMP, TIFF, and GIF. Animated GIFs are displayed according to the browser's decoder and may appear as a still first frame. Transparency shows a subtle checkerboard blended with the configured `background`.
- **Sessions and tabs.** Each tab gets an independent viewer session; sessions expire after 30 minutes idle and at most 16 are kept. The browser keeps its session ID in `sessionStorage`, so a reload of the same tab resumes the session; opening the viewer in a new tab (for example from the address bar after the one-time fragment has been stripped) creates a new session. Auth cookies are shared by tabs in one browser profile.
- **One browser per link.** A token link signs in exactly one browser; use a new link (restart Spixr) to add another browser or device. In open mode any browser can connect while the server runs.
- **Read-only, no persistence.** Rotations, open-folder changes, sort/order toggles, and failed-image state live in the session only. Nothing is uploaded or written back to your images, and restarting the server gives every tab a fresh session.
- **Network scope.** No thumbnails or full images are preloaded by the server; the browser fetches the current image and (when enabled by `prefetch_count`) its immediate neighbours. HTML is served with `Cache-Control: no-store`; images are private-cacheable with ETag revalidation.

## Troubleshooting

**The page says "Authentication required" or "This one-time link is invalid or has already been used".**
The link is single-use and tied to the server's current run. If another browser (or a page reload from an earlier run) already claimed it, or Spixr restarted, request a new link by restarting Spixr and reading the new `Open this one-time URL:` line from the terminal or `journalctl --user -u spixr -n 30 --no-pager`. To add a second browser, restart and claim a fresh link there.

**The cookie is rejected or login loops.**
Make sure you use the exact hostname and scheme printed by the link. Cookies are `SameSite=Strict`, so a link embedded in a page on another origin may not send them as expected; open the URL directly. Behind HTTPS, check that the proxy forwards `X-Forwarded-Proto: https` from loopback so the cookie is marked `Secure` appropriately. Cookies are intentionally not shared across different hostnames or HTTP/HTTPS variations.

**Caddy returns 502 Bad Gateway.**
Caddy could not connect to Spixr. Check that Spixr is running, that the `reverse_proxy` address and port match `Listening on ...` (default `127.0.0.1:7749`), and that the service did not exit. If you bound Spixr to a specific Tailscale IP or another interface, `127.0.0.1` no longer answers; bind to `127.0.0.1` for a local proxy. Test from the host with `curl -i http://127.0.0.1:7749/` (it should return the HTML page).

**Startup fails with "address already in use" or cannot bind.**
Another process (often another Spixr instance or an old service) is using the port. Pick another port with `--web-port N` or `[web] port`, or stop the other process (`ss -ltnp | grep 7749`). Check that the configured `bind` address exists on this machine (for example a Tailscale IP is only present while Tailscale is up).

**Startup fails with "startup folder ... is outside web.roots".**
You passed a positional folder (or an image file) that is not inside any configured root. Either launch Spixr pointing at a folder inside an existing root, add the folder to `[web] roots`/`--web-root`, or omit the positional path so headless mode starts in the first configured root (for example, `spixr --headless --web-root=.` from the folder you want to serve). Remember roots are canonicalised, so use the real path if symlinks are involved.

**The printed URL uses the wrong hostname or port.**
`public_url` (or `--web-public-url`) only affects the printed link base. Set it to the external `https://host` origin users visit behind your proxy, with no query, fragment, or path prefix, for example `--web-public-url https://spixr.example-tailnet.ts.net`. Without it, Spixr prints `http://<bind-or-127.0.0.1>:<port>`. Fragment tokens are tied to that page's origin, so users must open the URL on the proxied hostname.

**IPv6 binding.**
Set `bind = "::1"` (loopback) or `bind = "::"` (all IPv6 interfaces) in `[web]`, or pass `--web-bind ::1`. The printed URL brackets the address, for example `http://[::1]:7749/`. With the unspecified binds `0.0.0.0` or `::`, the printed local URL uses `127.0.0.1`; use `public_url` if users need a different address. Firewalls must allow the port on the protocol you chose, and some systems require a separate IPv6 rule.

**Remote device cannot connect through Tailscale.**
Check that Spixr is bound to loopback and your proxy (Caddy or Tailscale Serve) is listening for the tailnet name: `tailscale status`, `tailscale serve status`, and `curl -I https://<name>.<tailnet>.ts.net/` from another tailnet device. Verify ACLs allow that device to reach the host, that MagicDNS and HTTPS are enabled for `*.ts.net` certificates, and that the local firewall allows the proxy ports. Without a proxy, binding to `127.0.0.1` is not reachable from other machines by design; bind to the Tailscale interface IP or `0.0.0.0` only on a trusted network.

**Images appear broken or take very long to load.**
Check the browser console and the message shown in the viewer. Images that exceed `max_image_megapixels` are rejected with an error such as `image exceeds the N MP limit`; unsupported or corrupt files are skipped or reported as `unsupported image format` / `could not decode image (file may be corrupt)`. Very large images that pass the header check may still be heavy for the browser's decoder. Verify large files are reachable by the service user (permissions) and that you are not hitting a proxy request or response size limit.

**API requests fail with 403 or 415 behind a proxy.**
`POST /api/*` requires `Content-Type: application/json` and, when an `Origin` header is present, an `Origin` host matching the request `Host`. A proxy that strips or rewrites these headers, or serves the app under a different external host than it forwards, can break requests. Disable such rewriting for the dedicated Spixr hostname, or use Caddy's default `reverse_proxy` passthrough.

**Rebuilding the web frontend.**
The compiled HTML/CSS/JS lives in `internal/web/assets/` and is embedded in the binary. After editing anything under `web/src/`, run `make web` (or `./scripts/build-web.sh`), which compiles the TypeScript to `web/dist/` and syncs it into `internal/web/assets/`, then rebuild Spixr with `go build -o spixr ./cmd/spixr` (or `make build`). Rebuilding the frontend requires Node.js and a global `tsc` (TypeScript 6.x) on `PATH`; building the Go binary itself does not require Node. Restart the server and hard-refresh the browser after syncing new assets.

## See also

- [README.md](../README.md) — overview, flags, configuration, keymap, and files Spixr writes.
- `spixr(1)` man page (`docs/spixr.1`) — command-line reference.
- `packaging/spixr.service` — systemd user unit template.
