// Browser-side image fetch, decode, and small LRU cache.

export type DecodedImage = ImageBitmap | HTMLImageElement;

export type ImageErrorKind = 'network' | 'http' | 'decode';

export class ImageLoadError extends Error {
  readonly kind: ImageErrorKind;
  readonly status: number | null;

  constructor(kind: ImageErrorKind, status: number | null, message: string) {
    super(message);
    this.name = 'ImageLoadError';
    this.kind = kind;
    this.status = status;
  }
}

export function imageWidth(img: DecodedImage): number {
  if (typeof HTMLImageElement !== 'undefined' && img instanceof HTMLImageElement) {
    return img.naturalWidth;
  }
  return img.width;
}

export function imageHeight(img: DecodedImage): number {
  if (typeof HTMLImageElement !== 'undefined' && img instanceof HTMLImageElement) {
    return img.naturalHeight;
  }
  return img.height;
}

export function closeImage(img: DecodedImage | null | undefined): void {
  if (!img) return;
  if (typeof HTMLImageElement !== 'undefined' && img instanceof HTMLImageElement) {
    // HTMLImageElements have no close(); drop the decoded reference.
    return;
  }
  try {
    const closable = img as { close?: () => void };
    if (typeof closable.close === 'function') closable.close();
  } catch {
    // Ignore close errors from already-closed bitmaps.
  }
}

async function decodeWithImageElement(blob: Blob): Promise<HTMLImageElement> {
  const url = URL.createObjectURL(blob);
  const img = new Image();
  img.decoding = 'async';
  try {
    await new Promise<void>((resolve, reject) => {
      img.onload = () => resolve();
      img.onerror = () => reject(new Error('image decode failed'));
      img.src = url;
    });
    if (typeof img.decode === 'function') {
      try {
        await img.decode();
      } catch {
        // onload already succeeded; decode() can reject on detached images.
      }
    }
    if (!(img.naturalWidth > 0) || !(img.naturalHeight > 0)) {
      throw new Error('decoded image has no dimensions');
    }
    return img;
  } finally {
    URL.revokeObjectURL(url);
  }
}

/** Decodes a blob into an EXIF-oriented bitmap or image element. */
export async function decodeImageBlob(blob: Blob): Promise<DecodedImage> {
  let bitmapError: unknown = null;
  if (typeof createImageBitmap === 'function') {
    try {
      return await createImageBitmap(blob, { imageOrientation: 'from-image' });
    } catch (err) {
      bitmapError = err;
    }
  }
  try {
    return await decodeWithImageElement(blob);
  } catch (err) {
    throw bitmapError ?? err;
  }
}

async function fetchAndDecode(url: string): Promise<DecodedImage> {
  let res: Response;
  try {
    res = await fetch(url, { credentials: 'same-origin', cache: 'no-store' });
  } catch {
    throw new ImageLoadError('network', null, 'network error');
  }
  if (!res.ok) {
    throw new ImageLoadError('http', res.status, `HTTP ${res.status}`);
  }
  let blob: Blob;
  try {
    blob = await res.blob();
  } catch {
    throw new ImageLoadError('network', null, 'network error');
  }
  try {
    return await decodeImageBlob(blob);
  } catch {
    throw new ImageLoadError('decode', null, 'could not decode image');
  }
}

interface CacheEntry {
  promise: Promise<DecodedImage>;
  image: DecodedImage | null;
  evicted: boolean;
}

/**
 * LRU cache keyed by image URL. Keeps roughly the current image plus its
 * neighbours; evicted ImageBitmaps are closed.
 */
export class ImageCache {
  private readonly entries = new Map<string, CacheEntry>();
  private readonly capacity: number;

  constructor(capacity = 4) {
    this.capacity = Math.max(1, capacity);
  }

  load(url: string, protect?: ReadonlySet<string>): Promise<DecodedImage> {
    const existing = this.entries.get(url);
    if (existing) {
      this.entries.delete(url);
      this.entries.set(url, existing);
      return existing.promise;
    }
    this.makeRoom(url, protect);
    let entry!: CacheEntry;
    const promise = fetchAndDecode(url).then(
      (img) => {
        if (entry.evicted) {
          closeImage(img);
          throw new ImageLoadError('decode', null, 'image was evicted from cache');
        }
        entry.image = img;
        return img;
      },
      (err: unknown) => {
        if (this.entries.get(url) === entry) this.entries.delete(url);
        throw err;
      },
    );
    entry = { promise, image: null, evicted: false };
    this.entries.set(url, entry);
    return promise;
  }

  peek(url: string): DecodedImage | null {
    const entry = this.entries.get(url);
    if (!entry) return null;
    this.entries.delete(url);
    this.entries.set(url, entry);
    return entry.image;
  }

  clear(): void {
    for (const entry of this.entries.values()) {
      entry.evicted = true;
      closeImage(entry.image);
      entry.image = null;
    }
    this.entries.clear();
  }

  private makeRoom(url: string, protect?: ReadonlySet<string>): void {
    while (this.entries.size >= this.capacity) {
      let victim: string | null = null;
      for (const key of this.entries.keys()) {
        if (key === url) continue;
        if (protect && protect.has(key)) continue;
        victim = key;
        break;
      }
      if (victim === null) {
        for (const key of this.entries.keys()) {
          if (key !== url) {
            victim = key;
            break;
          }
        }
      }
      if (victim === null) break;
      this.evict(victim);
    }
  }

  private evict(url: string): void {
    const entry = this.entries.get(url);
    if (!entry) return;
    this.entries.delete(url);
    entry.evicted = true;
    closeImage(entry.image);
    entry.image = null;
  }
}
