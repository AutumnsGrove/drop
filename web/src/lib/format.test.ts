import { describe, expect, it } from 'vitest';
import { added, bytes, expiry, KEEP_CHOICES, keepOf, keepWords, kind, percent } from './format';

const now = 1_800_000_000;
const DAY = 86_400;
const MiB = 1024 * 1024;
const GiB = 1024 * MiB;

describe('bytes', () => {
  it('reads like the mockups', () => {
    expect(bytes(0)).toBe('0 B');
    expect(bytes(999)).toBe('999 B');
    expect(bytes(4 * 1024)).toBe('4 KB');
    expect(bytes(1.8 * MiB)).toBe('1.8 MB');
    expect(bytes(412 * MiB)).toBe('412 MB');
    expect(bytes(640 * MiB)).toBe('640 MB');
    expect(bytes(1.2 * GiB)).toBe('1.2 GB');
    expect(bytes(3.1 * GiB)).toBe('3.1 GB');
    expect(bytes(2 * GiB)).toBe('2 GB');
    expect(bytes(35 * GiB)).toBe('35 GB');
  });
});

describe('expiry', () => {
  it('says how long is left in plain words', () => {
    expect(expiry(null, now)).toEqual({ text: 'Kept until you delete it', soon: false });
    expect(expiry(now + 6 * DAY, now)).toEqual({ text: 'Expires in 6 days', soon: false });
    expect(expiry(now + 29 * DAY, now)).toEqual({ text: 'Expires in 29 days', soon: false });
    expect(expiry(now + DAY, now)).toEqual({ text: 'Expires tomorrow', soon: true });
    expect(expiry(now + 3600, now)).toEqual({ text: 'Expires tomorrow', soon: true });
    expect(expiry(now + 2 * DAY, now)).toEqual({ text: 'Expires in 2 days', soon: false });
    expect(expiry(now, now)).toEqual({ text: 'Expired', soon: true });
    expect(expiry(now - 10, now)).toEqual({ text: 'Expired', soon: true });
  });
});

describe('added', () => {
  it('counts whole days since the upload', () => {
    expect(added(now - 60, now)).toBe('added today');
    expect(added(now + 60, now)).toBe('added today');
    expect(added(now - DAY, now)).toBe('added yesterday');
    expect(added(now - 3 * DAY, now)).toBe('added 3 days ago');
  });
});

describe('kind', () => {
  it('names the tile and picks the mockup tint', () => {
    expect(kind('holiday-photos.zip')).toEqual({ label: 'ZIP', tint: 'tint-archive' });
    expect(kind('lease-signed.pdf')).toEqual({ label: 'PDF', tint: 'tint-pdf' });
    expect(kind('bike-ride.mp4')).toEqual({ label: 'MP4', tint: 'tint-video' });
    expect(kind('notes-for-mum.txt')).toEqual({ label: 'TXT', tint: 'tint-text' });
    expect(kind('photo.JPG')).toEqual({ label: 'JPG', tint: 'tint-image' });
    expect(kind('file.xyz')).toEqual({ label: 'XYZ', tint: 'tint-other' });
    expect(kind('README')).toEqual({ label: 'FILE', tint: 'tint-other' });
    expect(kind('.env')).toEqual({ label: 'FILE', tint: 'tint-other' });
    expect(kind('archive.tar')).toEqual({ label: 'TAR', tint: 'tint-archive' });
    expect(kind('long.extension')).toEqual({ label: 'FILE', tint: 'tint-other' });
  });
});

describe('keep', () => {
  it('lights the chip the remaining time falls in', () => {
    expect(keepOf(null, now)).toBe('keep');
    expect(keepOf(now + 12 * 3600, now)).toBe('1');
    expect(keepOf(now + 7 * DAY, now)).toBe('7');
    expect(keepOf(now + 30 * DAY, now)).toBe('30');
    expect(keepOf(now - DAY, now)).toBe('1');
  });

  it('has the four choices, in order', () => {
    expect(KEEP_CHOICES.map((c) => c.value)).toEqual(['1', '7', '30', 'keep']);
    expect(KEEP_CHOICES.map((c) => c.label)).toEqual(['1 day', '7 days', '30 days', 'Keep']);
  });

  it('says the drop overlay line', () => {
    expect(keepWords('1')).toBe('kept for 1 day');
    expect(keepWords('7')).toBe('kept for 7 days');
    expect(keepWords('30')).toBe('kept for 30 days');
    expect(keepWords('keep')).toBe('kept until you delete them');
  });
});

describe('percent', () => {
  it('clamps to 0..100 and handles an empty total', () => {
    expect(percent(0, 0)).toBe(0);
    expect(percent(50, 100)).toBe(50);
    expect(percent(200, 100)).toBe(100);
    expect(percent(-5, 100)).toBe(0);
    expect(percent(1, 3)).toBe(33);
  });
});
