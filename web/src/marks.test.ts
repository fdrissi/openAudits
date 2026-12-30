import { expect, it } from 'vitest';
import type { Mark } from './api/types';
import { arrowHead, longer, pointIn, unitOf, withMark } from './marks';
import { fit } from './sizes';

const photo = { width: 2048, height: 1536 };
const mark = (some: Partial<Mark>): Mark => ({ kind: 'pen', colour: 'red', points: [[0, 0], [10, 10]], text: '', ...some });

it('scales a photo to the longest side, and never makes it larger', () => {
  expect(fit(4032, 3024, 2048)).toEqual([2048, 1536]);
  expect(fit(3024, 4032, 2048)).toEqual([1536, 2048]);
  expect(fit(800, 600, 2048)).toEqual([800, 600]);
  expect(fit(10_000, 3, 320)).toEqual([320, 1]);
});

it('puts a mark at the same spot of the photo, whatever its size on the screen', () => {
  const small = { left: 0, top: 64, width: 390, height: 292.5 };
  const large = { left: 330, top: 64, width: 620, height: 465 };
  expect(pointIn(small, photo, 195, 64 + 146.25)).toEqual([1024, 768]);
  expect(pointIn(large, photo, 330 + 310, 64 + 232.5)).toEqual([1024, 768]);
});

it('keeps a mark on the photo when the finger leaves it', () => {
  const box = { left: 10, top: 10, width: 100, height: 75 };
  expect(pointIn(box, photo, -50, 500)).toEqual([0, 1536]);
  expect(pointIn(box, photo, 500, -50)).toEqual([2048, 0]);
});

it('leaves out points that nobody would see', () => {
  const line = [[100, 100]];
  expect(longer(line, [101, 101], photo)).toBe(line);
  expect(longer(line, [120, 100], photo)).toEqual([[100, 100], [120, 100]]);
});

it('draws the head of an arrow back from its point, and never longer than the arrow', () => {
  const [one, two] = arrowHead([[0, 500], [1000, 500]], photo);
  const length = 24 * unitOf(photo);
  for (const [x, y] of [one!, two!]) {
    expect(Math.hypot(1000 - x!, 500 - y!)).toBeCloseTo(length, -1);
    expect(x).toBeLessThan(1000);
  }
  expect(one![1]! - 500).toBe(500 - two![1]!);
  expect(arrowHead([[0, 0], [10, 0]], photo).every(([x]) => x! >= 0)).toBe(true);
});

it('adds only marks that show something and that the server takes', () => {
  const none: Mark[] = [];
  expect(withMark(none, mark({ points: [[5, 5]] }))).toBe(none);
  expect(withMark(none, mark({ kind: 'text', points: [[5, 5]], text: '  ' }))).toBe(none);
  expect(withMark(none, mark({ kind: 'text', points: [[5, 5]], text: 'Leak' }))).toHaveLength(1);
  expect(withMark(none, mark({ points: Array.from({ length: 20_001 }, () => [0, 0]) }))).toBe(none);
  const many = Array.from({ length: 200 }, () => mark({}));
  expect(withMark(many, mark({}))).toBe(many);
});
