// Pure formatting and colour helpers shared by the Spixr web frontend.
export const DEFAULT_BACKGROUND = { r: 0x12, g: 0x14, b: 0x1a };
export const WHITE = { r: 0xff, g: 0xff, b: 0xff };
/** Parses "#rgb" or "#rrggbb"; returns the fallback for anything else. */
export function parseColor(hex, fallback = DEFAULT_BACKGROUND) {
    let s = hex.trim();
    if (!s.startsWith('#'))
        return fallback;
    s = s.slice(1);
    if (s.length === 3) {
        s = `${s[0]}${s[0]}${s[1]}${s[1]}${s[2]}${s[2]}`;
    }
    if (s.length !== 6 || !/^[0-9a-fA-F]{6}$/.test(s))
        return fallback;
    const v = parseInt(s, 16);
    return { r: (v >> 16) & 0xff, g: (v >> 8) & 0xff, b: v & 0xff };
}
export function blendColor(dst, src, t) {
    const clamped = t < 0 ? 0 : t > 1 ? 1 : t;
    const mix = (a, b) => Math.round(a + (b - a) * clamped);
    return {
        r: mix(dst.r, src.r),
        g: mix(dst.g, src.g),
        b: mix(dst.b, src.b),
    };
}
export function rgbCss(c) {
    return `rgb(${c.r}, ${c.g}, ${c.b})`;
}
export function formatBytes(bytes) {
    let n = bytes;
    if (!Number.isFinite(n) || n < 0)
        n = 0;
    n = Math.floor(n);
    const unit = 1024;
    if (n < unit)
        return `${n} B`;
    const units = 'KMGTPE';
    let div = unit;
    let exp = 0;
    while (exp < units.length - 1 && n / div >= unit) {
        div *= unit;
        exp++;
    }
    return `${(n / div).toFixed(1)} ${units[exp]}B`;
}
export function imageCount(n) {
    if (n === 1)
        return '1 image';
    return `${n} images`;
}
export function sortDisplayName(sortBy) {
    switch (sortBy) {
        case 'ctime':
            return 'ctime order (newest saved first)';
        case 'ctime-oldest':
            return 'ctime order (oldest saved first)';
        case 'modified':
            return 'modified-time order (newest first)';
        case 'size':
            return 'size order (largest first)';
        case 'name':
            return 'name order';
        default:
            return 'natural order';
    }
}
export function orderDescription(current, order) {
    if (order.mode === 'random') {
        return `Random order  ·  ${imageCount(current.count)}  ·  sorted #${current.index}`;
    }
    return `Image ${current.index} of ${current.count}  ·  ${sortDisplayName(order.sort)}`;
}
export function navToastText(current, order) {
    if (order.mode === 'random') {
        return `${current.name}  ·  random  ·  ${imageCount(current.count)}`;
    }
    return `${current.name}  ·  ${current.index} / ${current.count}`;
}
/** "Fit (x%)", "1:1 (100%)", or "x%" for the info overlay and toasts. */
export function zoomLabel(mode, percent) {
    switch (mode) {
        case 'fit':
            return `Fit (${percent}%)`;
        case 'actual':
            return '1:1 (100%)';
        default:
            return `${percent}%`;
    }
}
