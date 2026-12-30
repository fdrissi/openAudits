import { expect, test } from 'vitest';
import type { Rule, ScheduleDetails, ScheduleView } from './api/types';
import { beginning, clashLines, copyOf, daysLike, detailsOf, draftOf, importClashLines, isOver, newDraft, preview, problemOf, rowText, ruleText, settingsText, summaryText, usualFinish } from './scheduleForm';

const rule: Rule = { frequency: 'weekly', every: 1, unit: 'days', weekdays: [2], monthDay: 'day', day: 12, week: 2, weekday: 2, start: '2027-01-12', ends: 'never', times: 0, until: '' };
const today = '2027-01-11';
const details: ScheduleDetails = { ...detailsOf(newDraft('2027-01-12', '15:00')), rule };
const names = { checklist: 'Food safety', sites: ['Mill Road', 'Harbour Street'] };

test.each<[string, Partial<Rule>, string]>([
  ['daily', { frequency: 'daily' }, 'every day'],
  ['weekly', {}, 'every Tuesday'],
  ['weekly on two days', { weekdays: [5, 2] }, 'every Tuesday and Friday'],
  ['weekly on three days', { weekdays: [1, 3, 7] }, 'every Monday, Wednesday and Sunday'],
  ['weekly on working days', { weekdays: [1, 2, 3, 4, 5] }, 'every Monday to Friday'],
  ['weekly on every day', { weekdays: [1, 2, 3, 4, 5, 6, 7] }, 'every day'],
  ['weekly without a day', { weekdays: [] }, ''],
  ['monthly on a day', { frequency: 'monthly' }, 'every month on day 12'],
  ['monthly on the 31st', { frequency: 'monthly', day: 31 }, 'every month on day 31 (or the last day)'],
  ['monthly on the last day', { frequency: 'monthly', monthDay: 'last' }, 'every month on the last day'],
  ['monthly on a weekday', { frequency: 'monthly', monthDay: 'weekday' }, 'every month on the 2nd Tuesday'],
  ['monthly on the last Friday', { frequency: 'monthly', monthDay: 'weekday', week: 5, weekday: 5 }, 'every month on the last Friday'],
  ['quarterly', { frequency: 'quarterly' }, 'every 3 months on day 12'],
  ['yearly on a day', { frequency: 'yearly' }, 'every year on 12 January'],
  ['yearly on a day its month does not have', { frequency: 'yearly', day: 31, start: '2027-04-12' }, 'every year on 30 April'],
  ['yearly on 29 February', { frequency: 'yearly', day: 29, start: '2027-02-12' }, 'every year on the last day of February'],
  ['yearly on the last day', { frequency: 'yearly', monthDay: 'last' }, 'every year on the last day of January'],
  ['yearly on a weekday', { frequency: 'yearly', monthDay: 'weekday' }, 'every year on the 2nd Tuesday of January'],
  ['custom days', { frequency: 'custom', every: 3 }, 'every 3 days'],
  ['custom days, each of them', { frequency: 'custom', every: 1 }, 'every day'],
  ['custom weeks', { frequency: 'custom', every: 2, unit: 'weeks', weekdays: [1] }, 'every 2 weeks on Monday'],
  ['custom weeks on every day', { frequency: 'custom', every: 2, unit: 'weeks', weekdays: [1, 2, 3, 4, 5, 6, 7] }, 'every 2 weeks on every day'],
  ['custom months', { frequency: 'custom', every: 5, unit: 'months', monthDay: 'last' }, 'every 5 months on the last day'],
  ['not chosen', { frequency: '' as Rule['frequency'] }, ''],
])('a rule in words: %s', (_, part, want) => {
  expect(ruleText({ ...rule, ...part })).toBe(want);
});

test('the summary in one sentence', () => {
  const text = (part: Partial<Rule> = {}, from = '2027-01-12') => summaryText({ ...details, rule: { ...rule, ...part } }, names, from, today);
  expect(text()).toBe('Food safety at 2 sites, every Tuesday by 15:00, starting 12 January');
  expect(text({ ends: 'count', times: 10 })).toBe('Food safety at 2 sites, every Tuesday by 15:00, 10 times, starting 12 January');
  expect(text({ ends: 'count', times: 1 })).toBe('Food safety at 2 sites, every Tuesday by 15:00, 1 time, starting 12 January');
  expect(text({ ends: 'date', until: '2027-06-30' })).toBe('Food safety at 2 sites, every Tuesday by 15:00, until 30 June, starting 12 January');
  // The start date is not a Friday, and a year is there when it is another one.
  expect(text({ weekdays: [5] })).toBe('Food safety at 2 sites, every Friday by 15:00, starting 15 January');
  expect(text({ start: '2028-02-01' }, '2028-02-01')).toBe('Food safety at 2 sites, every Tuesday by 15:00, starting 1 February 2028');
  // A change counts from its own day.
  expect(text({}, '2027-03-01')).toBe('Food safety at 2 sites, every Tuesday by 15:00, starting 2 March');
  // No day at all, and nothing chosen yet.
  expect(text({ ends: 'date', until: '2027-01-12', weekdays: [5] })).toBe('Food safety at 2 sites, every Friday by 15:00, until 12 January');
  expect(summaryText({ ...details, finishBy: '', rule: { ...rule, weekdays: [] } }, { checklist: '', sites: ['Mill Road'] }, today, today)).toBe('An audit at Mill Road');
});

test('a row of the list', () => {
  expect(rowText({ rule: { ...rule, ends: 'date', until: '2028-06-30' }, finishBy: '15:00' }, today)).toBe('Every Tuesday by 15:00, until 30 June 2028');
});

test('the next dates and how many there are', () => {
  expect(preview(rule, 2, '2027-01-12')).toEqual({ next: ['2027-01-12', '2027-01-19', '2027-01-26', '2027-02-02'], total: '106 audits in the first 12 months' });
  expect(preview({ ...rule, ends: 'count', times: 10 }, 1, '2027-01-12').total).toBe('10 audits in all');
  // Two of the three times are over when the change counts.
  expect(preview({ ...rule, ends: 'count', times: 3 }, 1, '2027-01-20')).toEqual({ next: ['2027-01-26'], total: '1 audit in all' });
  // Dates that are more than a year apart still show.
  expect(preview({ ...rule, frequency: 'yearly' }, 1, '2027-01-12')).toEqual({ next: ['2027-01-12', '2028-01-12', '2029-01-12', '2030-01-12'], total: '1 audit in the first 12 months' });
  expect(preview({ ...rule, ends: 'date', until: '2027-01-12', weekdays: [5] }, 1, '2027-01-12')).toEqual({ next: [], total: '' });
  expect(preview(rule, 0, '2027-01-12').total).toBe('');
  // The first day is over at one of the two sites.
  expect(preview(rule, 2, '2027-01-12', 1).total).toBe('105 audits in the first 12 months');
});

test('a day is over at a place from its finish on, in the time of that place', () => {
  const at = (now: string, timeZone: string) => isOver('2026-12-30', '17:00', timeZone, new Date(now));
  expect(at('2026-12-30T16:59:59Z', 'Europe/London')).toBe(false);
  expect(at('2026-12-30T17:00:00Z', 'Europe/London')).toBe(true);
  expect(at('2026-12-30T09:59:59Z', 'Asia/Bangkok')).toBe(false);
  expect(at('2026-12-30T10:00:00Z', 'Asia/Bangkok')).toBe(true);
  // It is the day after there, and still the day before.
  expect(at('2026-12-30T12:00:00Z', 'Pacific/Auckland')).toBe(true);
  expect(at('2026-12-30T04:00:00Z', 'America/New_York')).toBe(false);
});

test('a schedule from today begins with its next day where today is over', () => {
  const daily = { rule: { ...rule, frequency: 'daily', start: '2026-12-30' } as Rule, finishBy: '17:00' };
  const today = '2026-12-30';
  const zones = ['Europe/London', 'Asia/Bangkok', 'Asia/Bangkok', 'Europe/London', 'Europe/London'];
  const at = (now: string, part: Partial<Rule> = {}, places = zones, from = today) => {
    const over = places.filter((zone) => isOver(today, daily.finishBy, zone, new Date(now))).length;
    return beginning({ ...daily, rule: { ...daily.rule, ...part } }, from, today, places.length, over);
  };
  expect(at('2026-12-30T09:00:00Z')).toEqual({ from: today, over: 0, note: '' });
  expect(at('2026-12-30T10:00:00Z')).toEqual({ from: today, over: 2, note: 'Today is over at 2 of the 5 sites. They start on Thursday 31 December.' });
  expect(at('2026-12-30T10:00:00Z', {}, zones.slice(0, 2)).note).toBe('Today is over at 1 of the 2 sites. That site starts on Thursday 31 December.');
  expect(at('2026-12-30T21:02:00Z')).toEqual({ from: '2026-12-31', over: 0, note: 'Today is over at 17:00, so the first audit is on Thursday 31 December.' });
  // The next day of the rule, which may be in another year.
  expect(at('2026-12-30T21:02:00Z', { frequency: 'weekly', weekdays: [3] }).note).toBe('Today is over at 17:00, so the first audit is on Wednesday 6 January 2027.');
  // There is no next one.
  expect(at('2026-12-30T21:02:00Z', { ends: 'count', times: 1 }).note).toBe('Today is over at 17:00, so there is no audit.');
  expect(at('2026-12-30T10:00:00Z', { ends: 'date', until: today }).note).toBe('Today is over at 2 of the 5 sites. They get no audit.');
  expect(at('2026-12-30T10:00:00Z', { ends: 'date', until: today }, zones.slice(0, 2)).note).toBe('Today is over at 1 of the 2 sites. That site gets no audit.');
  // Today is not a day of the rule, or not one that counts.
  expect(at('2026-12-30T21:02:00Z', { frequency: 'weekly', weekdays: [5] }).note).toBe('');
  expect(at('2026-12-30T21:02:00Z', {}, zones, '2026-12-31')).toEqual({ from: '2026-12-31', over: 0, note: '' });
});

test('what a start date suggests', () => {
  expect(daysLike('2027-01-19')).toEqual({ weekdays: [2], day: 19, week: 3, weekday: 2 });
  // The fifth Friday is the last one.
  expect(daysLike('2027-01-29')).toEqual({ weekdays: [5], day: 29, week: 5, weekday: 5 });
});

test('the settings in words', () => {
  expect(settingsText(details)).toBe('');
  expect(settingsText({ ...details, warns: true, warnNumber: 1, warnUnit: 'days', locks: true, swaps: true, early: true })).toBe('Email 1 day before, locked when late, can be swapped, can start early');
  expect(settingsText({ ...details, notifies: true, notify: ' boss@northside.example ' })).toBe('Tells boss@northside.example when it is done or late');
});

const view: ScheduleView = { ...details, id: 'one', rev: 3, title: 'Weekly', checklistId: 'food', siteIds: ['a', 'b'], peopleIds: ['p'], stoppedFrom: '', gone: { b: 'Closed kiosk', p: 'Somebody' }, otherSites: 0 };

test('opening a schedule changes nothing in it', () => {
  const { id: _, rev: __, stoppedFrom: ___, gone: ____, otherSites: _____, ...before } = view;
  const again = detailsOf(draftOf(view));
  expect(again).toEqual({ ...before, warnNumber: 24, rule: { ...rule, every: 2, unit: 'weeks' } });
});

test('a copy starts again without what is archived', () => {
  const copy = copyOf(view, '2027-02-01');
  expect([copy.checklistId, copy.siteIds, copy.peopleIds, copy.rule.start, copy.title]).toEqual(['food', ['a'], [], '2027-02-01', 'Weekly']);
  expect(copyOf(view, '2027-01-01').rule.start).toBe('2027-01-12');
});

test('clashes, with how many more there are', () => {
  const clash = { siteName: 'Mill Road', title: 'Weekly', day: '2027-01-19' };
  expect(clashLines([clash])).toEqual(['Mill Road already has Weekly on Tue 19 January.']);
  expect(clashLines(Array.from({ length: 5 }, () => clash))).toHaveLength(4);
  expect(clashLines(Array.from({ length: 5 }, () => clash)).at(-1)).toBe('And 2 more.');
});

test('the usual time to finish by', () => {
  const company = { id: 'c', name: '', shortName: '', usualStart: '08:00', usualFinish: '17:00', brandColour: '' };
  const department = { id: 'd', name: 'Cafes', shortName: '', usualStart: '', usualFinish: '15:00', logoId: '', archived: false };
  const site = (id: string, departmentId: string) => ({ id, name: id, code: '', address: '', postcode: '', latitude: null, longitude: null, timeZone: 'Europe/London', departmentId });
  const [cafe, kiosk] = [site('cafe', 'd'), site('kiosk', '')];
  const session = { company, departments: [department], sites: [cafe, kiosk] };
  expect(usualFinish(session, [])).toBe('17:00');
  expect(usualFinish(session, [cafe])).toBe('15:00');
  expect(usualFinish(session, [cafe, kiosk])).toBe('17:00');
});

test('says why nothing new is planned', () => {
  const problem = (...gone: string[]) => problemOf({ checklistId: 'c', siteIds: ['s1', 's2'], peopleIds: ['p1', 'p2'], gone: Object.fromEntries(gone.map((id) => [id, 'Name'])) });
  expect([problem(), problem('s1'), problem('p2'), problem('s1', 'p1'), problem('p1', 'p2', 's1'), problem('s1', 's2', 'p1', 'p2'), problem('c', 's1', 's2')]).toEqual(['', 'site', 'person', 'site', 'people', 'sites', 'checklist']);
});

test('clashes of a row of an import', () => {
  const clash = { siteName: 'Mill Road', title: 'Weekly', day: '2027-01-19', row: 0 };
  expect(importClashLines({ clashes: [clash, { ...clash, day: '2028-02-29', row: 3 }], clashCount: 2 }, '2027-01-11')).toEqual([
    'Mill Road already has Weekly, first on Tue 19 January.',
    'Mill Road gets Weekly of row 3 too, first on Tue 29 February 2028.',
  ]);
  expect(importClashLines({ clashes: [clash], clashCount: 9 }, '2027-01-11').at(-1)).toBe('And 8 more.');
});
