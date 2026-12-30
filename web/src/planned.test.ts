import { describe, expect, test } from 'vitest';
import type { AuditPlan, Occurrence, Site } from './api/types';
import { alsoText, apartText, clockText, countText, dayAtSites, dueText, plannedNow, planOf, standingOf } from './planned';

const at = (time: string) => new Date(`2027-01-18T${time}:00Z`);

function one(id: string, part: Partial<Occurrence> = {}): Occurrence {
  const day = part.day ?? '2027-01-18';
  return {
    id,
    title: 'Daily check',
    description: '',
    checklistId: 'food',
    checklistName: 'Food safety',
    siteId: 'harbour',
    siteName: 'Harbour Street',
    startTime: '09:00',
    finishBy: '17:00',
    opensAt: `${day}T09:00:00Z`,
    dueAt: `${day}T17:00:00Z`,
    locks: false,
    state: 'planned',
    ...part,
    day,
  };
}

const today = () => '2027-01-18';
const ids = (list: { id: string }[]) => list.map(({ id }) => id);

describe('what this phone did', () => {
  test('an audit here holds the planned one, before the server says so', () => {
    const planned = plannedNow([one('a'), one('b'), one('c')], [{ id: '1', status: 'in_progress', occurrenceId: 'a' }, { id: '2', status: 'finished', occurrenceId: 'b' }, { id: '3', status: 'in_progress' }], []);
    expect(planned.map(({ state, here }) => [state, here])).toEqual([['started', '1'], ['done', '2'], ['planned', '']]);
  });

  test('an audit that does not count leaves it to whoever was first', () => {
    const plan: AuditPlan = { occurrenceId: 'a', apart: 'taken', startedBy: 'Ben Hale' };
    const [first] = plannedNow([one('a', { state: 'started', auditId: '9', startedBy: 'Ben Hale' })], [{ id: '1', status: 'in_progress', occurrenceId: 'a', plan }], []);
    expect(first).toMatchObject({ state: 'started', auditId: '9', startedBy: 'Ben Hale', here: '' });
  });

  test('one whose audit was removed here is free again at once', () => {
    const [free, theirs] = plannedNow([one('a', { state: 'started', auditId: '1', startedBy: 'Amara Osei' }), one('b', { state: 'started', auditId: '2' })], [], ['1']);
    expect(free).toMatchObject({ state: 'planned', auditId: '', here: '' });
    expect(theirs!.state).toBe('started');
  });
});

test.each([
  ['08:59', false, 'early'],
  ['09:00', false, 'open'],
  ['17:00', true, 'open'],
  ['17:01', true, 'missed'],
  ['17:01', false, 'late'],
])('at %s, locked %s, it is %s', (time, locks, want) => {
  expect(standingOf(one('a', { locks }), at(time))).toBe(want);
});

describe('today', () => {
  const show = (occurrences: Occurrence[], now = at('12:00')) => planOf(plannedNow(occurrences, [], []), today, now);

  test('late ones first by their time, then today, then the next three', () => {
    const plan = show([
      ...['2027-01-22', '2027-01-21', '2027-01-20', '2027-01-19'].map((day) => one(day, { day })),
      one('now'),
      one('yesterday', { day: '2027-01-17' }),
      one('morning', { dueAt: '2027-01-18T10:00:00Z' }),
      one('sooner', { dueAt: '2027-01-18T13:00:00Z' }),
    ]);
    expect([ids(plan.late), ids(plan.today), ids(plan.next)]).toEqual([['yesterday', 'morning'], ['sooner', 'now'], ['2027-01-19', '2027-01-20', '2027-01-21']]);
  });

  test('a locked one shows on its own day only', () => {
    const plan = show([one('today', { locks: true }), one('yesterday', { locks: true, day: '2027-01-17' })], at('18:00'));
    expect([ids(plan.late), ids(plan.today)]).toEqual([[], ['today']]);
  });

  test('what others do shows on its day only, and what is done here is with the audits', () => {
    const planned = plannedNow(
      [one('theirs', { state: 'started', auditId: '8' }), one('done', { state: 'done', auditId: '9' }), one('old', { state: 'started', auditId: '7', day: '2027-01-17' }), one('mine')],
      [{ id: '1', status: 'in_progress', occurrenceId: 'mine' }],
      [],
    );
    const plan = planOf(planned, today, at('12:00'));
    expect([ids(plan.others), ids(plan.today)]).toEqual([['theirs', 'done'], []]);
  });

  test('is the day at each site', () => {
    const sites = [{ id: 'auckland', timeZone: 'Pacific/Auckland' }, { id: 'honolulu', timeZone: 'Pacific/Honolulu' }] as Site[];
    const day = dayAtSites(sites, 'Europe/London', new Date('2027-01-18T11:30:00Z'));
    expect([day('auckland'), day('honolulu'), day('gone')]).toEqual(['2027-01-19', '2027-01-18', '2027-01-18']);
    expect(dayAtSites(sites, 'Europe/London', new Date('2027-01-18T09:00:00Z'))('honolulu')).toBe('2027-01-17');
  });
});

describe('in words', () => {
  test.each([
    ['2027-01-18', 'due by 17:00'],
    ['2027-01-19', 'due Tue 19 January by 17:00'],
    ['2026-12-31', 'due Thu 31 December 2026 by 17:00'],
  ])('due on %s', (day, want) => {
    expect(dueText(one('a', { day }), today())).toBe(want);
  });

  test('counts leave out what there is none of', () => {
    const none = { sentBack: 0, late: 0, due: 0, waiting: 0, finished: 0 };
    expect(countText({ ...none, late: 1, due: 3, finished: 1 })).toBe('1 late, 3 due today, 1 finished');
    expect(countText({ ...none, sentBack: 2, due: 1, waiting: 1 })).toBe('2 sent back, 1 due today, 1 waiting for approval');
    expect(countText({ ...none, finished: 2 })).toBe('2 finished');
    expect(countText(none)).toBe('');
  });

  test('why an audit does not count, and who else started it', () => {
    expect(apartText({ apart: 'taken', startedBy: 'Ben Hale' })).toBe('Ben Hale started this one first.');
    expect(apartText({ apart: 'taken' })).toBe('Somebody else started this one first.');
    expect(apartText({ apart: 'not_yours', assignedTo: 'Ben Hale' })).toBe('The schedule gives this one to Ben Hale.');
    expect(apartText({ apart: 'not_yours' })).toBe('The schedule gives this one to other people.');
    expect(apartText({ apart: 'skipped', reason: 'Closed for repairs' })).toBe('This one was skipped in the schedule: Closed for repairs.');
    expect(apartText({ apart: 'skipped', reason: 'We are closed.' })).toBe('This one was skipped in the schedule: We are closed.');
    expect(apartText({})).toBe('');
    expect(alsoText(['Ben Hale', 'Priya Nair'])).toBe('Ben Hale and Priya Nair started it too.');
    expect(alsoText([])).toBe('');
  });

  test.each([
    [11, '11 minutes ahead'],
    [-90, '90 minutes behind'],
    [180, '3 hours ahead'],
    [-2880, '2 days behind'],
  ])('a clock that is %d minutes wrong', (minutes, want) => {
    expect(clockText(minutes)).toContain(want);
  });
});
