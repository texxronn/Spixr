// Shared API types for the Spixr headless web frontend.

export interface CurrentImage {
  name: string;
  dir: string;
  index: number;
  count: number;
  width: number;
  height: number;
  rotation: number;
  format: string;
  size_bytes: number;
  mtime: string;
  ctime: string;
  image_url: string;
  prev_url: string | null;
  next_url: string | null;
}

export interface OrderInfo {
  mode: 'normal' | 'random';
  sort: string;
  wrap: boolean;
}

export interface Settings {
  fit_upscale: boolean;
  resample: string;
  background: string;
  show_info: boolean;
  prefetch_count: number;
}

export interface Toast {
  text: string;
  error: boolean;
}

export interface State {
  session: string;
  revision: number;
  snapshot: number;
  folder: string;
  current: CurrentImage | null;
  order: OrderInfo;
  empty: boolean;
  all_failed: boolean;
  first_error: string;
  settings: Settings;
  toast: Toast | null;
}

export interface Suggestion {
  text: string;
  label: string;
  recent: boolean;
}
