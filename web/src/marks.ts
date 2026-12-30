import type { Mark, MarkColour } from './api/types';
import { characters } from './validation';

// Marks are kept in the pixels of the photo, so that they stay on the same spot at any size.

type Size = { width: number; height: number };

export const colours: { value: MarkColour; name: string; hex: string; ink: string }[] = [
  { value: 'red', name: 'Red', hex: '#A8322A', ink: '#FFFFFF' },
  { value: 'yellow', name: 'Yellow', hex: '#FFD400', ink: '#1B2430' },
  { value: 'white', name: 'White', hex: '#FFFFFF', ink: '#1B2430' },
  { value: 'black', name: 'Black', hex: '#1B2430', ink: '#FFFFFF' },
];

export const colourOf = (value: MarkColour) => colours.find((colour) => colour.value === value)!;

// The limits of the server. What goes over them is not added.
const maxMarks = 200;
const maxPoints = 20_000;
export const maxMarkText = 60;

// One pixel of a phone's screen that the photo just fits in, counted in pixels of the photo.
export const unitOf = ({ width, height }: Size) => Math.max(width, height) / 520;

// Where a finger is on the photo, from where the photo is on the screen. Never beside it.
export function pointIn(box: { left: number; top: number; width: number; height: number }, { width, height }: Size, x: number, y: number): [number, number] {
  const inside = (part: number, side: number) => Math.round(Math.min(1, Math.max(0, part)) * side);
  return [inside((x - box.left) / box.width, width), inside((y - box.top) / box.height, height)];
}

// Adds a point to a line, unless it is so close to the last one that nobody would see it.
export function longer(points: number[][], point: number[], size: Size): number[][] {
  const [x = 0, y = 0] = points.at(-1) ?? [];
  return Math.hypot(point[0]! - x, point[1]! - y) < unitOf(size) ? points : [...points, point];
}

// Says whether there is something to see: a line that goes somewhere, or a word.
export function complete({ kind, points, text }: Mark): boolean {
  return kind === 'text' ? text.trim() !== '' && characters(text) <= maxMarkText : points.length > 1;
}

export function withMark(marks: Mark[], mark: Mark): Mark[] {
  const points = marks.reduce((sum, { points }) => sum + points.length, mark.points.length);
  return complete(mark) && marks.length < maxMarks && points <= maxPoints ? [...marks, mark] : marks;
}

// The two strokes that make the head of an arrow, both ending at its point.
export function arrowHead([[x1 = 0, y1 = 0] = [], [x2 = 0, y2 = 0] = []]: number[][], size: Size): number[][] {
  const turned = Math.atan2(y2 - y1, x2 - x1);
  const length = Math.min(24 * unitOf(size), Math.hypot(x2 - x1, y2 - y1));
  return [-0.5, 0.5].map((side) => [Math.round(x2 - length * Math.cos(turned + side)), Math.round(y2 - length * Math.sin(turned + side))]);
}
