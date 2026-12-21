// Canvas renderer: background, checkerboard, and the transformed image.
//
// All geometry is computed in device pixels (canvas backing store), so 1:1
// maps one image pixel to one device pixel regardless of devicePixelRatio.

import type { DecodedImage } from './cache.js';
import { DEFAULT_BACKGROUND, WHITE, blendColor, parseColor, rgbCss } from './format.js';
import type { RGB } from './format.js';
import { rotatedSize } from './view.js';
import type { ViewState } from './view.js';

export interface RenderSettings {
  resample: string;
  fit_upscale: boolean;
  background: string;
}

export interface RenderInput {
  bitmap: DecodedImage | null;
  imgW: number;
  imgH: number;
  view: ViewState;
  settings: RenderSettings;
}

interface CheckerCache {
  key: string;
  pattern: CanvasPattern;
}

export class Renderer {
  private readonly canvas: HTMLCanvasElement;
  private readonly ctx: CanvasRenderingContext2D;
  private checker: CheckerCache | null = null;

  constructor(canvas: HTMLCanvasElement) {
    this.canvas = canvas;
    const ctx = canvas.getContext('2d', { alpha: false });
    if (!ctx) throw new Error('Spixr: 2D canvas is not available');
    this.ctx = ctx;
  }

  draw(input: RenderInput): void {
    const ctx = this.ctx;
    const winW = this.canvas.width;
    const winH = this.canvas.height;
    const bg = parseColor(input.settings.background, DEFAULT_BACKGROUND);

    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.globalAlpha = 1;
    ctx.fillStyle = rgbCss(bg);
    ctx.fillRect(0, 0, winW, winH);

    const { bitmap, imgW, imgH, view } = input;
    if (!bitmap || !(imgW > 0) || !(imgH > 0) || !(winW > 0) || !(winH > 0)) return;

    const allowUpscale = !!input.settings.fit_upscale;
    view.clampPan(imgW, imgH, winW, winH, allowUpscale);
    const scale = view.scale(imgW, imgH, winW, winH, allowUpscale);
    if (!(scale > 0) || !Number.isFinite(scale)) return;

    const eff = rotatedSize(imgW, imgH, view.rotation);
    const cx = winW / 2 + view.panX;
    const cy = winH / 2 + view.panY;
    const dispW = Math.round(eff.w * scale);
    const dispH = Math.round(eff.h * scale);
    const rectX = Math.round(cx - dispW / 2);
    const rectY = Math.round(cy - dispH / 2);

    // Subtle checkerboard behind the image rectangle (visible for transparency).
    this.drawChecker(rectX, rectY, dispW, dispH, winW, winH, bg);

    let smoothing: boolean;
    switch (input.settings.resample) {
      case 'linear':
        smoothing = true;
        break;
      case 'nearest':
        smoothing = false;
        break;
      default:
        // auto: crisp pixels when zoomed in well past native size
        smoothing = scale < 2.0;
        break;
    }

    ctx.save();
    ctx.translate(cx, cy);
    ctx.rotate((view.rotation * Math.PI) / 180);
    ctx.scale(scale, scale);
    ctx.imageSmoothingEnabled = smoothing;
    ctx.drawImage(bitmap, -imgW / 2, -imgH / 2, imgW, imgH);
    ctx.restore();
  }

  private drawChecker(
    rectX: number,
    rectY: number,
    rectW: number,
    rectH: number,
    winW: number,
    winH: number,
    bg: RGB,
  ): void {
    const x0 = Math.max(0, rectX);
    const y0 = Math.max(0, rectY);
    const x1 = Math.min(winW, rectX + rectW);
    const y1 = Math.min(winH, rectY + rectH);
    if (x1 <= x0 || y1 <= y0) return;

    const ctx = this.ctx;
    const clientWidth = this.canvas.clientWidth;
    const dpr = clientWidth > 0 ? this.canvas.width / clientWidth : window.devicePixelRatio || 1;
    const cell = Math.max(4, Math.round(10 * dpr));
    const key = `${bg.r},${bg.g},${bg.b}|${cell}`;

    if (!this.checker || this.checker.key !== key) {
      const tile = document.createElement('canvas');
      tile.width = cell * 2;
      tile.height = cell * 2;
      const tctx = tile.getContext('2d');
      if (!tctx) return;
      const colA = blendColor(bg, WHITE, 0.085);
      const colB = blendColor(bg, WHITE, 0.03);
      tctx.fillStyle = rgbCss(colA);
      tctx.fillRect(0, 0, tile.width, tile.height);
      tctx.fillStyle = rgbCss(colB);
      tctx.fillRect(cell, 0, cell, cell);
      tctx.fillRect(0, cell, cell, cell);
      const pattern = ctx.createPattern(tile, 'repeat');
      if (!pattern) return;
      this.checker = { key, pattern };
    }

    ctx.save();
    ctx.beginPath();
    ctx.rect(x0, y0, x1 - x0, y1 - y0);
    ctx.clip();
    // Anchor the checker cells to the top-left corner of the image rectangle.
    ctx.translate(rectX, rectY);
    ctx.fillStyle = this.checker.pattern;
    ctx.fillRect(x0 - rectX, y0 - rectY, x1 - x0, y1 - y0);
    ctx.restore();
  }
}
