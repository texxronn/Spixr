# Spixr Roadmap & Feature Requests

Planned work and feature requests beyond v1.0. Nothing here is a commitment to a release date; checkboxes are implementation TODOs. In-memory-only rotation remains a permanent design rule: no feature may write to image files.

---

## 1. Browse mode (grid / thumbnail browser)

**Status:** requested, planned  
**Priority:** high — the main missing viewing mode  
**Scope:** desktop Gio viewer and headless web viewer, sharing the same navigation/order semantics

### Goal

A fast, keyboard-first thumbnail grid for scanning a folder visually, without turning Spixr into a photo library. It complements the single-image viewer and preserves the low-resource, strictly read-only, no-database design.

### User experience

- **Toggle:** `g` switches between the single-image viewer and Browse mode. `Enter` or double-click opens the selected image in the viewer; `Esc` returns from viewer to Browse with the current image selected. The grid opens at the current image.
- **Grid layout:** responsive columns based on window width and a minimum cell size (configurable later if needed). Each cell shows an aspect-preserving thumbnail, a subtle filename caption or on-demand label, and a clear selection highlight. Current image and selected cell are distinguishable after returning from the viewer.
- **Keyboard navigation:** arrow keys move by cell; `Home`/`End` first/last; `PageUp`/`PageDown` move by visible rows; typing or a dedicated key can later jump to a filename. Wrap follows the existing `wrap` setting. Mouse wheel scrolls; click selects; double-click opens; touch swipe scrolls, tap selects, double-tap opens.
- **Same order and modes as the viewer:** natural/name/modified/ctime/ctime-oldest/size, `r` random shuffle-bag, `t` ctime cycle, `Home`/`End` semantics, `F5` rescan, and `o` open-folder prompt with recents and completion. Opening or reordering resets the grid viewport consistently while preserving the current image where possible.
- **Status/overlays:** grid info shows selected `name · index / count` and active order (`random` or sort label); tooltip/info HUD shows dimensions, size, mtime/ctime and rotation if available. Corrupt or oversized images remain listed with a visible “unavailable” placeholder rather than disappearing silently.
- **No new destructive actions:** no delete, move, rename, edit, tagging, rating, or upload in Browse mode.

### Thumbnail pipeline (low-resource rules)

- **Memory-only, bounded cache:** thumbnail cache has a configurable MiB budget (reuse `memory_budget_mb` or add `thumbnail_cache_mb`), no disk cache, no index, no persistent database.
- **Virtualised rendering:** only visible cells plus roughly one screen ahead are requested and painted. Off-screen requests are cancelled; stale results are discarded.
- **Bounded workers:** reuse/extend the existing decode worker pool with lower priority than the current viewer image. Header checks enforce `max_image_megapixels` before decode. Corrupt/short files fail per cell.
- **Thumbnail size:** target ~256–320 CSS px equivalent (plus DPR) with letterboxing; use fast downscale from the smallest adequate decode. Keep the original bytes/full-resolution pipeline for opened images; thumbnails must never require keeping full-resolution decoded images in memory.
- **Idle behaviour:** at most visible thumbnails load on first paint; once settled, idle CPU returns to ~0 and memory stays bounded by the cache limit plus visible textures.
- **Desktop (Gio):** add a thumbnail request path to the loader/cache and a virtualised grid renderer; reuse existing `scan`, `sequence`, sort/ctime-cycle, recents and prompt logic. Keep drag/wheel zoom, rotation and single-image paths untouched.
- **Headless web:** evaluate thumbnail implementation in a short spike before coding — either browser-side thumbs or an on-demand thumbnail endpoint.
  - Browser-side: simplest server, no extra server CPU/memory, but downloads full originals (bandwidth/decode cost on phones, large images).
  - Server-side: optional downscaled cached preview/thumbnail endpoint with strict roots check, bounded memory/LRU, cancellation and no disk cache; more code, but much lighter for large folders and mobile clients over Tailnet.
  - Prefer the least-resource approach that remains responsive on mobile; document the chosen trade-off and limits.
- **Coexistence with prefetch:** in Browse mode, prefetch thumbnails for the selected cell and visible rows rather than full-image neighbour previews; switching back to single view resumes normal neighbour prefetch.

### Configuration (proposed)

- Start in Browse mode via CLI/config (e.g. `--browse` or `[ui] start_view = "browse"`), without overloading the existing `mode = normal|random` setting. Default remains single-image viewer.
- Optional: grid cell minimum/maximum size, caption visibility, thumbnail cache budget. Start minimal and add only when requested.

### Acceptance / test checklist

- [ ] `g` toggles grid ↔ viewer; `Enter` opens selected; `Esc` returns with the same image selected.
- [ ] Keyboard-only flow works end to end: open folder → grid → navigate → open image → return → open prompt → rescan.
- [ ] Grid highlight/current-state is clear after returning from viewer; viewport stays on the selected row after navigation.
- [ ] Sorting, `r` random and `t` ctime cycle behave identically to single view, including toasts/order labels and wrap-off boundaries.
- [ ] Corrupt, unreadable, empty and all-failed folders handled; per-cell unavailable state and all-failed/empty screens exist.
- [ ] Only visible cells (+ small look-ahead) are decoded; cancellation verified when scrolling rapidly or closing the grid.
- [ ] Thumbnail cache LRU never exceeds its configured budget; no disk cache or persistent index is written.
- [ ] Idle CPU ~0 after thumbnails settle; memory stays bounded while scrolling a large folder.
- [ ] Resize, DPI/scale changes and fullscreen reflow works; no clipping of captions/controls.
- [ ] Desktop Wayland/X11 and headless web (desktop browser + phone-sized viewport/touch) verified.
- [ ] README, help overlay, man page, config docs and tests updated.

### Open questions

1. Caption style: always show filename below thumbnails, or only selection/status line to keep cells cleaner?
2. Should Browse mode keep the current zoom/pan/rotation session when switching back to the viewer? (Rotation memory per image already exists.)
3. Web thumbnails: browser-side vs server-side preview endpoint (decide after spike).
4. Do we want a minimal slideshow/auto-advance later, or keep it separate from Browse mode?

### Explicitly out of scope

Photo library management, albums, tags/ratings, persistent thumbnail database, editing/deleting, side-by-side compare, and uploads.

---

## 2. Wayland native mode

**Status:** requested, research/spike required  
**Priority:** high on Wayland — removes the XWayland dependency and fixes fractional scaling properly  
**Scope:** desktop Gio viewer backend selection and pixel mapping (headless mode is already display-agnostic)

### Goal

Make Spixr run fully native on Wayland by default when it can preserve exact Fit and 1:1 behaviour, including on fractional-scaled outputs (125%, 150%, 175%, etc.) and mixed-DPI multi-monitor setups. Keep X11 as a reliable fallback.

### Current behaviour (v1)

- `SPIXR_BACKEND=auto` (default) prefers X11 when a local X socket is advertised (typically XWayland/xwayland-satellite on niri, GNOME, KDE, Sway). It clears `WAYLAND_DISPLAY` so Gio picks its X11 backend, giving 1 Gio coordinate = 1 physical display pixel.
- `SPIXR_BACKEND=wayland` forces native Wayland; `SPIXR_BACKEND=x11` forces X11.
- Gio v0.10.3's native Wayland backend uses an integer buffer scale (`wl_output.scale`). On fractional outputs the compositor downsamples that buffer, so one Gio unit is not one physical pixel; that breaks exact 1:1 and the native-size limit of Fit unless compensated.
- On integer-scaled Wayland (100%, 200%) native Wayland is already pixel-exact and works; pure-Wayland systems without XWayland fall back to native Wayland automatically.
- Known caveat: the auto check looks for the local X socket, not live connectivity; a stale socket can make auto choose a dead X server. Automatic fallback from failed X initialisation to Wayland is not implemented.

### Requirements / definition of done

- **True physical-pixel 1:1:** one image pixel maps to one physical output pixel at 100%, 125%, 150%, 175%, 200%, and per-output fractional scales; window move between outputs with different scales updates correctly.
- **Fit honours physical native size:** `fit_upscale = false` never enlarges beyond 1 image pixel = 1 physical pixel, and fit fills the viewport exactly like X11.
- **Input/rendering parity:** pointer-anchored wheel zoom, drag pan, double-click Fit/1:1, keyboard zoom/pan/rotation, fullscreen and overlays behave identically to X11; no blur from mismatched buffer scales beyond what the toolkit/compositor necessarily does.
- **Backend selection:** auto chooses native Wayland when accurate support exists; X11 remains available/fallback for X11 sessions and unsupported environments. Add a config setting (e.g. `backend = "auto" | "wayland" | "x11"`), keeping `SPIXR_BACKEND` as the runtime/debug override with clear precedence and docs.
- **No compositor-specific hacks:** no parsing `niri msg`, `swaymsg`, `hyprctl`, or desktop config files; behaviour must be protocol/toolkit-driven and portable.
- **No regression on X11/XWayland/integer-scale Wayland;** memory and idle-CPU budgets unchanged; `1:1` remains true physical pixel everywhere.
- **Pure Wayland:** works on systems with no XWayland installed; ideally removes the need for xwayland-satellite on niri.

### Technical options (in preference order)

1. **Upstream Gio fractional-scale support (preferred).**
   - Track Gio support for `wp_fractional_scale_v1` + `wp_viewporter` (and output scale handling). When available, bump Gio, validate, and make auto prefer native Wayland.
   - Update the backend decision: native Wayland first when the compositor/backend can report exact physical scale; X11 fallback otherwise.
2. **Interim Spixr-side fractional-scale adapter (only if upstream is unavailable/delayed).**
   - Use the Gio `WaylandViewEvent` handles to query preferred fractional scale for the surface on a separate Wayland event queue, compute `physicalPxPerGioUnit = fractionalScale / integerBufferScale`, and feed that factor into view Fit/1:1/zoom/pointer math.
   - Known costs: CGO Wayland protocol plumbing, threading/queue care, and UI/text still rendered at the integer buffer scale before compositor downsampling. Measure sharpness and complexity before committing; reject if it becomes fragile.
3. **GTK4 UI rewrite (not recommended).** GTK4 handles fractional scaling natively, but replacing the Gio UI is a large rewrite with CGO/GTK dependencies and likely higher memory use — conflicts with the low-resource goal.

### Implementation checklist

- [ ] Spike current Gio version for fractional-scale/viewporter support; record findings and upstream links.
- [ ] Add integration test/probe at a fractional compositor scale (e.g. niri at 125%, nested compositor in CI if practical); capture window buffer size, output scale, rendered image pixel size in screenshots.
- [ ] Introduce a backend abstraction / physical-scale factor in the desktop UI so view math, pointer coordinates, and renderer all share one definition of “physical pixel”.
- [ ] Add `backend` config key and document `SPIXR_BACKEND` precedence; decide `auto` ordering once native fractional support is verified.
- [ ] Improve auto fallback: probe/connect rather than only stat; consider retry on native Wayland if X11 initialisation fails (and vice versa).
- [ ] Verify fullscreen, window resize, multi-monitor scale changes, rotation, fit-upscale, nearest/linear resampling and overlays.
- [ ] Compare RSS/CPU and startup with XWayland; document any differences.
- [ ] Update README display-backend section, man page, `--help`/ENVIRONMENT text, and release notes.
- [ ] If upstream Gio gains support: add version bump/regression test that fails if 1:1 physical mapping drifts.

### Open questions

1. Is upstream Gio fractional scaling available in a version we can adopt, or should we budget for the interim adapter?
2. If native Wayland cannot guarantee physical-pixel 1:1 on a given compositor, do we keep `auto` on X11 (current behaviour) until it can? (Recommended: yes.)
3. Config key name and precedence: `backend` in `[ui]`/top-level vs only `SPIXR_BACKEND`? Recommendation: config key for normal use, environment override for troubleshooting.
4. Should failed X11 initialisation auto-retry native Wayland within the same launch, or print a hint to use `SPIXR_BACKEND=wayland`? (Automatic retry is nicer if it does not complicate startup.)
5. Do we want `--version`/diagnostics to report the active backend and scale factor for bug reports (without noisy logs)? (Optional.)

### Explicitly out of scope

Switching the whole UI toolkit to GTK/Qt, compositor-specific detection, replacing the headless web mode, or writing platform-specific renderers outside Gio.
