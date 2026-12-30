import { expect, test } from 'vitest';
import type { Some, Start } from './api/types';
import { progressText, someText, stepsOf } from './start';

const some = (count: number, ...names: string[]): Some => ({ names, count });
const nothing: Start = { company: 'Northside', sites: some(0), checklists: some(0), drafts: 0, designs: 0, people: 1, mailServer: false, recipients: false, fixers: some(0) };
const step = (name: string, part: Partial<Start>) => stepsOf({ ...nothing, ...part }).find((one) => one.name === name)!;

test.each([
  [some(0), ''],
  [some(1, 'Harbour Street'), 'Harbour Street'],
  [some(2, 'Harbour Street', 'Mill Road'), 'Harbour Street and Mill Road'],
  [some(3, 'Harbour Street', 'Mill Road', 'Station Kiosk'), 'Harbour Street, Mill Road and Station Kiosk'],
  [some(4, 'Harbour Street', 'Mill Road', 'Station Kiosk'), 'Harbour Street, Mill Road and 2 more'],
])('some names', (names, text) => {
  expect(someText(names)).toBe(text);
});

test('steps are ticked from what is there', () => {
  expect(stepsOf(nothing).map(({ name, done }) => [name, done])).toEqual([['Company', true], ['Sites', false], ['Checklist', false], ['Report design', false], ['People', false], ['Email delivery', false], ['Fixers', false]]);
  expect(progressText(stepsOf(nothing))).toBe('1 of 7 steps done');
  const all = { ...nothing, sites: some(1, 'Mill Road'), checklists: some(1, 'Fire'), designs: 1, people: 2, mailServer: true, recipients: true, fixers: some(1, 'Tom') };
  expect(progressText(stepsOf(all))).toBe('All 7 steps are done');
  expect(step('Company', { company: '' }).done).toBe(false);
});

test('a draft does not finish the checklist step, and the line says so', () => {
  expect(step('Checklist', { drafts: 2 })).toMatchObject({ done: false, what: '2 drafts, nothing published yet' });
});

test('report design and people count from one more than there is by itself', () => {
  expect(step('Report design', {})).toMatchObject({ done: false, to: '/report-design', what: 'The usual look until you change it: logos, title and what a report shows' });
  expect(step('Report design', { designs: 1 })).toMatchObject({ done: true, what: 'Set for 1 checklist' });
  expect(step('Report design', { designs: 2 }).what).toBe('Set for 2 checklists');
  expect(step('People', {})).toMatchObject({ done: false, to: '/people', what: 'Only you so far. Add who else does audits or sees results.' });
  expect(step('People', { people: 2 })).toMatchObject({ done: true, what: '2 people can sign in' });
});

test('email delivery says which half is missing and goes there', () => {
  expect(step('Email delivery', {})).toMatchObject({ done: false, to: '/connections', what: 'No mail server yet, and nobody who gets the reports. Until then emails are only kept as files.' });
  expect(step('Email delivery', { recipients: true })).toMatchObject({ done: false, to: '/connections', what: 'No mail server yet. Until then emails are only kept as files.' });
  expect(step('Email delivery', { mailServer: true })).toMatchObject({ done: false, to: '/report-design?part=email', what: 'The mail server is set. Choose who gets the reports.' });
  expect(step('Email delivery', { mailServer: true, recipients: true }).done).toBe(true);
});
