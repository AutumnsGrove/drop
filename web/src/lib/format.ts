// Display helpers for files: sizes, expiry words, the kind tile and the keep chips. Pure functions, so
// Vitest can pin every phrase without a browser.
import type { Keep } from './api';

export const KEEP_CHOICES: { value: Keep; label: string }[] = [
  { value: '1', label: '1 day' },
  { value: '7', label: '7 days' },
  { value: '30', label: '30 days' },
  { value: 'keep', label: 'Keep' },
];

const DAY = 86_400;

/** Byte size in binary units, one decimal below ten: "4 KB", "412 MB", "2 GB". */
export function bytes(n: number): string {
  if (n < 1024) return `${n} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let value = n / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const text = value < 10 ? value.toFixed(1).replace(/\.0$/, '') : String(Math.round(value));
  return `${text} ${units[unit]}`;
}

export type Expiry = { text: string; soon: boolean };

/** The line under a file's size: "Expires in 6 days", "Expires tomorrow", "Kept until you delete it". */
export function expiry(expiresAt: number | null, now: number): Expiry {
  if (expiresAt === null) return { text: 'Kept until you delete it', soon: false };
  const left = expiresAt - now;
  if (left <= 0) return { text: 'Expired', soon: true };
  const days = Math.ceil(left / DAY);
  if (days <= 1) return { text: 'Expires tomorrow', soon: true };
  return { text: `Expires in ${days} days`, soon: false };
}

/** "added today", "added yesterday", "added 3 days ago". */
export function added(addedAt: number, now: number): string {
  const days = Math.floor(Math.max(0, now - addedAt) / DAY);
  if (days === 0) return 'added today';
  if (days === 1) return 'added yesterday';
  return `added ${days} days ago`;
}

const TINTS: Record<string, string> = {
  zip: 'archive',
  rar: 'archive',
  '7z': 'archive',
  tar: 'archive',
  gz: 'archive',
  bz2: 'archive',
  xz: 'archive',
  pdf: 'pdf',
  doc: 'pdf',
  docx: 'pdf',
  odt: 'pdf',
  rtf: 'pdf',
  pages: 'pdf',
  mp4: 'video',
  mov: 'video',
  mkv: 'video',
  webm: 'video',
  avi: 'video',
  m4v: 'video',
  txt: 'text',
  md: 'text',
  csv: 'text',
  json: 'text',
  log: 'text',
  yml: 'text',
  yaml: 'text',
  jpg: 'image',
  jpeg: 'image',
  png: 'image',
  gif: 'image',
  webp: 'image',
  heic: 'image',
  svg: 'image',
  avif: 'image',
};

/** The tile label (up to four letters of the extension, else FILE) and its tint class. */
export function kind(name: string): { label: string; tint: string } {
  const dot = name.lastIndexOf('.');
  const ext = dot > 0 ? name.slice(dot + 1).toLowerCase() : '';
  const label = ext.length >= 1 && ext.length <= 4 ? ext.toUpperCase() : 'FILE';
  return { label, tint: `tint-${TINTS[ext] ?? 'other'}` };
}

/** Which keep chip lights up for a file: the bucket its remaining time falls in. */
export function keepOf(expiresAt: number | null, now: number): Keep {
  if (expiresAt === null) return 'keep';
  const left = expiresAt - now;
  if (left <= 1.5 * DAY) return '1';
  if (left <= 18 * DAY) return '7';
  return '30';
}

/** The keep choice as a phrase for the drop overlay: "kept for 7 days". */
export function keepWords(keep: Keep): string {
  switch (keep) {
    case '1':
      return 'kept for 1 day';
    case '7':
      return 'kept for 7 days';
    case '30':
      return 'kept for 30 days';
    case 'keep':
      return 'kept until you delete them';
  }
}

/** Whole-number percent for progress bars, clamped to 0..100. */
export function percent(loaded: number, total: number): number {
  if (total <= 0) return 0;
  return Math.min(100, Math.max(0, Math.round((loaded / total) * 100)));
}
