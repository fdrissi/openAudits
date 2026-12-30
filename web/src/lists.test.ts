import { expect, it } from 'vitest';
import { dayAt, dayInWords, daysAway, dayText, timeAt } from './dates';
import { newId } from './ids';
import { matches } from './search';

it('writes the day as it is at the time zone given', () => {
  const late = new Date('2027-01-11T23:30:00Z');
  expect(dayInWords(late, 'Europe/London')).toBe('Mon 11 January');
  expect(dayInWords(late, 'Europe/Paris', true)).toBe('Tue 12 January 2027');
});

it('finds rows by words in any order and any capitals', () => {
  expect(matches('', 'Riverside Depot')).toBe(true);
  expect(matches(' depot river ', 'Riverside Depot', 'RD')).toBe(true);
  expect(matches('dock', 'Riverside Depot', 'RD')).toBe(false);
});

it('knows the day and the time at the site', () => {
  const late = new Date('2027-01-11T23:30:00Z');
  expect([dayAt(late, 'Europe/London'), timeAt(late, 'Europe/London')]).toEqual(['2027-01-11', '23:30']);
  expect([dayAt(late, 'Europe/Paris'), timeAt(late, 'Europe/Paris')]).toEqual(['2027-01-12', '00:30']);
  expect(dayText('2027-01-12')).toBe('Tue 12 January');
  expect(['2027-03-27', '2027-03-28', '2027-03-29', '2027-03-26'].map((day) => daysAway(day, '2027-03-27'))).toEqual(['Today', 'Tomorrow', 'In 2 days', '']);
});

it('makes ids that sort by when they were made', () => {
  const ids = [1_000, 2_000, Date.UTC(2027, 0, 12), Date.UTC(2090, 0, 1)].map((now) => newId(now));
  expect(ids.toSorted()).toEqual(ids);
  for (const id of ids) expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  expect(ids[2]!.replaceAll('-', '').slice(0, 12)).toBe(Date.UTC(2027, 0, 12).toString(16).padStart(12, '0'));
  expect(newId(1)).not.toBe(newId(1));
});
