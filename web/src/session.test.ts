import { expect, it } from 'vitest';
import { safeBack } from './session';

const origin = 'http://127.0.0.1:8080';

it.each([
  ['/checklists', '/checklists'],
  ['/sites?find=dock', '/sites?find=dock'],
  [null, '/'],
  ['', '/'],
  ['/sign-in?back=/sites', '/'],
  ['https://example.com/', '/'],
  ['//example.com/', '/'],
  ['/\\example.com', '/'],
  ['/.//example.com', '/'],
  ['javascript:alert(1)', '/'],
])('after sign-in, %s leads to %s', (back, want) => {
  expect(safeBack(back, origin)).toBe(want);
});
