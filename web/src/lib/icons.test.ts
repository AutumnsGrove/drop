import { readFileSync } from 'node:fs';
import { expect, test } from 'vitest';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
const framing = / scale\([\d.]+\)/;

const master = read('../../../design/icon/parcel.svg');

test('the maskable master differs from the master only in its scale', () => {
  const maskable = read('../../../design/icon/parcel-maskable.svg');
  expect(maskable).not.toBe(master);
  expect(maskable.replace(framing, '')).toBe(master.replace(framing, ''));
});

test('the favicon is the master', () => {
  expect(read('../../static/favicon.svg')).toBe(master);
});
