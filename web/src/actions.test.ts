import { describe, expect, it } from 'vitest';
import type { ActionDetail, ActionStep } from './api/types';
import { applied, countIn, countsOf, daysLate, draftProblem, eventText, eventTime, everything, fits, isIn, leftOf, noDraft, noWork, standing, stepOf, usedAgain, withPending, type Change, type Draft } from './actions';

const action: ActionDetail = {
  id: 'a',
  rev: 1,
  status: 'open',
  question: 'Fridge below 5 degrees',
  text: 'Repair the seal',
  siteName: 'Harbour Street',
  timeZone: 'Europe/London',
  fixerName: 'Ravi Lindqvist',
  giverName: 'Amara Osei',
  priorityName: 'High',
  priorityColour: 'red',
  dueDate: '2027-01-14',
  givenOn: '2027-01-11',
  fixedOn: '',
  closedOn: '',
  needsApproval: false,
  askedDate: '',
  may: { fix: true, approve: false },
  auditId: 'x',
  fixerUserId: 'u',
  fixerEmail: '',
  problem: [],
  fix: [],
  events: [],
  request: null,
  byLink: false,
  emailProblem: '', remindedAt: '',
};
const noon = new Date('2027-01-12T12:00:00Z');
const change = (step: ActionStep, more: Partial<Change> = {}): Change => ({ id: step, rev: 1, step, text: '', date: '', photos: [], at: noon.toISOString(), ...more });
const photo = { id: 'p', width: 4, height: 3, marks: [], eventId: 'fixed' };

describe('overdue', () => {
  it('begins at midnight at the site, and not at midnight here', () => {
    const due = (timeZone: string, now: string) => daysLate({ ...action, timeZone }, new Date(now));
    // 14 January ends in Auckland 13 hours before it does in London.
    expect(due('Pacific/Auckland', '2027-01-14T10:59:59Z')).toBe(0);
    expect(due('Pacific/Auckland', '2027-01-14T11:00:00Z')).toBe(1);
    expect(due('Europe/London', '2027-01-14T11:00:00Z')).toBe(0);
    expect(due('Europe/London', '2027-01-14T23:59:59Z')).toBe(0);
    expect(due('Europe/London', '2027-01-15T00:00:00Z')).toBe(1);
    expect(due('America/Los_Angeles', '2027-01-15T07:59:59Z')).toBe(0);
    expect(due('America/Los_Angeles', '2027-01-15T08:00:00Z')).toBe(1);
  });

  it('counts whole days, also over a change of the clock', () => {
    expect(daysLate({ ...action, dueDate: '2027-03-27' }, new Date('2027-03-29T00:30:00Z'))).toBe(2);
  });

  it('is never said of an action that waits or is done', () => {
    const late = { ...action, dueDate: '2026-12-01' };
    expect(isIn('overdue', late, noon) && isIn('open', late, noon)).toBe(true);
    for (const status of ['waiting', 'closed'] as const) expect(isIn('overdue', { ...late, status }, noon), status).toBe(false);
  });
});

describe('a change that waits on the phone', () => {
  it('fixes an action, or has it wait for approval', () => {
    const fixed = change('fixed', { text: 'New seal', date: '2027-01-11' });
    const asked = { ...action, askedDate: '2027-01-18', request: { date: '2027-01-18', reason: 'Parts', mine: true, who: '' } };
    expect(applied(asked, fixed, [photo])).toMatchObject({ rev: 2, status: 'closed', fixedOn: '2027-01-11', closedOn: '2027-01-12', request: null, askedDate: '', fix: [photo], events: [{ id: 'fixed', mine: true, text: 'New seal' }] });
    expect(applied({ ...asked, needsApproval: true }, fixed)).toMatchObject({ status: 'waiting', fixedOn: '2027-01-11', closedOn: '' });
  });

  it('approves, sends back and opens again', () => {
    const waiting = { ...action, status: 'waiting' as const, needsApproval: true, fixedOn: '2027-01-11' };
    const done = applied(waiting, change('approve'));
    expect(done).toMatchObject({ status: 'closed', fixedOn: '2027-01-11', closedOn: '2027-01-12' });
    expect(applied(waiting, change('send_back', { text: 'Still warm' }))).toMatchObject({ status: 'in_progress', fixedOn: '' });
    expect(applied(done, change('open_again', { rev: 2, text: 'Warm again' }))).toMatchObject({ rev: 3, status: 'in_progress', fixedOn: '', closedOn: '' });
  });

  it('asks for more time and answers', () => {
    const asked = applied(action, change('ask_time', { text: 'Parts', date: '2027-01-18' }));
    expect(asked).toMatchObject({ status: 'open', dueDate: '2027-01-14', askedDate: '2027-01-18', request: { reason: 'Parts', mine: true } });
    const answer = (more: Partial<Change>) => applied(asked, change('answer_time', { rev: 2, ...more }));
    expect(answer({ answer: 'yes' })).toMatchObject({ dueDate: '2027-01-18', askedDate: '', request: null });
    expect(answer({ answer: 'other', date: '2027-01-16' }).dueDate).toBe('2027-01-16');
    const changed = applied(asked, change('change_date', { rev: 2, date: '2027-01-16' }));
    expect(changed).toMatchObject({ dueDate: '2027-01-16', askedDate: '', request: null });
    expect(eventText(changed.events.at(-1)!, 'Europe/London', noon)).toBe('Due date changed to Sat 16 January');
    const no = answer({ answer: 'no', text: 'It cannot wait' });
    expect(no).toMatchObject({ dueDate: '2027-01-14', request: null });
    expect(eventText(no.events.at(-1)!, 'Europe/London', noon)).toBe('No more time, still due Thu 14 January');
  });

  it('moves the action to its new place in a list, and the counts with it', () => {
    const late = { ...action, id: 'b', dueDate: '2027-01-02' };
    const counts = { overdue: 1, open: 2, waiting: 0, done: 7 };
    const pending = [{ before: late, now: applied(late, change('fixed', { date: '2027-01-12' })) }];
    const open = withPending({ counts, rows: [late, action] }, pending, 'open', noon);
    expect(open.rows.map(({ id }) => id)).toEqual(['a']);
    expect(open.counts).toEqual({ overdue: 0, open: 1, waiting: 0, done: 8 });
    // The list from the server has it at its old place, or perhaps at the new one already.
    const old = { ...action, id: 'c', status: 'closed' as const };
    expect(withPending({ counts, rows: [old] }, pending, 'done', noon).rows.map(({ id }) => id)).toEqual(['b', 'c']);
    expect(countsOf([late, action, old], noon)).toEqual({ overdue: 1, open: 2, waiting: 0, done: 1 });
    // In the list of all of them it stays where it is.
    const all = withPending({ counts, rows: [late, action, old] }, pending, 'all', noon);
    expect(all.rows.map(({ id, status }) => `${id} ${status}`)).toEqual(['b closed', 'a open', 'c closed']);
    expect(countIn(all.counts, 'all')).toBe(9);
  });

  it('is in a narrowed list by the same rules as on the server', () => {
    const outside = { ...action, fixerUserId: '', fixerEmail: 'ravi@cold.example' };
    const fit = (narrow: Partial<typeof everything>, of = action) => fits({ ...everything, ...narrow }, 'Harbour Street', of);
    expect([fit({}), fit({ search: ' SEAL' }), fit({ search: 'harbour' }), fit({ search: 'ravi l' }), fit({ search: 'cold.ex' }, outside)]).toEqual([true, true, true, true, true]);
    expect([fit({ search: 'seal below' }), fit({ search: 'cold.ex' })]).toEqual([false, false]);
    expect([fit({ site: 's' }), fits({ ...everything, site: 's' }, 'Mill Road', action), fits({ ...everything, site: 's' }, undefined, action)]).toEqual([true, false, false]);
    expect([fit({ fixer: 'u' }), fit({ fixer: 'ravi@cold.example' }, outside), fit({ fixer: 'u' }, outside)]).toEqual([true, true, false]);
    expect([fit({ priority: 'High' }), fit({ priority: 'Low' }), fit({ search: 'seal', site: 's', fixer: 'u', priority: 'Low' })]).toEqual([true, false, false]);
  });
});

describe('the form', () => {
  const draft = (more: Partial<Draft>): Draft => ({ ...noDraft, text: 'Seal ordered', ...more });

  it('says what is missing', () => {
    expect(draftProblem(draft({ text: ' ' }), action, 0, '2027-01-12')).toBe('Write a comment first');
    expect(draftProblem(draft({}), action, 0, '2027-01-12')).toBe('');
    expect(draftProblem(draft({ status: 'closed' }), action, 1, '2027-01-12')).toBe('Check the date');
    expect(draftProblem(draft({ status: 'closed', date: '2027-01-13' }), action, 1, '2027-01-12')).toBe('Check the date');
    expect(draftProblem(draft({ status: 'closed', date: '2027-01-12' }), action, 0, '2027-01-12')).toBe('Add a photo of the fix');
    expect(draftProblem(draft({ status: 'closed', date: '2027-01-12' }), action, 1, '2027-01-12')).toBe('');
  });

  it('takes the step that the chosen status needs', () => {
    const step = (status: Draft['status'], from: 'open' | 'in_progress') => stepOf(draft({ status }), { status: from });
    expect([step('', 'open'), step('open', 'open'), step('in_progress', 'open'), step('closed', 'open')]).toEqual(['comment', 'comment', 'start', 'fixed']);
    expect([step('', 'in_progress'), step('open', 'in_progress'), step('in_progress', 'in_progress'), step('closed', 'in_progress')]).toEqual(['comment', 'stop', 'comment', 'fixed']);
  });

  it('gets back the work of changes that did not get through', () => {
    const refused = [change('start', { text: 'Looked at it' }), change('fixed', { text: 'New seal', date: '2027-01-11' })];
    expect(usedAgain(noDraft, refused)).toEqual({ status: 'closed', text: 'Looked at it\n\nNew seal', date: '2027-01-11' });
    expect(usedAgain(draft({ status: 'in_progress' }), refused.slice(0, 1))).toEqual({ status: 'in_progress', text: 'Looked at it\n\nSeal ordered', date: '' });
  });
});

describe('words', () => {
  it('say how an action stands', () => {
    const of = (more: Partial<ActionDetail>) => standing({ ...action, ...more }, noon);
    expect(of({})).toEqual({ look: 'due', text: 'Due Thu 14 January' });
    expect(of({ dueDate: '2027-01-11' })).toEqual({ look: 'late', text: '1 day late' });
    expect(of({ dueDate: '2028-01-11' }).text).toBe('Due Tue 11 January 2028');
    expect(of({ status: 'waiting', fixedOn: '2027-01-11' })).toEqual({ look: 'open', text: 'Fixed Mon 11 January' });
    expect(of({ status: 'closed', closedOn: '2027-01-09' })).toEqual({ look: 'pass', text: 'Closed Sat 9 January' });
    expect(of({ status: 'closed', closedOn: '2027-01-09', needsApproval: true }).text).toBe('Approved Sat 9 January');
  });

  it('give the time at the site, and both times for what was done offline', () => {
    const at = '2027-01-12T23:30:00Z';
    expect(eventTime({ at, phoneAt: '' }, 'Europe/London', noon)).toBe('Tue 12 January, 23:30');
    expect(eventTime({ at, phoneAt: '2027-01-12T09:00:00Z' }, 'Europe/Paris', noon)).toBe('Tue 12 January, 10:00, arrived Wed 13 January, 00:30');
  });
});

describe('the form of a link', () => {
  const draft: Draft = { status: 'closed', text: 'New seal', date: '2027-01-11' };
  const work = { draft, photos: ['p', 'q'], tried: { id: 'fixed', draft }, sent: false };
  const through = applied(action, change('fixed'), [photo, { ...photo, id: 'q' }]);

  it('is empty once its step got through, with or without an answer', () => {
    expect(leftOf(work, through)).toEqual({ ...noWork, sent: true });
    expect(leftOf(work, action, 'fixed')).toMatchObject({ draft: noDraft });
  });

  it('keeps everything while the step is not there, also when somebody else did something', () => {
    expect(leftOf(work, action)).toEqual(work);
    expect(leftOf(work, applied(action, change('comment')), 'ask_time')).toEqual(work);
  });

  it('keeps what came after the step, and no photo that the step took', () => {
    const typed = { ...draft, text: 'New seal and a new hinge' };
    expect(leftOf({ ...work, draft: typed, photos: ['p', 'q', 'r'] }, through)).toEqual({ draft: typed, photos: ['r'], sent: false });
  });
});
