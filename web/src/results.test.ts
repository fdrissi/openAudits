import { expect, test } from 'vitest';
import type { Compared, FieldChoice, Figures, Periods, ResultChoices } from './api/types';
import { shortDay } from './dates';
import { narrowOf } from './reports';
import { answersText, askedOf, averageText, byAnswers, comparedBy, comparedName, failedText, filterWords, leftOutText, moreText, percentText, periodsText, pointsText, scoredText, summaryRows, tagsFor, unfinishedText } from './results';

const figures = (part: Partial<Figures> = {}): Figures => ({ audits: 0, withoutScore: 0, score: null, passed: 0, failed: 0, notApplicable: 0, critical: 0, ...part });

test('a percentage changes in points, a number of things in how many', () => {
  expect([null, 0, 1, -1, 25, -100].map(pointsText)).toEqual(['Nothing to compare', 'No change', '1 point higher', '1 point lower', '25 points higher', '100 points lower']);
  expect(moreText(4, 4)).toBe('No change');
  expect(moreText(5, 4)).toBe('1 more');
  expect(moreText(0, 1200)).toBe('1,200 fewer');
});

test('no score, no audits and nought are three things', () => {
  expect(percentText(0)).toBe('0%');
  expect(percentText(null)).toBe('None');
  expect(averageText({ audits: 2, score: 0 })).toBe('0%');
  expect(averageText({ audits: 2, score: null })).toBe('No score');
  expect(averageText({ audits: 0, score: null })).toBe('No audits');
  expect(scoredText(figures({ audits: 1 }))).toBe('of 1 audit');
  expect(scoredText(figures({ audits: 1200, withoutScore: 1 }))).toBe('of 1,200 audits, 1 without a score');
});

test('the summary words every change in the same way', () => {
  const compared: Compared = { this: figures({ audits: 3, withoutScore: 1, score: 81, failed: 2, critical: 1 }), before: figures({ audits: 1, score: 88, failed: 2 }), change: -7 };
  expect(summaryRows(compared).map(({ name, now, before, change }) => [name, now, before, change])).toEqual([
    ['Average score', '81%', '88%', '7 points lower'],
    ['Audits', '3', '1', '2 more'],
    ['Failed questions', '2', '2', 'No change'],
    ['Critical failures', '1', '0', '1 more'],
  ]);
  expect(summaryRows(compared)[0]?.detail).toBe('1 audit without a score');
  expect(summaryRows({ this: compared.this, before: figures(), change: null })[0]).toMatchObject({ before: 'No audits', change: 'Nothing to compare' });
});

test('both periods are written in dates, and one that is not over is said', () => {
  const periods: Periods = { kind: 'week', this: { from: '2026-12-28', to: '2027-01-01' }, before: { from: '2026-12-21', to: '2026-12-25' }, unfinished: true };
  expect(periodsText(periods)).toBe('28 December 2026 to 1 January 2027, compared with 21 to 25 December 2026');
  expect(unfinishedText(periods)).toBe('The week is not over, so it is compared with the same days of the one before.');
  expect(unfinishedText({ ...periods, unfinished: false })).toBe('');
});

test('audits that are left out are counted in words', () => {
  expect(leftOutText({ waiting: 0, sentBack: 0 })).toBe('');
  expect(leftOutText({ waiting: 1, sentBack: 0 })).toBe('1 audit waits for approval, and is not counted.');
  expect(leftOutText({ waiting: 0, sentBack: 2 })).toBe('2 audits were sent back to the auditor, and are not counted.');
  expect(leftOutText({ waiting: 3, sentBack: 1 })).toBe('3 audits wait for approval and 1 was sent back to the auditor, and are not counted.');
});

test('N/A is named only where there is one', () => {
  expect(answersText({ passed: 1200, failed: 0, notApplicable: 0 })).toBe('1,200 passed, 0 failed');
  expect(answersText({ passed: 0, failed: 1, notApplicable: 2 })).toBe('0 passed, 1 failed, 2 N/A');
  expect(failedText({ failed: 0, notApplicable: 0 })).toBe('None failed');
  expect(failedText({ failed: 2, notApplicable: 1 })).toBe('2 failed, 1 N/A');
});

test('only a list that all these audits have is something to compare by', () => {
  const field = (id: string, type: FieldChoice['type'], checklistId = ''): FieldChoice => ({ id, checklistId, label: id, type, choices: [] });
  const fields = [field('shift', 'list'), field('order', 'text'), field('oven', 'list', 'c1')];
  const own = (checklist: string) => comparedBy(fields, checklist).slice(4).map(({ id }) => id);
  expect(own('')).toEqual(['shift']);
  expect(own('c1')).toEqual(['shift', 'oven']);
  expect(own('c2')).toEqual(['shift']);
  expect(comparedBy(fields, '').slice(0, 4).map(({ id }) => byAnswers(id))).toEqual([false, true, true, false]);
  expect(comparedName({ name: '' })).toBe('Not filled in');
});

test('a report tag is offered once, and only for the checklist chosen', () => {
  const tags = [
    { checklistId: '', code: 'HYG', description: 'Hygiene' },
    { checklistId: 'c1', code: 'hyg', description: '' },
    { checklistId: 'c2', code: 'FIRE', description: '' },
  ];
  expect(tagsFor(tags, '').map(({ id }) => id).sort()).toEqual(['FIRE', 'hyg']);
  expect(tagsFor(tags, 'c1').map(({ name }) => name)).toEqual(['hyg']);
  expect(tagsFor(tags, 'c2').map(({ name }) => name)).toEqual(['HYG, Hygiene', 'FIRE']);
});

test('an address gives its period and filters, and nothing it does not know', () => {
  expect(askedOf('period=dates&from=2027-01-01&to=2027-01-05&site=s1&f.shift=Early&by=person&words=cold')).toMatchObject({
    period: 'dates', from: '2027-01-01', to: '2027-01-05', narrow: { site: 's1', 'f.shift': 'Early' },
  });
  expect(askedOf('').period).toBe('month');
  expect(askedOf('period=century').period).toBe('month');
  expect(askedOf('period=toString').period).toBe('month');
});

test('the filters are said in words', () => {
  const choices = {
    departments: [], sites: [{ id: 's1', name: 'Harbour Street' }], checklists: [], auditors: [], tags: [],
    fields: [{ id: 'shift', checklistId: '', label: 'Shift', type: 'list', choices: ['Early'] }],
  } as unknown as ResultChoices;
  const words = (address: string) => filterWords(narrowOf(address), choices);
  expect(words('')).toEqual([]);
  expect(words('site=s1&result=failed&f.shift=Early')).toEqual(['Site: Harbour Street', 'Failed audits only', 'Shift: Early']);
  expect(words('auditor=gone&result=passed')).toEqual(['Auditor: another one', 'No failed audits']);
});

test('a short day has the year only when it is another one', () => {
  expect(shortDay('2027-01-12', '2027-01-12')).toBe('Today');
  expect(shortDay('2027-01-11', '2027-01-12')).toBe('Mon 11 Jan');
  expect(shortDay('2026-12-31', '2027-01-12')).toBe('31 Dec 2026');
});
