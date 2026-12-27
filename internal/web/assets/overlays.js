// DOM overlay manager: boot/auth screen, info panel, centre states, toast,
// help overlay, open-directory prompt, and the auto-hiding toolbar.
const HELP_SECTIONS = [
    {
        heading: 'NAVIGATION',
        rows: [
            ['← / →', 'Previous / next image'],
            ['Space', 'Next image'],
            ['Home / End', 'First / last image in sorted order'],
            ['r', 'Toggle random order'],
            ['t', 'Cycle ctime order: newest → oldest → off'],
        ],
    },
    {
        heading: 'VIEW',
        rows: [
            ['+ / = / -', 'Zoom in / zoom out'],
            ['0', 'Fit to window (leaves zoom)'],
            ['1', 'Actual pixels (1:1)'],
            ['h j k l', 'Pan while zoomed'],
            ['Shift + arrows', 'Pan while zoomed'],
            ['[  /  ]', 'Rotate 90° left / right'],
            ['\\', 'Rotate 180°'],
            ['f / F11', 'Toggle fullscreen (browser F11 may be reserved)'],
            ['Esc', 'Close overlay / leave fullscreen'],
        ],
    },
    {
        heading: 'MOUSE & TOUCH',
        rows: [
            ['Wheel (Fit)', 'Previous / next image'],
            ['Wheel (zoom)', 'Zoom around the pointer'],
            ['Drag / one-finger', 'Pan the zoomed image'],
            ['Pinch', 'Zoom around the midpoint'],
            ['Double-click / double-tap', 'Toggle Fit / 1:1'],
        ],
    },
    {
        heading: 'OVERLAYS & FILES',
        rows: [
            ['i', 'Toggle info overlay'],
            ['o', 'Open a folder (recents + completion)'],
            ['F5', 'Rescan current folder'],
            ['?', 'Toggle this help'],
        ],
    },
];
function requireEl(id) {
    const node = document.getElementById(id);
    if (!node)
        throw new Error(`Spixr: missing element #${id}`);
    return node;
}
const TOAST_TTL_NORMAL = 2300;
const TOAST_TTL_ERROR = 4200;
const TOOLBAR_IDLE_MS = 3000;
export class Overlays {
    appEl = requireEl('app');
    bootEl = requireEl('boot');
    canvas = requireEl('view');
    helpEl = requireEl('help');
    promptEl = requireEl('prompt');
    promptInput = requireEl('prompt-input');
    toolbarEl = requireEl('toolbar');
    promptPanel = requireEl('prompt-panel');
    promptSub = requireEl('prompt-sub');
    promptErrorEl = requireEl('prompt-error');
    promptSuggestEl = requireEl('prompt-suggest');
    promptSectionEl = requireEl('prompt-section');
    promptRowsEl = requireEl('prompt-rows');
    promptHint1 = requireEl('prompt-hint1');
    promptHint2 = requireEl('prompt-hint2');
    infoEl = requireEl('info');
    infoName = requireEl('info-name');
    infoDir = requireEl('info-dir');
    infoOrder = requireEl('info-order');
    infoGeo = requireEl('info-geo');
    infoZoom = requireEl('info-zoom');
    infoFile = requireEl('info-file');
    centerEl = requireEl('center');
    centerTitle = requireEl('center-title');
    centerFolder = requireEl('center-folder');
    centerDetail = requireEl('center-detail');
    centerHint = requireEl('center-hint');
    centerSubhint = requireEl('center-subhint');
    toastEl = requireEl('toast');
    bootTitle = requireEl('boot-title');
    bootDetail = requireEl('boot-detail');
    bootHint = requireEl('boot-hint');
    bootRetry = requireEl('boot-retry');
    toastTimer = null;
    toolbarTimer = null;
    coarseQuery;
    touchMode;
    acceptHandler = () => { };
    commandHandler = () => { };
    scrimHandler = () => { };
    retryHandler = () => { };
    constructor() {
        this.buildHelp();
        this.coarseQuery = window.matchMedia('(pointer: coarse)');
        this.touchMode = this.coarseQuery.matches;
        document.body.classList.toggle('touch', this.touchMode);
        const onCoarseChange = () => {
            this.touchMode = this.coarseQuery.matches;
            document.body.classList.toggle('touch', this.touchMode);
            this.wakeToolbar();
        };
        this.coarseQuery.addEventListener('change', onCoarseChange);
        this.bootRetry.addEventListener('click', () => {
            this.bootRetry.blur();
            this.retryHandler();
        });
        this.helpEl.addEventListener('click', (e) => {
            if (e.target === this.helpEl)
                this.scrimHandler('help');
        });
        this.promptEl.addEventListener('click', (e) => {
            const target = e.target;
            if (target === this.promptEl) {
                this.scrimHandler('prompt');
                return;
            }
            // Clicking non-interactive parts of the prompt panel keeps the input focused.
            if (target && this.promptPanel.contains(target) && target !== this.promptInput) {
                if (!this.promptRowsEl.contains(target) && target !== this.promptErrorEl) {
                    this.focusPromptInput();
                }
            }
        });
    }
    setRetryHandler(cb) {
        this.retryHandler = cb;
    }
    setScrimHandler(cb) {
        this.scrimHandler = cb;
    }
    setPromptAcceptHandler(cb) {
        this.acceptHandler = cb;
    }
    setCommandHandler(cb) {
        this.commandHandler = cb;
        this.toolbarEl.querySelectorAll('button[data-cmd]').forEach((btn) => {
            btn.addEventListener('mousedown', (e) => {
                // Keep keyboard focus on the viewer rather than stealing it.
                e.preventDefault();
            });
            btn.addEventListener('click', () => {
                const cmd = btn.dataset.cmd ?? '';
                btn.blur();
                this.commandHandler(cmd);
            });
        });
    }
    // --- Boot / app visibility ------------------------------------------------
    showBoot(title, detail, hint, retry) {
        this.bootTitle.textContent = title;
        this.bootDetail.textContent = detail;
        this.bootHint.textContent = hint;
        this.bootHint.hidden = hint.length === 0;
        this.bootRetry.hidden = !retry;
        this.bootEl.hidden = false;
    }
    hideBoot() {
        this.bootEl.hidden = true;
    }
    hideApp() {
        this.appEl.hidden = true;
    }
    showApp() {
        this.appEl.hidden = false;
    }
    // --- Toast ----------------------------------------------------------------
    toast(text, isError) {
        if (this.toastTimer !== null) {
            window.clearTimeout(this.toastTimer);
            this.toastTimer = null;
        }
        this.toastEl.textContent = text;
        this.toastEl.classList.toggle('error', isError);
        this.toastEl.hidden = false;
        const ttl = isError ? TOAST_TTL_ERROR : TOAST_TTL_NORMAL;
        this.toastTimer = window.setTimeout(() => {
            this.toastTimer = null;
            this.toastEl.hidden = true;
        }, ttl);
    }
    // --- Info overlay ---------------------------------------------------------
    setInfo(lines) {
        if (!lines) {
            this.infoEl.hidden = true;
            return;
        }
        this.infoName.textContent = lines.name;
        this.infoDir.textContent = lines.dir;
        this.infoOrder.textContent = lines.order;
        this.infoGeo.textContent = lines.geo;
        this.infoZoom.textContent = lines.zoom;
        this.infoFile.textContent = lines.file;
        this.infoEl.hidden = false;
    }
    // --- Centre states (empty / all failed / loading) -------------------------
    setCenterEmpty(folder) {
        this.centerEl.hidden = false;
        this.centerEl.classList.remove('loading');
        this.centerTitle.textContent = 'No images found';
        this.centerFolder.textContent = folder;
        this.centerFolder.hidden = false;
        this.centerDetail.textContent = 'Supported formats: JPEG, PNG, WebP, BMP, TIFF, GIF';
        this.centerDetail.hidden = false;
        this.centerHint.hidden = false;
        this.centerSubhint.hidden = false;
    }
    setCenterFailed(folder, firstError) {
        this.centerEl.hidden = false;
        this.centerEl.classList.remove('loading');
        this.centerTitle.textContent = 'No viewable images';
        this.centerFolder.textContent = folder;
        this.centerFolder.hidden = false;
        this.centerDetail.textContent = `First error: ${firstError}`;
        this.centerDetail.hidden = false;
        this.centerHint.hidden = false;
        this.centerSubhint.hidden = false;
    }
    setCenterLoading(name) {
        this.centerEl.hidden = false;
        this.centerEl.classList.add('loading');
        this.centerTitle.textContent = name;
        this.centerFolder.hidden = true;
        this.centerDetail.textContent = 'Loading…';
        this.centerDetail.hidden = false;
        this.centerHint.hidden = true;
        this.centerSubhint.hidden = true;
    }
    hideCenter() {
        this.centerEl.hidden = true;
    }
    // --- Help overlay ---------------------------------------------------------
    buildHelp() {
        const body = requireEl('help-body');
        for (const section of HELP_SECTIONS) {
            const heading = document.createElement('div');
            heading.className = 'help-heading';
            heading.textContent = section.heading;
            body.appendChild(heading);
            for (const [key, desc] of section.rows) {
                const row = document.createElement('div');
                row.className = 'help-row';
                const k = document.createElement('span');
                k.className = 'help-key';
                k.textContent = key;
                const d = document.createElement('span');
                d.className = 'help-desc';
                d.textContent = desc;
                row.append(k, d);
                body.appendChild(row);
            }
        }
    }
    setHelpOpen(open) {
        this.helpEl.hidden = !open;
    }
    // --- Prompt overlay -------------------------------------------------------
    setPromptOpen(open) {
        this.promptEl.hidden = !open;
    }
    setPromptSubtitle(folder) {
        this.promptSub.textContent = `Current folder: ${folder}`;
    }
    setPromptInputValue(value) {
        this.promptInput.value = value;
        try {
            this.promptInput.setSelectionRange(value.length, value.length);
        }
        catch {
            // Some input types (or detached inputs) do not support selection ranges.
        }
    }
    promptInputValue() {
        return this.promptInput.value;
    }
    focusPromptInput() {
        try {
            this.promptInput.focus({ preventScroll: true });
        }
        catch {
            this.promptInput.focus();
        }
    }
    renderPrompt(args) {
        const input = this.promptInput.value;
        const emptyInput = input.trim() === '';
        const sugs = args.suggestions;
        const hasSugs = sugs.length > 0;
        let selected = args.selected;
        if (selected < 0 || selected >= sugs.length)
            selected = 0;
        this.promptRowsEl.textContent = '';
        if (hasSugs) {
            this.promptSuggestEl.hidden = false;
            this.promptSectionEl.textContent = emptyInput ? 'RECENT FOLDERS' : 'FOLDER COMPLETIONS';
            sugs.forEach((s, i) => {
                const row = document.createElement('button');
                row.type = 'button';
                row.className = i === selected ? 'prompt-row selected' : 'prompt-row';
                row.setAttribute('role', 'option');
                row.setAttribute('aria-selected', i === selected ? 'true' : 'false');
                row.textContent = s.label;
                row.title = s.text;
                row.addEventListener('mousedown', (e) => {
                    e.preventDefault();
                });
                row.addEventListener('click', () => {
                    this.acceptHandler(i);
                });
                this.promptRowsEl.appendChild(row);
            });
        }
        else {
            this.promptSuggestEl.hidden = true;
        }
        let h1;
        let h2;
        if (hasSugs && emptyInput) {
            h1 = 'Enter open selected  ·  Tab fill  ·  ↑/↓ select  ·  Esc cancel';
            h2 = 'Ctrl+U clears input  ·  Ctrl+V pastes';
        }
        else if (hasSugs) {
            h1 = 'Tab complete  ·  ↑/↓ select  ·  Enter open typed path  ·  Esc cancel';
            h2 = 'Ctrl+U clears  ·  Ctrl+V pastes  ·  relative paths resolve against the current folder';
        }
        else {
            h1 = 'Enter open  ·  Esc cancel  ·  Ctrl+U clear';
            h2 = 'Relative paths resolve against the current folder. ~ and absolute paths work too.';
        }
        this.promptHint1.textContent = h1;
        this.promptHint2.textContent = h2;
        if (args.error.length > 0) {
            this.promptErrorEl.textContent = args.error;
            this.promptErrorEl.hidden = false;
        }
        else {
            this.promptErrorEl.textContent = '';
            this.promptErrorEl.hidden = true;
        }
    }
    // --- Toolbar --------------------------------------------------------------
    wakeToolbar() {
        if (this.toolbarTimer !== null) {
            window.clearTimeout(this.toolbarTimer);
            this.toolbarTimer = null;
        }
        this.toolbarEl.classList.remove('idle');
        if (this.touchMode)
            return;
        this.toolbarTimer = window.setTimeout(() => {
            this.toolbarTimer = null;
            if (!this.touchMode)
                this.toolbarEl.classList.add('idle');
        }, TOOLBAR_IDLE_MS);
    }
    blurActiveElement() {
        const active = document.activeElement;
        if (active instanceof HTMLElement && active !== document.body)
            active.blur();
    }
}
