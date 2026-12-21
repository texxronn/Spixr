// Pure zoom, pan, and rotation state machine for the Spixr web viewer.
//
// All sizes, offsets, and scales are expressed in device pixels (the canvas
// backing store). Rotation is measured in degrees clockwise and never touches
// image pixels. This is a direct port of the desktop internal/view package.

export type ViewMode = 'fit' | 'actual' | 'manual';

export const ZOOM_STEP = 1.25;
export const MIN_ZOOM = 0.05;
export const MAX_ZOOM = 16.0;
export const ZOOM_EPSILON = 1e-9;

export interface Size {
  readonly w: number;
  readonly h: number;
}

export function normalizeRotation(deg: number): number {
  if (!Number.isFinite(deg)) return 0;
  let r = deg % 360;
  if (r < 0) r += 360;
  return ((Math.trunc((r + 45) / 90) * 90) % 360 + 360) % 360;
}

export function rotatedSize(w: number, h: number, rotation: number): Size {
  switch (normalizeRotation(rotation)) {
    case 90:
    case 270:
      return { w: h, h: w };
    default:
      return { w, h };
  }
}

export function fitScale(
  imgW: number,
  imgH: number,
  winW: number,
  winH: number,
  allowUpscale: boolean,
): number {
  if (!(imgW > 0 && imgH > 0 && winW > 0 && winH > 0)) return 1.0;
  let scale = Math.min(winW / imgW, winH / imgH);
  if (!allowUpscale && scale > 1.0) scale = 1.0;
  return scale;
}

export function clampFloat(v: number, lo: number, hi: number): number {
  if (Number.isNaN(v) || v < lo) return lo;
  if (v > hi) return hi;
  return v;
}

export function atOrBelow(a: number, b: number, eps: number): boolean {
  if (a <= b) return true;
  return a - b <= eps * Math.max(Math.abs(a), Math.abs(b));
}

function isFiniteNumber(v: number): boolean {
  return Number.isFinite(v);
}

function sanitizeAnchor(v: number): number {
  return isFiniteNumber(v) ? v : 0;
}

function panLimit(extent: number, scale: number, viewport: number): number {
  if (!(extent > 0) || !(viewport > 0) || !(scale > 0) || !isFiniteNumber(scale)) return 0;
  const display = extent * scale;
  const overflow = display - viewport;
  const tol = ZOOM_EPSILON * Math.max(display, viewport);
  if (!(overflow > tol)) return 0;
  return overflow / 2;
}

function clampPanValue(v: number, limit: number): number {
  if (!(limit > 0) || Number.isNaN(v)) return 0;
  if (v > limit) return limit;
  if (v < -limit) return -limit;
  return v;
}

/** Zoom, pan, and rotation state for one displayed image. */
export class ViewState {
  mode: ViewMode = 'fit';
  /** Manual only: device pixels per image pixel. */
  zoom = 0;
  /** Screen-space offset of the image centre from the viewport centre (device px). */
  panX = 0;
  panY = 0;
  /** Clockwise rotation in {0, 90, 180, 270}. */
  rotation = 0;

  effectiveSize(imgW: number, imgH: number): Size {
    return rotatedSize(imgW, imgH, this.rotation);
  }

  scale(
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): number {
    const eff = this.effectiveSize(imgW, imgH);
    const fit = fitScale(eff.w, eff.h, winW, winH, allowUpscale);
    switch (this.mode) {
      case 'actual':
        return 1.0;
      case 'manual':
        return clampFloat(this.zoom, Math.min(fit, 1.0), MAX_ZOOM);
      default:
        return fit;
    }
  }

  fitToWindow(): void {
    this.mode = 'fit';
    this.panX = 0;
    this.panY = 0;
    if (!isFiniteNumber(this.zoom)) this.zoom = 0;
  }

  actualPixels(): void {
    this.mode = 'actual';
    this.panX = 0;
    this.panY = 0;
    if (!isFiniteNumber(this.zoom)) this.zoom = 0;
  }

  zoomIn(
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    this.zoomInAt(0, 0, imgW, imgH, winW, winH, allowUpscale);
  }

  zoomInAt(
    anchorX: number,
    anchorY: number,
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    anchorX = sanitizeAnchor(anchorX);
    anchorY = sanitizeAnchor(anchorY);
    this.sanitizeStored(imgW, imgH, winW, winH, allowUpscale);
    const cur = this.scale(imgW, imgH, winW, winH, allowUpscale);
    if (cur >= MAX_ZOOM) {
      if (this.mode === 'manual') this.zoom = MAX_ZOOM;
      this.clampPan(imgW, imgH, winW, winH, allowUpscale);
      return;
    }
    let next = cur * ZOOM_STEP;
    if (next <= cur) next = cur + Math.max(Math.abs(cur), 1) * 2.220446049250313e-16;
    if (next > MAX_ZOOM) next = MAX_ZOOM;
    if (next <= cur) {
      this.clampPan(imgW, imgH, winW, winH, allowUpscale);
      return;
    }
    this.mode = 'manual';
    this.zoom = next;
    this.zoomPanToAnchor(anchorX, anchorY, next / cur);
    this.clampPan(imgW, imgH, winW, winH, allowUpscale);
  }

  zoomOut(
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    this.zoomOutAt(0, 0, imgW, imgH, winW, winH, allowUpscale);
  }

  zoomOutAt(
    anchorX: number,
    anchorY: number,
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    anchorX = sanitizeAnchor(anchorX);
    anchorY = sanitizeAnchor(anchorY);
    this.sanitizeStored(imgW, imgH, winW, winH, allowUpscale);
    const eff = this.effectiveSize(imgW, imgH);
    const fit = fitScale(eff.w, eff.h, winW, winH, allowUpscale);
    if (this.mode === 'fit') {
      this.panX = 0;
      this.panY = 0;
      return;
    }
    const cur = this.scale(imgW, imgH, winW, winH, allowUpscale);
    let next = cur / ZOOM_STEP;
    if (!(next < cur)) {
      if (this.mode === 'manual') this.zoom = cur;
      this.clampPan(imgW, imgH, winW, winH, allowUpscale);
      return;
    }
    if (fit <= 1 && atOrBelow(next, fit, ZOOM_EPSILON)) {
      this.mode = 'fit';
      this.panX = 0;
      this.panY = 0;
      return;
    }
    const minManual = Math.min(fit, 1.0);
    if (next < minManual) next = minManual;
    if (next >= cur) {
      if (this.mode === 'manual') this.zoom = cur;
      this.clampPan(imgW, imgH, winW, winH, allowUpscale);
      return;
    }
    this.mode = 'manual';
    this.zoom = next;
    this.zoomPanToAnchor(anchorX, anchorY, next / cur);
    this.clampPan(imgW, imgH, winW, winH, allowUpscale);
  }

  /**
   * Continuous zoom used by pinch gestures. The caller passes the gesture's
   * starting scale, pan, mode, and anchor (all relative to the viewport
   * centre), the current anchor, and the multiplicative factor.
   */
  pinchFrom(
    startMode: ViewMode,
    startScale: number,
    startPanX: number,
    startPanY: number,
    startAnchorX: number,
    startAnchorY: number,
    anchorX: number,
    anchorY: number,
    factor: number,
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    const eff = this.effectiveSize(imgW, imgH);
    const fit = fitScale(eff.w, eff.h, winW, winH, allowUpscale);
    const minManual = Math.min(fit, 1.0);
    const cur = isFiniteNumber(startScale) && startScale > 0 ? startScale : fit;
    const safeFactor = isFiniteNumber(factor) && factor > 0 ? factor : 1;
    const next = clampFloat(cur * safeFactor, minManual, MAX_ZOOM);

    if (fit <= 1 && atOrBelow(next, fit, ZOOM_EPSILON)) {
      this.mode = 'fit';
      this.panX = 0;
      this.panY = 0;
      if (!isFiniteNumber(this.zoom)) this.zoom = 0;
      return;
    }
    if (startMode === 'fit' && !(next > cur)) {
      this.mode = 'fit';
      this.panX = 0;
      this.panY = 0;
      if (!isFiniteNumber(this.zoom)) this.zoom = 0;
      return;
    }
    if (next === cur) {
      // Back at the gesture's starting scale: restore the starting mode.
      this.mode = startMode;
      if (this.mode === 'manual') this.zoom = next;
      this.panX = startPanX;
      this.panY = startPanY;
      this.clampPan(imgW, imgH, winW, winH, allowUpscale);
      return;
    }
    const ratio = next / cur;
    this.mode = 'manual';
    this.zoom = next;
    this.panX = anchorX - ratio * (startAnchorX - startPanX);
    this.panY = anchorY - ratio * (startAnchorY - startPanY);
    this.clampPan(imgW, imgH, winW, winH, allowUpscale);
  }

  panBy(
    dx: number,
    dy: number,
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    this.sanitizeStored(imgW, imgH, winW, winH, allowUpscale);
    if (!Number.isNaN(dx)) this.panX += dx;
    if (!Number.isNaN(dy)) this.panY += dy;
    this.clampPan(imgW, imgH, winW, winH, allowUpscale);
  }

  clampPan(
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    this.sanitizeStored(imgW, imgH, winW, winH, allowUpscale);
    if (!(winW > 0) || !(winH > 0) || this.mode === 'fit') {
      this.panX = 0;
      this.panY = 0;
      return;
    }
    const eff = this.effectiveSize(imgW, imgH);
    const scale = this.scale(imgW, imgH, winW, winH, allowUpscale);
    this.panX = clampPanValue(this.panX, panLimit(eff.w, scale, winW));
    this.panY = clampPanValue(this.panY, panLimit(eff.h, scale, winH));
  }

  rotate(
    delta: number,
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    this.rotation = (normalizeRotation(this.rotation) + normalizeRotation(delta)) % 360;
    this.panX = 0;
    this.panY = 0;
    if (this.mode === 'manual') {
      const eff = this.effectiveSize(imgW, imgH);
      const fit = fitScale(eff.w, eff.h, winW, winH, allowUpscale);
      this.zoom = clampFloat(this.zoom, Math.min(fit, 1.0), MAX_ZOOM);
      return;
    }
    if (!isFiniteNumber(this.zoom)) this.zoom = 0;
  }

  /**
   * Reconciles the view with a server-side rotation change without resetting
   * zoom: Fit stays Fit, Actual stays 1:1, Manual zoom is kept and clamped to
   * the new fit bounds. Pan is reset when rotation changes and clamped
   * otherwise. Returns true when the rotation changed.
   */
  reconcile(
    rotation: number,
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): boolean {
    const rot = normalizeRotation(rotation);
    const changed = this.rotation !== rot;
    if (changed) {
      this.rotation = rot;
      this.panX = 0;
      this.panY = 0;
    }
    if (this.mode === 'manual') {
      const eff = this.effectiveSize(imgW, imgH);
      const fit = fitScale(eff.w, eff.h, winW, winH, allowUpscale);
      this.zoom = clampFloat(this.zoom, Math.min(fit, 1.0), MAX_ZOOM);
    } else if (!isFiniteNumber(this.zoom)) {
      this.zoom = 0;
    }
    if (this.mode === 'fit') {
      this.panX = 0;
      this.panY = 0;
    } else {
      this.clampPan(imgW, imgH, winW, winH, allowUpscale);
    }
    return changed;
  }

  private sanitizeStored(
    imgW: number,
    imgH: number,
    winW: number,
    winH: number,
    allowUpscale: boolean,
  ): void {
    if (isFiniteNumber(this.zoom)) return;
    if (this.mode === 'manual') {
      this.zoom = this.scale(imgW, imgH, winW, winH, allowUpscale);
      return;
    }
    this.zoom = 0;
  }

  private zoomPanToAnchor(anchorX: number, anchorY: number, ratio: number): void {
    this.panX = anchorX - (anchorX - this.panX) * ratio;
    this.panY = anchorY - (anchorY - this.panY) * ratio;
  }
}
