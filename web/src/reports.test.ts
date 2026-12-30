import { expect, test } from 'vitest';
import type { AuditRow, FieldChoice, Site } from './api/types';
import { contentsText, filterOf, fitsNarrow, narrowOf, queryOf, reasonsOf, untilText, type Narrow } from './reports';

const narrow = (set: Partial<Narrow> = {}) => narrowOf(queryOf(set as Narrow));
const fields: FieldChoice[] = [
  { id: 'shift', checklistId: '', label: 'Shift', type: 'list', choices: ['Early', 'Early late'] },
  { id: 'order', checklistId: '', label: 'Order', type: 'text', choices: [] },
  { id: 'covers', checklistId: '', label: 'Covers', type: 'number', choices: [] },
];
// Midnight has passed in Auckland and not in London.
const now = new Date('2027-01-11T12:00:00Z');
const sites = [
  { id: 'london', timeZone: 'Europe/London' },
  { id: 'auckland', timeZone: 'Pacific/Auckland' },
] as Site[];
const row = (part: Partial<AuditRow> = {}) =>
  ({ siteId: 'london', checklistId: 'c1', departmentId: 'd1', auditorId: 'tom', date: '2027-01-11', status: 'finished', result: 'passed', ...part }) as AuditRow;
const fits = (set: Partial<Narrow>, part: Partial<AuditRow> = {}) => fitsNarrow(row(part), narrow(set), sites, fields, now);

test('an address has only what is set, and gives the same filter for a job', () => {
  const some = narrow({ search: 'mill & bar', days: '30', status: 'waiting', archived: '1' });
  expect(queryOf(some)).toBe('search=mill+%26+bar&days=30&status=waiting&archived=1');
  expect(queryOf(narrow())).toBe('');
  expect(filterOf(some)).toEqual({
    search: 'mill & bar', days: 30, from: '', to: '', departmentId: '', siteId: '', checklistId: '', auditorId: '', status: 'waiting', archived: true,
  });
  expect(filterOf(narrow({ result: 'failed' }))).toMatchObject({ days: 0, result: 'failed', archived: false });
});

test('days are counted in the time zone of the site', () => {
  expect(fits({ days: '7' }, { date: '2027-01-05' })).toBe(true);
  expect(fits({ days: '7' }, { date: '2027-01-04' })).toBe(false);
  // There it is the 12th.
  expect(fits({ days: '7' }, { date: '2027-01-05', siteId: 'auckland' })).toBe(false);
  expect(fits({ days: '7' }, { date: '2027-01-06', siteId: 'auckland' })).toBe(true);
});

test('each filter alone and in pairs', () => {
  expect(fits({})).toBe(true);
  expect(fits({ from: '2027-01-11', to: '2027-01-11' })).toBe(true);
  expect(fits({ from: '2027-01-12' })).toBe(false);
  expect(fits({ to: '2027-01-10' })).toBe(false);
  for (const [name, right, wrong] of [['site', 'london', 'auckland'], ['checklist', 'c1', 'c2'], ['department', 'd1', 'd2'], ['auditor', 'tom', 'priya']] as const) {
    expect(fits({ [name]: right })).toBe(true);
    expect(fits({ [name]: wrong })).toBe(false);
    expect(fits({ [name]: right, from: '2027-01-12' })).toBe(false);
  }
  expect(fits({ result: 'failed' }, { result: 'failed' })).toBe(true);
  expect(fits({ result: 'failed' })).toBe(false);
  expect(fits({ result: 'not_failed' })).toBe(true);
  // One that nobody signed has no result yet.
  expect(fits({ result: 'not_failed' }, { status: 'in_progress' })).toBe(false);
});

test('extra fields in the address, in a job and for the audits on this phone', () => {
  const some = narrow({ 'f.shift': 'Early', 'f.order': '' });
  expect(some['f.order']).toBeUndefined();
  expect(queryOf(some)).toBe('f.shift=Early');
  expect(filterOf(some).fields).toEqual({ shift: 'Early' });
  expect(filterOf(narrow({ site: 'london' }))).not.toHaveProperty('fields');

  const filled = { fields: [{ id: 'shift', label: 'Shift', value: 'Early late' }, { id: 'order', label: 'Order', value: 'PO 12 Übergabe' }, { id: 'covers', label: 'Covers', value: '120.5' }] };
  expect(fits({ 'f.shift': 'Early late' }, filled)).toBe(true);
  expect(fits({ 'f.shift': 'Early' }, filled)).toBe(false);
  expect(fits({ 'f.order': 'übergabe' }, filled)).toBe(true);
  expect(fits({ 'f.order': '13' }, filled)).toBe(false);
  expect(fits({ 'f.covers': '0120,50' }, filled)).toBe(true);
  expect(fits({ 'f.covers': '120' }, filled)).toBe(false);
  expect(fits({ 'f.covers': 'many' }, { fields: [{ id: 'covers', label: 'Covers', value: '' }] })).toBe(false);
  expect(fits({ 'f.shift': 'Early late', 'f.covers': '120' }, filled)).toBe(false);
  expect(fits({ 'f.shift': 'Early late', site: 'auckland' }, filled)).toBe(false);
  expect(fits({ 'f.order': 'PO' })).toBe(false);
});

test('the ones left out are said once for each reason', () => {
  const one = (name: string, reason: string, id = name) => ({ id, name, reason });
  expect(reasonsOf([])).toEqual([]);
  expect(reasonsOf([one('A', 'Waits.'), one('B', 'On a phone.'), one('C', 'Waits.')])).toEqual([
    { reason: 'Waits.', those: 'A; C' },
    { reason: 'On a phone.', those: 'B' },
  ]);
  expect(reasonsOf(['A', 'B', 'C', 'D', 'E', 'F', 'G'].map((name) => one(name, 'Waits.')))[0]!.those).toBe('A; B; C; D; E and 2 more');
  // Of one that is outside the access of the person not even the name is there.
  expect(reasonsOf([one('', 'Not there.', '1'), one('', 'Not there.', '2')])).toEqual([{ reason: 'Not there.', those: '2 reports' }]);
  expect(reasonsOf([one('', 'Not there.', '1')], 'photo')).toEqual([{ reason: 'Not there.', those: '1 photo' }]);
  expect(reasonsOf([one('A', 'Not there.'), one('', 'Not there.', '2')])).toEqual([{ reason: 'Not there.', those: 'A and 1 more' }]);
});

test('what a file has in it, and until when it is there', () => {
  expect(contentsText({ kind: 'pdfs', total: 34 })).toBe('34 PDFs');
  expect(contentsText({ kind: 'pdfs', total: 1 })).toBe('1 PDF');
  expect(contentsText({ kind: 'photos', total: 12 })).toBe('12 photos');
  expect(contentsText({ kind: 'export', what: 'answers', total: 1200 })).toMatch(/^every answer of 1,?200 reports$/);
  expect(contentsText({ kind: 'export', what: 'summary', total: 1 })).toBe('a summary of 1 report');
  expect(untilText('2027-01-12T14:20:00Z', now, 'Europe/London')).toBe('tomorrow 14:20');
  expect(untilText('2027-01-11T23:59:00Z', now, 'Europe/London')).toBe('today 23:59');
  expect(untilText('2027-01-11T23:59:00Z', now, 'Pacific/Auckland')).toBe('today 12:59');
});
