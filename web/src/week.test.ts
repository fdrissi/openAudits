import { expect, test } from 'vitest';
import type { WeekEntry, WeekSite } from './api/types';
import { beyondText, mondayOf, nameOf, stateOf, weekDays, weekText, whoText } from './week';

test('finds the Monday of any day, also over New Year', () => {
  expect(mondayOf('2027-01-17', '2027-06-01')).toBe('2027-01-11');
  expect(mondayOf('2027-01-01', '2027-06-01')).toBe('2026-12-28');
  for (const wrong of ['', 'soon', '2027-13-01', '2027-02-31x']) expect(mondayOf(wrong, '2027-01-13')).toBe('2027-01-11');
  // The clocks change on 28 March 2027.
  expect(weekDays('2027-03-22').at(-1)).toBe('2027-03-28');
  expect(weekDays('2027-03-29')[0]).toBe('2027-03-29');
});

test('names a week without saying the same twice', () => {
  expect(weekText('2027-01-11')).toBe('11 to 17 January 2027');
  expect(weekText('2027-01-25')).toBe('25 to 31 January 2027');
  expect(weekText('2027-03-29')).toBe('29 March to 4 April 2027');
  expect(weekText('2026-12-28')).toBe('28 December 2026 to 3 January 2027');
});

const entry = (part: Partial<WeekEntry>): WeekEntry => ({ id: 'a', title: 'Morning', checklistName: 'Food safety', day: '2027-01-12', finishBy: '15:00', state: 'planned', who: ['Tom Baker'], people: 1, ...part });
const site = (...entries: WeekEntry[]): WeekSite => ({ id: 'harbour', name: 'Harbour Street', today: '2027-01-12', entries });

test('gives the title only where two would read the same', () => {
  const one = entry({});
  expect(nameOf(one, site(one, entry({ id: 'b', day: '2027-01-13' }), entry({ id: 'c', checklistName: 'Fire' })))).toBe('Food safety');
  expect(nameOf(one, site(one, entry({ id: 'b', title: 'Evening' })))).toBe('Morning');
});

test('says who and how it stands in words', () => {
  expect(whoText({ who: [], people: 0 })).toBe('Nobody who does audits');
  expect(whoText({ who: ['A', 'B'], people: 2 })).toBe('A or B');
  expect(whoText({ who: ['A', 'B'], people: 4 })).toBe('A or 3 others');
  const words = (part: Partial<WeekEntry>) => stateOf(entry(part)).text;
  expect(words({})).toBe('Due 15:00');
  expect(words({ late: true })).toBe('Late, due 15:00');
  expect(words({ late: true, locks: true })).toBe('Missed, due 15:00');
  expect(words({ state: 'started' })).toBe('Started, due 15:00');
  expect(words({ state: 'started', late: true })).toBe('Started, late, due 15:00');
  expect(words({ state: 'done' })).toBe('Done, due 15:00');
  expect(words({ state: 'done', late: true, locks: true })).toBe('Done late, due 15:00');
  expect(words({ state: 'skipped' })).toBe('Skipped');
  expect(words({ state: 'done', approval: 'waiting', askedName: 'Tom Baker' })).toBe('Waiting for approval by Tom Baker');
  expect(words({ state: 'done', approval: 'waiting', late: true })).toBe('Waiting for approval, done late');
  expect(words({ state: 'done', approval: 'sent_back' })).toBe('Sent back');
});

test('says that far days are not there yet', () => {
  const week = { sites: [], total: 0, until: '2027-03-12' };
  expect(beyondText({ ...week, from: '2027-03-01' })).toBe('');
  expect(beyondText({ ...week, from: '2027-03-08' })).toContain('until Fri 12 March 2027');
});
