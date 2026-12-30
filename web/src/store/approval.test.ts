import { expect, test } from 'vitest';
import { isOpen, isOther } from './approval';

const but = <T extends { rev: number }>(mine: T, change: Partial<T>): T => ({ ...mine, ...change });

test('an audit is open while it is done and after it was sent back', () => {
  expect((['in_progress', 'waiting', 'sent_back', 'finished'] as const).filter((status) => isOpen({ status }))).toEqual(['in_progress', 'sent_back']);
});

test('what another phone was first with takes the place of what is here', () => {
  const mine = { rev: 3, value: 'pass', comment: 'Clean.' };
  expect(isOther('answer', mine, but(mine, {}))).toBe(false);
  expect(isOther('answer', mine, but(mine, { value: 'fail' }))).toBe(true);
  // The server had that before, and takes this one.
  expect(isOther('answer', mine, but(mine, { rev: 2, value: 'fail' }))).toBe(false);
  // Something newer counts also when it says the same: it was signed over there.
  expect(isOther('answer', mine, but(mine, { rev: 4 }))).toBe(true);
});

test('what differs only in how it is written is the same', () => {
  const action = { rev: 1, text: 'Repair the door.', fixerEmail: 'Repairs@northside.example', dueDate: '2027-01-15' };
  expect(isOther('action', action, but(action, { fixerEmail: 'repairs@northside.example' }))).toBe(false);
  expect(isOther('action', action, but(action, { dueDate: '2027-01-16' }))).toBe(true);
  // No drawing on a photo comes back as nothing at all.
  expect(isOther('file', { rev: 1 }, { rev: 1, marks: undefined } as { rev: number })).toBe(false);
});
