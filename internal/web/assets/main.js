// Spixr headless web viewer — application boot, state, input, and rendering glue.
import { clearStoredSession, createSession, exchangeToken, getSession, getSuggestions, loadStoredSession, postAction, storeSession, } from './api.js';
import { ImageCache, ImageLoadError, imageHeight, imageWidth } from './cache.js';
import { formatBytes, navToastText, orderDescription, zoomLabel } from './format.js';
import { Overlays } from './overlays.js';
import { Renderer } from './render.js';
import { ViewState, normalizeRotation } from './view.js';
const PAN_STEP_CSS = 64;
const WHEEL_IDLE_GAP = 300; // ms: longer pauses discard partial trackpad scroll
const WHEEL_NAV_COOLDOWN = 140; // ms: at most one Fit-wheel navigation per cooldown
const WHEEL_THRESHOLD = 100; // normalized wheel pixels per notch/navigation step
const WHEEL_LINE = 40; // px per DOM_DELTA_LINE unit
const WHEEL_PAGE = 800; // px per DOM_DELTA_PAGE unit
const DOUBLE_CLICK_WINDOW = 350; // ms
const SUGGEST_DEBOUNCE = 100; // ms
const DEFAULT_SETTINGS = {
    resample: 'auto',
    fit_upscale: false,
    background: '#12141a',
};
function normalizeWheelDelta(delta, mode) {
    if (mode === 1)
        return delta * WHEEL_LINE;
    if (mode === 2)
        return delta * WHEEL_PAGE;
    return delta;
}
function readFragmentToken() {
    const hash = location.hash;
    if (!hash.startsWith('#t='))
        return null;
    const raw = hash.slice(3);
    if (raw.length === 0)
        return null;
    try {
        return decodeURIComponent(raw);
    }
    catch {
        return raw;
    }
}
function isEditableTarget(target) {
    if (!target)
        return false;
    const tag = target.tagName;
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT')
        return true;
    return target.isContentEditable;
}
class App {
    overlays;
    canvas;
    renderer;
    cache = new ImageCache(4);
    state = null;
    view = new ViewState();
    infoOn = null;
    authBlocked = false;
    booting = false;
    dpr = 1;
    displayedBitmap = null;
    displayedUrl = null;
    dims = null;
    wantedUrl = null;
    loadSeq = 0;
    failedImageKeys = new Set();
    actionQueue = Promise.resolve();
    helpOpen = false;
    promptOpen = false;
    promptSuggestions = [];
    promptIndex = 0;
    promptError = '';
    promptToken = 0;
    promptBusy = false;
    suggestTimer = null;
    suggestSeq = 0;
    // Pointer gesture state (mouse drag, double-click, touch pinch, double-tap).
    pointers = new Map();
    dragId = null;
    dragLastX = 0;
    dragLastY = 0;
    gestureStartId = null;
    gestureStartX = 0;
    gestureStartY = 0;
    pinch = null;
    tapCandidate = null;
    lastClick = null;
    lastTap = null;
    // Wheel state.
    scrollAccumX = 0;
    scrollAccumY = 0;
    zoomAccumY = 0;
    lastScrollAt = 0;
    lastNavAt = 0;
    constructor() {
        this.overlays = new Overlays();
        this.canvas = this.overlays.canvas;
        this.renderer = new Renderer(this.canvas);
        this.wire();
    }
    wire() {
        this.overlays.setCommandHandler((cmd) => this.handleCommand(cmd));
        this.overlays.setRetryHandler(() => {
            void this.boot();
        });
        this.overlays.setScrimHandler((which) => {
            if (which === 'help' && this.helpOpen)
                this.toggleHelp(false);
            else if (which === 'prompt' && this.promptOpen)
                this.closePrompt();
        });
        this.overlays.setPromptAcceptHandler((index) => {
            this.applySuggestion(index);
        });
        this.overlays.promptInput.addEventListener('input', () => this.onPromptInput());
        this.overlays.promptInput.addEventListener('keydown', (e) => this.onPromptKeyDown(e));
        window.addEventListener('keydown', (e) => this.onKeyDown(e));
        window.addEventListener('resize', () => this.onResize());
        document.addEventListener('fullscreenchange', () => this.onResize());
        window.addEventListener('blur', () => {
            if (!this.helpOpen && !this.promptOpen)
                this.resetPointerGesture();
        });
        window.addEventListener('pointermove', () => {
            this.overlays.wakeToolbar();
        }, { passive: true });
        window.addEventListener('pointerdown', () => {
            this.overlays.wakeToolbar();
        }, { passive: true });
        this.canvas.addEventListener('wheel', (e) => this.onWheel(e), { passive: false });
        this.canvas.addEventListener('pointerdown', (e) => this.onPointerDown(e));
        this.canvas.addEventListener('pointermove', (e) => this.onPointerMove(e));
        this.canvas.addEventListener('pointerup', (e) => this.onPointerUp(e));
        this.canvas.addEventListener('pointercancel', (e) => this.onPointerCancel(e));
    }
    // -------------------------------------------------------------------------
    // Boot / authentication
    // -------------------------------------------------------------------------
    async boot() {
        if (this.booting)
            return;
        this.booting = true;
        try {
            this.authBlocked = false;
            this.overlays.hideApp();
            this.overlays.showBoot('Spixr', 'Connecting…', '', false);
            // 1. One-time token from the URL fragment (never sent to the server as
            // part of the request line; exchanged in a JSON body).
            const token = readFragmentToken();
            if (token !== null) {
                const res = await exchangeToken(token);
                if (res.kind === 'network') {
                    this.showNetworkBoot();
                    return;
                }
                if (res.kind === 'invalid') {
                    this.showBootBlocked('This one-time link is invalid or has already been used. Restart Spixr to generate a new link.');
                    return;
                }
                if (res.kind === 'error') {
                    this.showServerBootError(res.message);
                    return;
                }
                try {
                    history.replaceState(null, '', location.pathname + location.search);
                }
                catch {
                    // History API may be restricted in some embedded webviews.
                }
            }
            // 2. Resume this tab's stored viewer session, or create a new one.
            let state = null;
            const stored = loadStoredSession();
            if (stored) {
                const res = await getSession(stored);
                if (res.kind === 'network') {
                    this.showNetworkBoot();
                    return;
                }
                if (res.kind === 'error') {
                    this.showServerBootError(res.message);
                    return;
                }
                if (res.kind === 'ok') {
                    state = res.state;
                }
                else {
                    // 404 (expired/unknown) or 401 (cookie missing): clear and create.
                    clearStoredSession();
                }
            }
            if (!state) {
                const res = await createSession();
                if (res.kind === 'network') {
                    this.showNetworkBoot();
                    return;
                }
                if (res.kind === 'unauthorized') {
                    this.showBootBlocked('Authentication required — open the one-time URL printed by the Spixr server.', 'Restart Spixr for a new link.');
                    return;
                }
                if (res.kind !== 'ok') {
                    this.showServerBootError(res.kind === 'error' ? res.message : 'Could not start a session.');
                    return;
                }
                state = res.state;
            }
            storeSession(state.session);
            this.enterApp(state);
        }
        finally {
            this.booting = false;
        }
    }
    showNetworkBoot() {
        this.overlays.showBoot('Spixr', 'Cannot reach the Spixr server.', 'Check that Spixr is still running, then retry.', true);
    }
    showServerBootError(message) {
        this.overlays.showBoot('Spixr', message, 'Check the server and try again.', true);
    }
    showBootBlocked(message, hint = '') {
        this.authBlocked = true;
        this.overlays.hideApp();
        this.overlays.showBoot('Spixr', message, hint, false);
    }
    showAuthRequired() {
        this.authBlocked = true;
        this.loadSeq++;
        this.wantedUrl = null;
        if (this.helpOpen)
            this.toggleHelp(false);
        if (this.promptOpen)
            this.closePrompt(false);
        this.resetPointer();
        this.overlays.setHelpOpen(false);
        this.overlays.hideApp();
        this.overlays.showBoot('Spixr', 'Authentication required — open the one-time URL printed by the Spixr server.', 'Restart Spixr for a new link.', false);
    }
    enterApp(state) {
        this.overlays.hideBoot();
        this.overlays.showApp();
        this.resizeCanvas();
        this.applyState(state);
        this.overlays.wakeToolbar();
        this.focusCanvas();
    }
    // -------------------------------------------------------------------------
    // Canvas sizing
    // -------------------------------------------------------------------------
    resizeCanvas() {
        const rect = this.overlays.appEl.getBoundingClientRect();
        const cssW = Math.max(1, rect.width > 0 ? rect.width : window.innerWidth || 1);
        const cssH = Math.max(1, rect.height > 0 ? rect.height : window.innerHeight || 1);
        const dpr = window.devicePixelRatio > 0 ? window.devicePixelRatio : 1;
        this.dpr = dpr;
        const w = Math.max(1, Math.round(cssW * dpr));
        const h = Math.max(1, Math.round(cssH * dpr));
        if (this.canvas.width === w && this.canvas.height === h)
            return false;
        this.canvas.width = w;
        this.canvas.height = h;
        return true;
    }
    onResize() {
        if (this.authBlocked || this.overlays.appEl.hidden)
            return;
        this.resizeCanvas();
        if (this.displayedBitmap && this.dims && this.state) {
            this.view.reconcile(this.view.rotation, this.dims.w, this.dims.h, this.canvas.width, this.canvas.height, !!this.state.settings.fit_upscale);
        }
        this.draw();
    }
    // -------------------------------------------------------------------------
    // State application and image loading
    // -------------------------------------------------------------------------
    applyState(next) {
        const prev = this.state;
        this.state = next;
        storeSession(next.session);
        if (this.infoOn === null)
            this.infoOn = !!next.settings.show_info;
        const sessionChanged = prev !== null && prev.session !== next.session;
        const prevCur = prev ? prev.current : null;
        const nextCur = next.current;
        const prevKey = prevCur ? `${prevCur.dir}\u0000${prevCur.name}` : null;
        const nextKey = nextCur ? `${nextCur.dir}\u0000${nextCur.name}` : null;
        const sameImage = !sessionChanged && prevCur !== null && nextCur !== null && prevKey === nextKey;
        if (sessionChanged) {
            this.loadSeq++;
            this.wantedUrl = null;
            this.failedImageKeys.clear();
            this.displayedUrl = null;
            this.displayedBitmap = null;
            this.dims = null;
            this.cache.clear();
        }
        if (!nextCur) {
            this.loadSeq++;
            this.wantedUrl = null;
            this.displayedUrl = null;
            this.displayedBitmap = null;
            this.dims = null;
            this.view = new ViewState();
            // Like the desktop showEntry: keep wheel-navigation timing intact so
            // trackpad inertia does not immediately skip another image.
            this.resetPointerGesture();
        }
        else if (!sameImage) {
            this.view = new ViewState();
            this.view.rotation = normalizeRotation(nextCur.rotation);
            this.displayedUrl = null;
            this.displayedBitmap = null;
            this.dims = null;
            this.resetPointerGesture();
            this.startLoad(nextCur);
        }
        else {
            const dims = this.dims ?? { w: nextCur.width, h: nextCur.height };
            const rotationChanged = this.view.reconcile(nextCur.rotation, dims.w, dims.h, this.canvas.width, this.canvas.height, !!next.settings.fit_upscale);
            if (rotationChanged)
                this.resetPointerGesture();
            if (this.wantedUrl !== nextCur.image_url) {
                // Snapshot changed while staying on the same image: reload its bytes
                // but keep zoom/pan/mode, as the desktop viewer does.
                this.displayedUrl = null;
                this.displayedBitmap = null;
                this.dims = null;
                this.startLoad(nextCur);
            }
        }
        if (next.toast)
            this.overlays.toast(next.toast.text, !!next.toast.error);
        if (this.promptOpen) {
            this.overlays.setPromptSubtitle(next.folder);
            if (sessionChanged)
                this.scheduleSuggestions(0);
        }
        this.prefetchNeighbors(next);
        this.refreshOverlays();
        this.draw();
    }
    protectSet(cur) {
        const protect = new Set([cur.image_url]);
        if (cur.prev_url)
            protect.add(cur.prev_url);
        if (cur.next_url)
            protect.add(cur.next_url);
        return protect;
    }
    startLoad(cur) {
        const url = cur.image_url;
        const seq = ++this.loadSeq;
        this.wantedUrl = url;
        void this.cache.load(url, this.protectSet(cur)).then((img) => this.onImageLoaded(seq, url, img), (err) => this.onImageFailed(seq, url, err));
    }
    onImageLoaded(seq, url, img) {
        if (seq !== this.loadSeq || this.wantedUrl !== url)
            return;
        const st = this.state;
        if (!st || !st.current || st.current.image_url !== url)
            return;
        this.displayedUrl = url;
        this.displayedBitmap = img;
        this.dims = { w: Math.max(1, imageWidth(img)), h: Math.max(1, imageHeight(img)) };
        this.view.reconcile(st.current.rotation, this.dims.w, this.dims.h, this.canvas.width, this.canvas.height, !!st.settings.fit_upscale);
        this.resetPointerGesture();
        this.refreshOverlays();
        this.draw();
        this.prefetchNeighbors(st);
    }
    onImageFailed(seq, url, err) {
        if (seq !== this.loadSeq || this.wantedUrl !== url)
            return;
        const st = this.state;
        if (!st || !st.current || st.current.image_url !== url)
            return;
        if (err instanceof ImageLoadError) {
            if (err.kind === 'network') {
                this.overlays.toast('Could not load image — connection error', true);
                this.refreshOverlays();
                return;
            }
            if (err.kind === 'http' && err.status === 401) {
                this.showAuthRequired();
                return;
            }
        }
        // Decode or HTTP failure: ask the backend to skip this entry, once per
        // URL and state revision.
        const key = `${st.session}|${url}|${st.revision}`;
        if (this.failedImageKeys.has(key))
            return;
        this.failedImageKeys.add(key);
        this.queueImageError(url);
    }
    queueImageError(url) {
        void this.enqueue(async () => {
            const cur = this.state ? this.state.current : null;
            if (!cur || cur.image_url !== url)
                return;
            await this.runAction('image_error', {}, 'image_error');
        });
    }
    prefetchNeighbors(st) {
        const cur = st.current;
        if (!cur || st.settings.prefetch_count <= 0)
            return;
        const protect = this.protectSet(cur);
        for (const url of [cur.prev_url, cur.next_url]) {
            if (url) {
                void this.cache.load(url, protect).catch(() => {
                    // Prefetch failures are ignored; the image is retried when selected.
                });
            }
        }
    }
    refreshOverlays() {
        const st = this.state;
        if (!st)
            return;
        const cur = st.current;
        if (!cur) {
            if (st.empty)
                this.overlays.setCenterEmpty(st.folder);
            else if (st.all_failed)
                this.overlays.setCenterFailed(st.folder, st.first_error);
            else
                this.overlays.hideCenter();
        }
        else if (this.displayedBitmap && this.displayedUrl === cur.image_url) {
            this.overlays.hideCenter();
        }
        else {
            this.overlays.setCenterLoading(cur.name);
        }
        this.updateInfo();
    }
    // -------------------------------------------------------------------------
    // Actions (serialized in order)
    // -------------------------------------------------------------------------
    enqueue(task) {
        const run = this.actionQueue.then(task, task);
        this.actionQueue = run.then(() => undefined, () => undefined);
        return run;
    }
    performAction(action, extra = {}, context = 'other') {
        return this.enqueue(() => this.runAction(action, extra, context));
    }
    async runAction(action, extra, context) {
        const st = this.state;
        if (!st || this.authBlocked)
            return { ok: false, kind: 'error', error: 'Viewer is not ready' };
        const raw = await postAction(st.session, { action, ...extra });
        switch (raw.kind) {
            case 'ok': {
                this.applyState(raw.state);
                if ((context === 'nav' || context === 'open') &&
                    raw.state.current !== null &&
                    raw.state.toast === null) {
                    this.overlays.toast(navToastText(raw.state.current, raw.state.order), false);
                }
                return { ok: true, state: raw.state };
            }
            case 'bad-request':
                if (context !== 'open')
                    this.overlays.toast(raw.error, true);
                return { ok: false, kind: 'bad-request', error: raw.error };
            case 'unauthorized':
                this.showAuthRequired();
                return { ok: false, kind: 'auth' };
            case 'missing': {
                const rr = await this.recreateSession();
                if (rr === 'ok')
                    return { ok: false, kind: 'expired' };
                if (rr === 'auth')
                    return { ok: false, kind: 'auth' };
                return { ok: false, kind: 'network' };
            }
            case 'network':
                this.overlays.toast('Cannot reach Spixr — check the server connection.', true);
                return { ok: false, kind: 'network' };
            case 'error':
                this.overlays.toast(raw.message, true);
                return { ok: false, kind: 'error', error: raw.message };
        }
    }
    async recreateSession() {
        clearStoredSession();
        const res = await createSession();
        if (res.kind === 'ok') {
            this.applyState(res.state);
            return 'ok';
        }
        if (res.kind === 'unauthorized') {
            this.showAuthRequired();
            return 'auth';
        }
        if (res.kind === 'network') {
            this.overlays.toast('Cannot reach Spixr — check the server connection.', true);
            return 'failed';
        }
        this.overlays.toast(res.kind === 'error' ? res.message : 'Could not start a new session', true);
        return 'failed';
    }
    navigate(dir) {
        const st = this.state;
        if (!st || !st.current || st.empty || st.all_failed) {
            return Promise.resolve({ ok: false, kind: 'error', error: 'no current image' });
        }
        this.resetPointerGesture();
        return this.performAction(dir > 0 ? 'next' : 'prev', {}, 'nav');
    }
    jumpExtreme(first) {
        const st = this.state;
        if (!st || !st.current || st.empty || st.all_failed) {
            return Promise.resolve({ ok: false, kind: 'error', error: 'no current image' });
        }
        this.resetPointerGesture();
        return this.performAction(first ? 'first' : 'last', {}, 'nav');
    }
    rescan() {
        if (!this.state)
            return Promise.resolve({ ok: false, kind: 'error', error: 'Viewer is not ready' });
        this.resetPointerGesture();
        return this.performAction('rescan', {}, 'other');
    }
    toggleRandom() {
        if (!this.state)
            return Promise.resolve({ ok: false, kind: 'error', error: 'Viewer is not ready' });
        this.resetPointerGesture();
        return this.performAction('random', {}, 'other');
    }
    cycleCTime() {
        if (!this.state)
            return Promise.resolve({ ok: false, kind: 'error', error: 'Viewer is not ready' });
        return this.performAction('ctime', {}, 'other');
    }
    requestRotate(delta) {
        const st = this.state;
        if (!st || !st.current)
            return;
        this.resetPointerGesture();
        void this.performAction('rotate', { delta }, 'other');
    }
    // -------------------------------------------------------------------------
    // Local view operations (zoom / pan / fit / info)
    // -------------------------------------------------------------------------
    allowUpscale() {
        return !!(this.state && this.state.settings.fit_upscale);
    }
    isZoomMode() {
        return this.view.mode !== 'fit';
    }
    zoomPercent() {
        if (!this.displayedBitmap || !this.dims || !this.state)
            return 100;
        const scale = this.view.scale(this.dims.w, this.dims.h, this.canvas.width, this.canvas.height, this.allowUpscale());
        return Math.round(scale * 100);
    }
    showZoomToast() {
        const pct = this.zoomPercent();
        switch (this.view.mode) {
            case 'fit':
                this.overlays.toast(`Fit to window  ·  ${pct}%`, false);
                break;
            case 'actual':
                this.overlays.toast('Actual pixels  ·  1:1 (100%)', false);
                break;
            default:
                this.overlays.toast(`Zoom  ·  ${pct}%`, false);
                break;
        }
    }
    zoomIn() {
        if (!this.displayedBitmap || !this.dims)
            return;
        this.resetPointerGesture();
        this.view.zoomIn(this.dims.w, this.dims.h, this.canvas.width, this.canvas.height, this.allowUpscale());
        this.draw();
        this.showZoomToast();
    }
    zoomOut() {
        if (!this.displayedBitmap || !this.dims)
            return;
        this.resetPointerGesture();
        this.view.zoomOut(this.dims.w, this.dims.h, this.canvas.width, this.canvas.height, this.allowUpscale());
        this.draw();
        this.showZoomToast();
    }
    fitToWindow() {
        if (!this.displayedBitmap || !this.dims)
            return;
        this.resetPointerGesture();
        this.view.fitToWindow();
        this.draw();
        this.showZoomToast();
    }
    actualPixels() {
        if (!this.displayedBitmap || !this.dims)
            return;
        this.resetPointerGesture();
        this.view.actualPixels();
        this.draw();
        this.showZoomToast();
    }
    toggleFitActual() {
        if (!this.displayedBitmap || !this.dims)
            return;
        const wasFit = this.view.mode === 'fit';
        this.resetPointerGesture();
        if (wasFit)
            this.view.actualPixels();
        else
            this.view.fitToWindow();
        this.draw();
        this.showZoomToast();
    }
    panByDir(dirX, dirY) {
        if (!this.displayedBitmap || !this.dims)
            return;
        const step = PAN_STEP_CSS * this.dpr;
        this.view.panBy(dirX * step, dirY * step, this.dims.w, this.dims.h, this.canvas.width, this.canvas.height, this.allowUpscale());
        this.draw();
    }
    zoomAtPointer(devX, devY, zoomIn) {
        if (!this.displayedBitmap || !this.dims)
            return;
        const winW = this.canvas.width;
        const winH = this.canvas.height;
        const ax = devX - winW / 2;
        const ay = devY - winH / 2;
        const allow = this.allowUpscale();
        if (zoomIn) {
            this.view.zoomInAt(ax, ay, this.dims.w, this.dims.h, winW, winH, allow);
        }
        else {
            this.view.zoomOutAt(ax, ay, this.dims.w, this.dims.h, winW, winH, allow);
        }
        this.dragId = null;
        this.draw();
    }
    toggleInfo() {
        this.infoOn = !(this.infoOn ?? false);
        this.updateInfo();
    }
    updateInfo() {
        const st = this.state;
        if (!this.infoOn ||
            !st ||
            !st.current ||
            !this.displayedBitmap ||
            !this.dims ||
            this.helpOpen ||
            this.promptOpen) {
            this.overlays.setInfo(null);
            return;
        }
        const cur = st.current;
        const zoom = zoomLabel(this.view.mode, this.zoomPercent());
        const rot = this.view.rotation;
        const swap = rot === 90 || rot === 270;
        const effW = swap ? cur.height : cur.width;
        const effH = swap ? cur.width : cur.height;
        this.overlays.setInfo({
            name: cur.name,
            dir: cur.dir,
            order: orderDescription(cur, st.order),
            geo: `${effW} × ${effH} px  ·  rotation ${rot}°`,
            zoom: `Zoom: ${zoom}`,
            file: `File: ${formatBytes(cur.size_bytes)}  ·  ${cur.format.toUpperCase()}`,
        });
    }
    draw() {
        if (this.authBlocked)
            return;
        const settings = this.state ? this.state.settings : DEFAULT_SETTINGS;
        this.renderer.draw({
            bitmap: this.displayedBitmap,
            imgW: this.dims ? this.dims.w : 0,
            imgH: this.dims ? this.dims.h : 0,
            view: this.view,
            settings,
        });
        this.updateInfo();
        this.updateCursor();
    }
    updateCursor() {
        const zoomed = this.displayedBitmap !== null && this.view.mode !== 'fit';
        this.canvas.classList.toggle('zoomed', zoomed);
        this.canvas.classList.toggle('dragging', zoomed && this.dragId !== null);
    }
    focusCanvas() {
        try {
            this.canvas.focus({ preventScroll: true });
        }
        catch {
            this.canvas.focus();
        }
    }
    // -------------------------------------------------------------------------
    // Help overlay and fullscreen
    // -------------------------------------------------------------------------
    toggleHelp(open) {
        const next = open === undefined ? !this.helpOpen : open;
        if (next === this.helpOpen)
            return;
        this.helpOpen = next;
        if (next && this.promptOpen)
            this.closePrompt(false);
        this.overlays.setHelpOpen(next);
        if (next)
            this.resetPointer();
        this.updateInfo();
        if (!next)
            this.focusCanvas();
    }
    async toggleFullscreen() {
        try {
            if (document.fullscreenElement) {
                await document.exitFullscreen();
            }
            else if (typeof document.documentElement.requestFullscreen === 'function') {
                await document.documentElement.requestFullscreen();
            }
            else {
                this.overlays.toast('Fullscreen is not available in this browser', true);
            }
        }
        catch {
            this.overlays.toast('Fullscreen is not available in this browser', true);
        }
    }
    // -------------------------------------------------------------------------
    // Open-directory prompt
    // -------------------------------------------------------------------------
    openPrompt() {
        if (this.authBlocked || !this.state)
            return;
        if (this.helpOpen)
            this.toggleHelp(false);
        this.promptOpen = true;
        this.promptToken++;
        this.promptBusy = false;
        this.promptError = '';
        this.promptIndex = 0;
        this.promptSuggestions = [];
        this.cancelSuggestTimer();
        this.suggestSeq++;
        this.resetPointer();
        this.overlays.setPromptOpen(true);
        this.overlays.setPromptSubtitle(this.state.folder);
        this.overlays.setPromptInputValue('');
        this.overlays.renderPrompt({ suggestions: [], selected: 0, error: '' });
        this.overlays.focusPromptInput();
        this.updateInfo();
        this.scheduleSuggestions(0);
    }
    closePrompt(refocus = true) {
        if (!this.promptOpen) {
            this.promptBusy = false;
            return;
        }
        this.promptOpen = false;
        this.promptToken++;
        this.promptBusy = false;
        this.promptSuggestions = [];
        this.promptIndex = 0;
        this.promptError = '';
        this.cancelSuggestTimer();
        this.suggestSeq++;
        this.overlays.setPromptOpen(false);
        this.overlays.setPromptInputValue('');
        this.resetPointerGesture();
        this.updateInfo();
        if (refocus)
            this.focusCanvas();
    }
    onPromptInput() {
        if (!this.promptOpen)
            return;
        this.promptError = '';
        this.promptIndex = 0;
        this.promptSuggestions = [];
        this.cancelSuggestTimer();
        this.suggestSeq++;
        this.overlays.renderPrompt({ suggestions: [], selected: 0, error: '' });
        this.scheduleSuggestions(SUGGEST_DEBOUNCE);
    }
    onPromptKeyDown(e) {
        if (!this.promptOpen)
            return;
        if (e.isComposing)
            return;
        if (e.ctrlKey || e.metaKey) {
            if (!e.altKey && (e.key === 'u' || e.key === 'U')) {
                e.preventDefault();
                e.stopPropagation();
                this.clearPromptInput();
            }
            return;
        }
        if (e.altKey)
            return;
        switch (e.key) {
            case 'Escape':
                e.preventDefault();
                e.stopPropagation();
                this.closePrompt();
                break;
            case 'ArrowDown':
                e.preventDefault();
                e.stopPropagation();
                this.movePromptSelection(1);
                break;
            case 'ArrowUp':
                e.preventDefault();
                e.stopPropagation();
                this.movePromptSelection(-1);
                break;
            case 'Tab':
                e.preventDefault();
                e.stopPropagation();
                if (e.shiftKey)
                    this.movePromptSelection(-1);
                else
                    this.acceptSelectedSuggestion();
                break;
            case 'Enter':
                e.preventDefault();
                e.stopPropagation();
                if (!e.repeat)
                    void this.submitPrompt();
                break;
            default:
                break;
        }
    }
    cancelSuggestTimer() {
        if (this.suggestTimer !== null) {
            window.clearTimeout(this.suggestTimer);
            this.suggestTimer = null;
        }
    }
    scheduleSuggestions(delayMs) {
        this.cancelSuggestTimer();
        const token = ++this.suggestSeq;
        if (delayMs <= 0) {
            void this.loadSuggestions(token);
            return;
        }
        this.suggestTimer = window.setTimeout(() => {
            this.suggestTimer = null;
            void this.loadSuggestions(token);
        }, delayMs);
    }
    async loadSuggestions(token) {
        const st = this.state;
        if (!this.promptOpen || !st)
            return;
        const input = this.overlays.promptInputValue();
        const sid = st.session;
        const res = await getSuggestions(sid, input);
        if (token !== this.suggestSeq || !this.promptOpen)
            return;
        if (!this.state || this.state.session !== sid)
            return;
        if (res.kind === 'ok') {
            this.promptSuggestions = res.suggestions.slice(0, 5);
            if (this.promptIndex < 0 || this.promptIndex >= this.promptSuggestions.length) {
                this.promptIndex = 0;
            }
            this.overlays.renderPrompt({
                suggestions: this.promptSuggestions,
                selected: this.promptIndex,
                error: this.promptError,
            });
            return;
        }
        if (res.kind === 'unauthorized') {
            this.closePrompt(false);
            this.showAuthRequired();
            return;
        }
        if (res.kind === 'missing') {
            void this.enqueue(async () => {
                if (!this.state || this.state.session !== sid) {
                    if (this.promptOpen)
                        this.scheduleSuggestions(0);
                    return;
                }
                const rr = await this.recreateSession();
                if (rr === 'ok' && this.promptOpen) {
                    this.overlays.setPromptSubtitle(this.state ? this.state.folder : '');
                    this.scheduleSuggestions(0);
                }
            });
            return;
        }
        this.promptSuggestions = [];
        this.overlays.renderPrompt({ suggestions: [], selected: 0, error: this.promptError });
    }
    selectedPromptIndex(len) {
        if (len <= 0)
            return 0;
        let idx = this.promptIndex;
        if (idx < 0 || idx >= len)
            idx = 0;
        return idx;
    }
    movePromptSelection(delta) {
        const list = this.promptSuggestions;
        if (list.length === 0) {
            this.promptIndex = 0;
            return;
        }
        let idx = this.selectedPromptIndex(list.length);
        idx = (idx + delta) % list.length;
        if (idx < 0)
            idx += list.length;
        this.promptIndex = idx;
        this.overlays.renderPrompt({ suggestions: list, selected: idx, error: this.promptError });
    }
    acceptSelectedSuggestion() {
        const list = this.promptSuggestions;
        if (list.length === 0)
            return;
        this.applySuggestion(this.selectedPromptIndex(list.length));
    }
    applySuggestion(index) {
        if (!this.promptOpen)
            return;
        const list = this.promptSuggestions;
        if (index < 0 || index >= list.length)
            return;
        this.overlays.setPromptInputValue(list[index].text);
        this.promptIndex = 0;
        this.promptError = '';
        this.promptSuggestions = [];
        this.cancelSuggestTimer();
        this.suggestSeq++;
        this.overlays.renderPrompt({ suggestions: [], selected: 0, error: '' });
        this.overlays.focusPromptInput();
        this.scheduleSuggestions(0);
    }
    clearPromptInput() {
        this.overlays.setPromptInputValue('');
        this.promptIndex = 0;
        this.promptError = '';
        this.promptSuggestions = [];
        this.cancelSuggestTimer();
        this.suggestSeq++;
        this.overlays.renderPrompt({ suggestions: [], selected: 0, error: '' });
        this.overlays.focusPromptInput();
        this.scheduleSuggestions(0);
    }
    async submitPrompt() {
        if (this.promptBusy || !this.promptOpen || !this.state)
            return;
        let text = this.overlays.promptInputValue();
        if (text.trim() === '' && this.promptSuggestions.length > 0) {
            const idx = this.selectedPromptIndex(this.promptSuggestions.length);
            text = this.promptSuggestions[idx].text;
        }
        this.promptBusy = true;
        const token = this.promptToken;
        let outcome;
        try {
            outcome = await this.performAction('open', { value: text }, 'open');
        }
        catch {
            outcome = { ok: false, kind: 'error', error: 'Request failed' };
        }
        if (token !== this.promptToken || !this.promptOpen) {
            if (token === this.promptToken)
                this.promptBusy = false;
            return;
        }
        this.promptBusy = false;
        if (outcome.ok) {
            this.closePrompt();
            return;
        }
        if (outcome.kind === 'bad-request') {
            this.promptError = outcome.error;
            this.overlays.renderPrompt({
                suggestions: this.promptSuggestions,
                selected: this.promptIndex,
                error: this.promptError,
            });
            return;
        }
        if (outcome.kind === 'expired') {
            this.promptError = 'Session expired — please try again.';
            this.promptIndex = 0;
            this.promptSuggestions = [];
            this.overlays.renderPrompt({ suggestions: [], selected: 0, error: this.promptError });
            this.scheduleSuggestions(0);
        }
    }
    // -------------------------------------------------------------------------
    // Toolbar + keyboard
    // -------------------------------------------------------------------------
    handleCommand(cmd) {
        if (this.authBlocked || !this.state)
            return;
        switch (cmd) {
            case 'prev':
                void this.navigate(-1);
                break;
            case 'next':
                void this.navigate(1);
                break;
            case 'fit':
                this.fitToWindow();
                break;
            case 'actual':
                this.actualPixels();
                break;
            case 'rotate-ccw':
                this.requestRotate(-90);
                break;
            case 'rotate-cw':
                this.requestRotate(90);
                break;
            case 'random':
                void this.toggleRandom();
                break;
            case 'ctime':
                void this.cycleCTime();
                break;
            case 'info':
                this.toggleInfo();
                break;
            case 'open':
                this.openPrompt();
                break;
            case 'fullscreen':
                void this.toggleFullscreen();
                break;
            case 'help':
                this.toggleHelp(true);
                break;
            default:
                break;
        }
    }
    onKeyDown(e) {
        if (this.authBlocked || !this.state)
            return;
        if (this.helpOpen) {
            if (e.ctrlKey || e.altKey || e.metaKey)
                return;
            if (e.key === 'Escape' || e.key === '?') {
                e.preventDefault();
                if (!e.repeat)
                    this.toggleHelp(false);
            }
            return;
        }
        if (this.promptOpen) {
            // Key handling for the prompt lives on the input; Esc still cancels if
            // focus somehow moved elsewhere.
            if (e.key === 'Escape' && !e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey) {
                e.preventDefault();
                this.closePrompt();
            }
            return;
        }
        if (isEditableTarget(e.target))
            return;
        if (e.ctrlKey || e.altKey || e.metaKey)
            return;
        const key = e.key;
        const repeat = e.repeat;
        switch (key) {
            case ' ':
                if (e.shiftKey)
                    return;
                e.preventDefault();
                void this.navigate(1);
                return;
            case 'ArrowLeft':
                e.preventDefault();
                if (e.shiftKey)
                    this.panByDir(-1, 0);
                else
                    void this.navigate(-1);
                return;
            case 'ArrowRight':
                e.preventDefault();
                if (e.shiftKey)
                    this.panByDir(1, 0);
                else
                    void this.navigate(1);
                return;
            case 'ArrowUp':
                if (e.shiftKey) {
                    e.preventDefault();
                    this.panByDir(0, -1);
                }
                return;
            case 'ArrowDown':
                if (e.shiftKey) {
                    e.preventDefault();
                    this.panByDir(0, 1);
                }
                return;
            case 'Home':
                if (e.shiftKey)
                    return;
                e.preventDefault();
                if (!repeat)
                    void this.jumpExtreme(true);
                return;
            case 'End':
                if (e.shiftKey)
                    return;
                e.preventDefault();
                if (!repeat)
                    void this.jumpExtreme(false);
                return;
            case 'F5':
                if (e.shiftKey)
                    return;
                e.preventDefault();
                if (!repeat)
                    void this.rescan();
                return;
            case 'F11':
                e.preventDefault();
                if (!repeat)
                    void this.toggleFullscreen();
                return;
            case 'Escape':
                if (e.shiftKey)
                    return;
                if (document.fullscreenElement) {
                    e.preventDefault();
                    void document.exitFullscreen().catch(() => { });
                }
                return;
            case '+':
            case '=':
                e.preventDefault();
                this.zoomIn();
                return;
            case '-':
                e.preventDefault();
                this.zoomOut();
                return;
            case '0':
                e.preventDefault();
                if (!repeat)
                    this.fitToWindow();
                return;
            case '1':
                e.preventDefault();
                if (!repeat)
                    this.actualPixels();
                return;
            case '[':
                e.preventDefault();
                if (!repeat)
                    this.requestRotate(-90);
                return;
            case ']':
                e.preventDefault();
                if (!repeat)
                    this.requestRotate(90);
                return;
            case '\\':
                e.preventDefault();
                if (!repeat)
                    this.requestRotate(180);
                return;
            case '?':
                e.preventDefault();
                if (!repeat)
                    this.toggleHelp(true);
                return;
            default:
                break;
        }
        if (e.shiftKey)
            return;
        const lower = key.length === 1 ? key.toLowerCase() : key;
        switch (lower) {
            case 'h':
                e.preventDefault();
                this.panByDir(-1, 0);
                return;
            case 'l':
                e.preventDefault();
                this.panByDir(1, 0);
                return;
            case 'k':
                e.preventDefault();
                this.panByDir(0, -1);
                return;
            case 'j':
                e.preventDefault();
                this.panByDir(0, 1);
                return;
            case 'r':
                e.preventDefault();
                if (!repeat)
                    void this.toggleRandom();
                return;
            case 't':
                e.preventDefault();
                if (!repeat)
                    void this.cycleCTime();
                return;
            case 'i':
                e.preventDefault();
                if (!repeat)
                    this.toggleInfo();
                return;
            case 'o':
                e.preventDefault();
                if (!repeat)
                    this.openPrompt();
                return;
            case 'f':
                e.preventDefault();
                if (!repeat)
                    void this.toggleFullscreen();
                return;
            default:
                return;
        }
    }
    // -------------------------------------------------------------------------
    // Pointer, touch, and wheel input
    // -------------------------------------------------------------------------
    toDevice(clientX, clientY) {
        const rect = this.canvas.getBoundingClientRect();
        const sx = rect.width > 0 ? this.canvas.width / rect.width : 1;
        const sy = rect.height > 0 ? this.canvas.height / rect.height : 1;
        return { x: (clientX - rect.left) * sx, y: (clientY - rect.top) * sy };
    }
    clickTolerance() {
        return Math.max(8, 10 * this.dpr);
    }
    isDoubleClick(now, x, y) {
        const last = this.lastClick;
        if (!last)
            return false;
        const dt = now - last.time;
        if (dt < 0 || dt > DOUBLE_CLICK_WINDOW)
            return false;
        return Math.hypot(x - last.x, y - last.y) <= this.clickTolerance();
    }
    isDoubleTap(now, x, y) {
        const last = this.lastTap;
        if (!last)
            return false;
        const dt = now - last.time;
        if (dt < 0 || dt > DOUBLE_CLICK_WINDOW)
            return false;
        return Math.hypot(x - last.x, y - last.y) <= this.clickTolerance();
    }
    pointerPair() {
        const out = [];
        for (const entry of this.pointers) {
            out.push(entry);
            if (out.length === 2)
                break;
        }
        return out;
    }
    resetPointerGesture() {
        for (const id of this.pointers.keys()) {
            try {
                if (this.canvas.hasPointerCapture(id))
                    this.canvas.releasePointerCapture(id);
            }
            catch {
                // Ignore capture-release errors.
            }
        }
        this.pointers.clear();
        this.dragId = null;
        this.gestureStartId = null;
        this.pinch = null;
        this.tapCandidate = null;
        this.lastClick = null;
        this.lastTap = null;
        this.scrollAccumX = 0;
        this.scrollAccumY = 0;
        this.zoomAccumY = 0;
        this.updateCursor();
    }
    resetPointer() {
        this.resetPointerGesture();
        this.lastScrollAt = 0;
        this.lastNavAt = 0;
    }
    onPointerDown(e) {
        if (this.authBlocked || this.helpOpen || this.promptOpen || !this.state)
            return;
        if (e.pointerType === 'mouse' && e.button !== 0)
            return;
        e.preventDefault();
        const pos = this.toDevice(e.clientX, e.clientY);
        this.focusCanvas();
        const now = performance.now();
        if (this.pointers.size >= 2)
            return;
        if (this.pointers.size === 0) {
            this.dragId = null;
            this.pinch = null;
            this.tapCandidate = null;
            this.gestureStartId = e.pointerId;
            this.gestureStartX = pos.x;
            this.gestureStartY = pos.y;
            if (e.pointerType === 'mouse') {
                if (this.isDoubleClick(now, pos.x, pos.y)) {
                    this.toggleFitActual();
                    return;
                }
                this.lastClick = { time: now, x: pos.x, y: pos.y };
                this.lastTap = null;
            }
            else {
                if (this.isDoubleTap(now, pos.x, pos.y)) {
                    this.toggleFitActual();
                    return;
                }
                this.lastTap = null;
                this.tapCandidate = { id: e.pointerId, x: pos.x, y: pos.y, time: now };
            }
            this.dragLastX = pos.x;
            this.dragLastY = pos.y;
        }
        this.pointers.set(e.pointerId, { x: pos.x, y: pos.y, pointerType: e.pointerType });
        try {
            this.canvas.setPointerCapture(e.pointerId);
        }
        catch {
            // Pointer capture is best-effort (synthetic events in tests may fail).
        }
        if (this.pointers.size === 1) {
            this.dragId = e.pointerId;
            this.dragLastX = pos.x;
            this.dragLastY = pos.y;
        }
        else if (this.pointers.size === 2) {
            this.beginPinch();
        }
        this.updateCursor();
    }
    beginPinch() {
        if (!this.dims || !this.state)
            return;
        const pair = this.pointerPair();
        if (pair.length < 2)
            return;
        const a = pair[0][1];
        const b = pair[1][1];
        const dist = Math.hypot(a.x - b.x, a.y - b.y);
        if (!(dist > 0))
            return;
        const midX = (a.x + b.x) / 2;
        const midY = (a.y + b.y) / 2;
        const winW = this.canvas.width;
        const winH = this.canvas.height;
        const allow = this.allowUpscale();
        this.pinch = {
            startMode: this.view.mode,
            startScale: this.view.scale(this.dims.w, this.dims.h, winW, winH, allow),
            startPanX: this.view.panX,
            startPanY: this.view.panY,
            startAnchorX: midX - winW / 2,
            startAnchorY: midY - winH / 2,
            startDist: dist,
        };
        this.dragId = null;
        this.tapCandidate = null;
        this.lastClick = null;
        this.lastTap = null;
    }
    onPointerMove(e) {
        const p = this.pointers.get(e.pointerId);
        if (!p)
            return;
        const pos = this.toDevice(e.clientX, e.clientY);
        p.x = pos.x;
        p.y = pos.y;
        if (this.helpOpen || this.promptOpen)
            return;
        if (this.pinch) {
            if (!this.dims)
                return;
            const pair = this.pointerPair();
            if (pair.length < 2)
                return;
            const a = pair[0][1];
            const b = pair[1][1];
            if (!(this.pinch.startDist > 0))
                return;
            const dist = Math.hypot(a.x - b.x, a.y - b.y);
            const factor = dist / this.pinch.startDist;
            const midX = (a.x + b.x) / 2;
            const midY = (a.y + b.y) / 2;
            const winW = this.canvas.width;
            const winH = this.canvas.height;
            this.view.pinchFrom(this.pinch.startMode, this.pinch.startScale, this.pinch.startPanX, this.pinch.startPanY, this.pinch.startAnchorX, this.pinch.startAnchorY, midX - winW / 2, midY - winH / 2, factor, this.dims.w, this.dims.h, winW, winH, this.allowUpscale());
            this.draw();
            return;
        }
        if (this.dragId === e.pointerId && this.dims && this.displayedBitmap) {
            const dx = pos.x - this.dragLastX;
            const dy = pos.y - this.dragLastY;
            this.dragLastX = pos.x;
            this.dragLastY = pos.y;
            if (this.gestureStartId === e.pointerId) {
                const tol = this.clickTolerance();
                if (Math.hypot(pos.x - this.gestureStartX, pos.y - this.gestureStartY) > tol) {
                    this.lastClick = null;
                    this.tapCandidate = null;
                }
            }
            if ((dx !== 0 || dy !== 0) && this.view.mode !== 'fit') {
                this.view.panBy(dx, dy, this.dims.w, this.dims.h, this.canvas.width, this.canvas.height, this.allowUpscale());
                this.draw();
            }
        }
    }
    onPointerUp(e) {
        const p = this.pointers.get(e.pointerId);
        if (!p)
            return;
        try {
            if (this.canvas.hasPointerCapture(e.pointerId))
                this.canvas.releasePointerCapture(e.pointerId);
        }
        catch {
            // Ignore capture-release errors.
        }
        const pos = this.toDevice(e.clientX, e.clientY);
        p.x = pos.x;
        p.y = pos.y;
        const now = performance.now();
        this.pointers.delete(e.pointerId);
        if (this.pinch) {
            const rest = this.pointerPair();
            this.pinch = null;
            this.tapCandidate = null;
            this.lastTap = null;
            this.lastClick = null;
            if (rest.length === 1) {
                const rid = rest[0][0];
                const rp = rest[0][1];
                this.dragId = rid;
                this.dragLastX = rp.x;
                this.dragLastY = rp.y;
                this.gestureStartId = null;
            }
            else {
                this.dragId = null;
            }
            this.updateCursor();
            return;
        }
        if (this.dragId === e.pointerId) {
            this.dragId = null;
            const tap = this.tapCandidate;
            if (p.pointerType !== 'mouse' &&
                tap !== null &&
                tap.id === e.pointerId &&
                this.gestureStartId === e.pointerId) {
                const dt = now - tap.time;
                const tol = this.clickTolerance();
                if (dt >= 0 && dt <= DOUBLE_CLICK_WINDOW && Math.hypot(pos.x - tap.x, pos.y - tap.y) <= tol) {
                    this.lastTap = { time: now, x: tap.x, y: tap.y };
                }
            }
            this.tapCandidate = null;
        }
        if (this.pointers.size === 0) {
            this.gestureStartId = null;
        }
        this.updateCursor();
    }
    onPointerCancel(e) {
        const p = this.pointers.get(e.pointerId);
        if (!p)
            return;
        try {
            if (this.canvas.hasPointerCapture(e.pointerId))
                this.canvas.releasePointerCapture(e.pointerId);
        }
        catch {
            // Ignore capture-release errors.
        }
        this.pointers.delete(e.pointerId);
        if (this.tapCandidate && this.tapCandidate.id === e.pointerId)
            this.tapCandidate = null;
        if (this.pinch) {
            const rest = this.pointerPair();
            this.pinch = null;
            if (rest.length === 1) {
                const rid = rest[0][0];
                const rp = rest[0][1];
                this.dragId = rid;
                this.dragLastX = rp.x;
                this.dragLastY = rp.y;
                this.gestureStartId = null;
            }
            else {
                this.dragId = null;
            }
        }
        else if (this.dragId === e.pointerId) {
            this.dragId = null;
        }
        if (this.pointers.size === 0) {
            this.gestureStartId = null;
            this.dragId = null;
            this.tapCandidate = null;
        }
        this.updateCursor();
    }
    onWheel(e) {
        if (this.authBlocked || this.helpOpen || this.promptOpen || !this.state)
            return;
        if (e.ctrlKey || e.metaKey || e.altKey)
            return;
        const st = this.state;
        if (!st.current)
            return;
        const now = performance.now();
        const dx = normalizeWheelDelta(e.deltaX, e.deltaMode);
        const dy = normalizeWheelDelta(e.deltaY, e.deltaMode);
        if (dx === 0 && dy === 0)
            return;
        e.preventDefault();
        if (this.lastScrollAt > 0 && now - this.lastScrollAt > WHEEL_IDLE_GAP) {
            this.scrollAccumX = 0;
            this.scrollAccumY = 0;
            this.zoomAccumY = 0;
        }
        this.lastScrollAt = now;
        if (this.view.mode !== 'fit') {
            if (!this.displayedBitmap || !this.dims)
                return;
            const pos = this.toDevice(e.clientX, e.clientY);
            const winW = this.canvas.width;
            const winH = this.canvas.height;
            let steps = 0;
            if (dy !== 0) {
                this.zoomAccumY += dy;
                while (this.zoomAccumY <= -WHEEL_THRESHOLD && steps < 4) {
                    this.zoomAccumY += WHEEL_THRESHOLD;
                    this.zoomAtPointer(pos.x, pos.y, true);
                    steps++;
                }
                while (this.zoomAccumY >= WHEEL_THRESHOLD && steps < 4) {
                    this.zoomAccumY -= WHEEL_THRESHOLD;
                    this.zoomAtPointer(pos.x, pos.y, false);
                    steps++;
                }
                if (steps > 0)
                    this.showZoomToast();
            }
            if (dx !== 0 && this.displayedBitmap && this.dims && this.isZoomMode()) {
                this.view.panBy(-dx * this.dpr, 0, this.dims.w, this.dims.h, winW, winH, this.allowUpscale());
                this.draw();
            }
            return;
        }
        // Fit mode: wheel navigates between images.
        if (this.lastNavAt > 0 && now - this.lastNavAt < WHEEL_NAV_COOLDOWN) {
            this.scrollAccumX = 0;
            this.scrollAccumY = 0;
            return;
        }
        this.scrollAccumX += dx;
        this.scrollAccumY += dy;
        const dominantY = Math.abs(this.scrollAccumY) >= Math.abs(this.scrollAccumX);
        const val = dominantY ? this.scrollAccumY : this.scrollAccumX;
        if (Math.abs(val) < WHEEL_THRESHOLD)
            return;
        const dir = val > 0 ? 1 : -1;
        this.scrollAccumX = 0;
        this.scrollAccumY = 0;
        this.lastNavAt = now;
        this.resetPointerGesture();
        void this.navigate(dir);
    }
}
const app = new App();
void app.boot();
