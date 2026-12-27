// DOM overlay manager: boot/auth screen, info panel, centre states, toast,
// help overlay, open-directory prompt, and the auto-hiding toolbar.

import type { Suggestion } from './types.js';

export interface InfoLines {
  name: string;
  dir: string;
  order: string;
  geo: string;
  zoom: string;
  file: string;
}

export interface PromptRenderArgs {
  suggestions: Suggestion[];
  selected: number;
  error: string;
}

interface HelpSection {
  heading: string;
  rows: Array<[string, string]>;
}

const HELP_SECTIONS: HelpSection[] = [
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

function requireEl<T extends HTMLElement>(id: string): T {
  const node = document.getElementById(id);
  if (!node) throw new Error(`Spixr: missing element #${id}`);
  return node as T;
}

const TOAST_TTL_NORMAL = 2300;
const TOAST_TTL_ERROR = 4200;
const TOOLBAR_IDLE_MS = 3000;

export class Overlays {
  readonly appEl = requireEl<HTMLDivElement>('app');
  readonly bootEl = requireEl<HTMLDivElement>('boot');
  readonly canvas = requireEl<HTMLCanvasElement>('view');
  readonly helpEl = requireEl<HTMLDivElement>('help');
  readonly promptEl = requireEl<HTMLDivElement>('prompt');
  readonly promptInput = requireEl<HTMLInputElement>('prompt-input');
  readonly toolbarEl = requireEl<HTMLElement>('toolbar');

  private readonly promptPanel = requireEl<HTMLDivElement>('prompt-panel');
  private readonly promptSub = requireEl<HTMLDivElement>('prompt-sub');
  private readonly promptErrorEl = requireEl<HTMLDivElement>('prompt-error');
  private readonly promptSuggestEl = requireEl<HTMLDivElement>('prompt-suggest');
  private readonly promptSectionEl = requireEl<HTMLDivElement>('prompt-section');
  private readonly promptRowsEl = requireEl<HTMLDivElement>('prompt-rows');
  private readonly promptHint1 = requireEl<HTMLDivElement>('prompt-hint1');
  private readonly promptHint2 = requireEl<HTMLDivElement>('prompt-hint2');

  private readonly infoEl = requireEl<HTMLDivElement>('info');
  private readonly infoName = requireEl<HTMLDivElement>('info-name');
  private readonly infoDir = requireEl<HTMLDivElement>('info-dir');
  private readonly infoOrder = requireEl<HTMLDivElement>('info-order');
  private readonly infoGeo = requireEl<HTMLDivElement>('info-geo');
  private readonly infoZoom = requireEl<HTMLDivElement>('info-zoom');
  private readonly infoFile = requireEl<HTMLDivElement>('info-file');

  private readonly centerEl = requireEl<HTMLDivElement>('center');
  private readonly centerTitle = requireEl<HTMLDivElement>('center-title');
  private readonly centerFolder = requireEl<HTMLDivElement>('center-folder');
  private readonly centerDetail = requireEl<HTMLDivElement>('center-detail');
  private readonly centerHint = requireEl<HTMLDivElement>('center-hint');
  private readonly centerSubhint = requireEl<HTMLDivElement>('center-subhint');

  private readonly toastEl = requireEl<HTMLDivElement>('toast');

  private readonly bootTitle = requireEl<HTMLDivElement>('boot-title');
  private readonly bootDetail = requireEl<HTMLDivElement>('boot-detail');
  private readonly bootHint = requireEl<HTMLDivElement>('boot-hint');
  private readonly bootRetry = requireEl<HTMLButtonElement>('boot-retry');

  private toastTimer: number | null = null;
  private toolbarTimer: number | null = null;
  private readonly coarseQuery: MediaQueryList;
  private touchMode: boolean;

  private acceptHandler: (index: number) => void = () => {};
  private commandHandler: (cmd: string) => void = () => {};
  private scrimHandler: (which: 'help' | 'prompt') => void = () => {};
  private retryHandler: () => void = () => {};

  constructor() {
    this.buildHelp();
    this.coarseQuery = window.matchMedia('(pointer: coarse)');
    this.touchMode = this.coarseQuery.matches;
    document.body.classList.toggle('touch', this.touchMode);
    const onCoarseChange = (): void => {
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
      if (e.target === this.helpEl) this.scrimHandler('help');
    });
    this.promptEl.addEventListener('click', (e) => {
      const target = e.target as Node | null;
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

  setRetryHandler(cb: () => void): void {
    this.retryHandler = cb;
  }

  setScrimHandler(cb: (which: 'help' | 'prompt') => void): void {
    this.scrimHandler = cb;
  }

  setPromptAcceptHandler(cb: (index: number) => void): void {
    this.acceptHandler = cb;
  }

  setCommandHandler(cb: (cmd: string) => void): void {
    this.commandHandler = cb;
    this.toolbarEl.querySelectorAll<HTMLButtonElement>('button[data-cmd]').forEach((btn) => {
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

  showBoot(title: string, detail: string, hint: string, retry: boolean): void {
    this.bootTitle.textContent = title;
    this.bootDetail.textContent = detail;
    this.bootHint.textContent = hint;
    this.bootHint.hidden = hint.length === 0;
    this.bootRetry.hidden = !retry;
    this.bootEl.hidden = false;
  }

  hideBoot(): void {
    this.bootEl.hidden = true;
  }

  hideApp(): void {
    this.appEl.hidden = true;
  }

  showApp(): void {
    this.appEl.hidden = false;
  }

  // --- Toast ----------------------------------------------------------------

  toast(text: string, isError: boolean): void {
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

  setInfo(lines: InfoLines | null): void {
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

  setCenterEmpty(folder: string): void {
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

  setCenterFailed(folder: string, firstError: string): void {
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

  setCenterLoading(name: string): void {
    this.centerEl.hidden = false;
    this.centerEl.classList.add('loading');
    this.centerTitle.textContent = name;
    this.centerFolder.hidden = true;
    this.centerDetail.textContent = 'Loading…';
    this.centerDetail.hidden = false;
    this.centerHint.hidden = true;
    this.centerSubhint.hidden = true;
  }

  hideCenter(): void {
    this.centerEl.hidden = true;
  }

  // --- Help overlay ---------------------------------------------------------

  private buildHelp(): void {
    const body = requireEl<HTMLDivElement>('help-body');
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

  setHelpOpen(open: boolean): void {
    this.helpEl.hidden = !open;
  }

  // --- Prompt overlay -------------------------------------------------------

  setPromptOpen(open: boolean): void {
    this.promptEl.hidden = !open;
  }

  setPromptSubtitle(folder: string): void {
    this.promptSub.textContent = `Current folder: ${folder}`;
  }

  setPromptInputValue(value: string): void {
    this.promptInput.value = value;
    try {
      this.promptInput.setSelectionRange(value.length, value.length);
    } catch {
      // Some input types (or detached inputs) do not support selection ranges.
    }
  }

  promptInputValue(): string {
    return this.promptInput.value;
  }

  focusPromptInput(): void {
    try {
      this.promptInput.focus({ preventScroll: true });
    } catch {
      this.promptInput.focus();
    }
  }

  renderPrompt(args: PromptRenderArgs): void {
    const input = this.promptInput.value;
    const emptyInput = input.trim() === '';
    const sugs = args.suggestions;
    const hasSugs = sugs.length > 0;
    let selected = args.selected;
    if (selected < 0 || selected >= sugs.length) selected = 0;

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
    } else {
      this.promptSuggestEl.hidden = true;
    }

    let h1: string;
    let h2: string;
    if (hasSugs && emptyInput) {
      h1 = 'Enter open selected  ·  Tab fill  ·  ↑/↓ select  ·  Esc cancel';
      h2 = 'Ctrl+U clears input  ·  Ctrl+V pastes';
    } else if (hasSugs) {
      h1 = 'Tab complete  ·  ↑/↓ select  ·  Enter open typed path  ·  Esc cancel';
      h2 = 'Ctrl+U clears  ·  Ctrl+V pastes  ·  relative paths resolve against the current folder';
    } else {
      h1 = 'Enter open  ·  Esc cancel  ·  Ctrl+U clear';
      h2 = 'Relative paths resolve against the current folder. ~ and absolute paths work too.';
    }
    this.promptHint1.textContent = h1;
    this.promptHint2.textContent = h2;

    if (args.error.length > 0) {
      this.promptErrorEl.textContent = args.error;
      this.promptErrorEl.hidden = false;
    } else {
      this.promptErrorEl.textContent = '';
      this.promptErrorEl.hidden = true;
    }
  }

  // --- Toolbar --------------------------------------------------------------

  wakeToolbar(): void {
    if (this.toolbarTimer !== null) {
      window.clearTimeout(this.toolbarTimer);
      this.toolbarTimer = null;
    }
    this.toolbarEl.classList.remove('idle');
    if (this.touchMode) return;
    this.toolbarTimer = window.setTimeout(() => {
      this.toolbarTimer = null;
      if (!this.touchMode) this.toolbarEl.classList.add('idle');
    }, TOOLBAR_IDLE_MS);
  }

  blurActiveElement(): void {
    const active = document.activeElement;
    if (active instanceof HTMLElement && active !== document.body) active.blur();
  }
}
