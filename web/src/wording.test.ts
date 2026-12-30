import { expect, it } from 'vitest';
import type { Answer, Content, Question } from './api/types';
import { edges } from './edges';
import { readNumber } from './parts/AnswerInput';
import { score } from './scoring';
import { answerText, countsText, criticalText, limitsText, numbered, offlineText, outcomeTitle, removalText, restText, scoreText } from './wording';

const answers: Answer[] = [
  { id: 'pass', name: 'Pass', score: 100, colour: '', countsAsFailed: false, photoRequired: false, commentRequired: false, failsAudit: false },
  { id: 'fail', name: 'Fail', score: 0, colour: '', countsAsFailed: true, photoRequired: false, commentRequired: false, failsAudit: true },
  { id: 'na', name: 'N/A', score: null, colour: '', countsAsFailed: false, photoRequired: false, commentRequired: false, failsAudit: false },
];
const question = (id: string, more: Partial<Question> = {}) => ({ id, type: 'buttons', text: `Point ${id}`, active: true, weight: 1, min: null, max: null, unit: '', answers, ...more }) as Question;
const content: Content = {
  sections: [
    { id: 's1', name: 'One', groups: [{ id: 'g1', name: '', questions: [question('a'), question('off', { active: false })] }] },
    { id: 's2', name: 'Two', groups: [{ id: 'g2', name: '', questions: [question('b'), question('c')] }] },
  ],
} as Content;

function words(given: Record<string, string>) {
  const outcome = score(content, given);
  return [outcomeTitle(outcome, numbered(content).length - outcome.unanswered), scoreText(outcome), criticalText(content, outcome), countsText(outcome), restText(outcome)];
}

it('says of an audit only what the answers say', () => {
  expect(words({})).toEqual(['Nothing answered', 'No score', '', '0 passed, none failed', '3 unanswered']);
  expect(words({ a: 'na', b: 'na', c: 'na' })).toEqual(['Nothing scored', 'No score', '', '0 passed, none failed', '3 not applicable']);
  expect(words({ a: 'pass', b: 'na' })).toEqual(['No critical failures', '100%', '', '1 passed, none failed', '1 unanswered, 1 not applicable']);
  expect(words({ a: 'pass', b: 'fail', c: 'pass' })).toEqual(['This audit failed', '67%', 'Critical failure: Point b.', '2 passed, 1 failed', '']);
  expect(words({ a: 'fail', b: 'fail', c: 'fail' })).toEqual(['This audit failed', '0%', 'Critical failures: questions 1, 2 and 3.', '0 passed, 3 failed', '']);
});

it('says what goes when an audit is removed', () => {
  expect(removalText(7, 1, 0, 0)).toBe('7 answers and 1 action will be removed. This cannot be undone.');
  expect(removalText(1, 0, 0, 0)).toBe('1 answer will be removed. This cannot be undone.');
  expect(removalText(3, 2, 4, 1)).toBe('3 answers, 2 actions, 4 photos and 1 attached file will be removed. This cannot be undone.');
  expect(removalText(0, 0, 0, 0)).toBe('The audit will be removed. This cannot be undone.');
});

it('says what waits to be sent', () => {
  const none = { audits: 0, photos: 0, files: 0, removals: 0, sites: 0, settings: 0, sends: 0, changes: 0, messages: 0 };
  const line = (some: Partial<typeof none>) => offlineText({ ...none, ...some }, 'phone');
  expect(line({})).toBe('Offline. Nothing is waiting to be sent');
  expect(line({ audits: 1 })).toBe('Offline. 1 audit is saved on this phone, waiting to be sent');
  expect(line({ removals: 1 })).toBe('Offline. 1 removal is saved on this phone, waiting to be sent');
  expect(line({ settings: 1 })).toBe('Offline. Your settings are saved on this phone, waiting to be sent');
  expect(line({ sends: 1 })).toBe('Offline. 1 email is saved on this phone, waiting to be sent');
  expect(line({ audits: 1, sends: 2 })).toBe('Offline. 1 audit and 2 emails are saved on this phone, waiting to be sent');
  expect(line({ messages: 2 })).toBe('Offline. 2 read messages are saved on this phone, waiting to be sent');
  expect(line({ audits: 2, photos: 3, files: 1, sites: 1, settings: 1 })).toBe(
    'Offline. 2 audits, 3 photos, 1 attached file, 1 new site and your settings are saved on this phone, waiting to be sent',
  );
});

it('numbers the questions that are asked', () => {
  expect(numbered(content).map(({ number, question }) => [number, question.id])).toEqual([[1, 'a'], [2, 'b'], [3, 'c']]);
});

it('writes every kind of answer', () => {
  expect(answerText(question('a'), 'na')).toBe('N/A');
  expect(answerText(question('a'), 'gone')).toBe('Not answered');
  expect(answerText(question('a', { type: 'temperature', unit: '°C' }), 0)).toBe('0 °C');
  expect(answerText(question('a', { type: 'date' }), '2027-01-12')).toBe('Tue 12 January 2027');
  expect(answerText(question('a', { type: 'datetime' }), '2027-01-12T07:40')).toBe('Tue 12 January 2027, 07:40');
  expect(answerText(question('a', { type: 'text' }), '  ')).toBe('Not answered');
});

it('writes the limits of a number, and reads one with a comma or a point', () => {
  expect(limitsText(question('a', { min: 0, max: 5, unit: '°C' }))).toBe('Between 0 and 5 °C');
  expect(limitsText(question('a', { max: 5, unit: '°C' }))).toBe('5 °C or below');
  expect(limitsText(question('a', { min: 63 }))).toBe('63 or above');
  expect(limitsText(question('a'))).toBe('');
  expect(['4.5', ' 4,5 ', '-18', '0'].map(readNumber)).toEqual([4.5, 4.5, -18, 0]);
  expect(['', '-', '4.', '1e3', '4.5.1', 'cold', 'Infinity'].map(readNumber)).toEqual(Array(7).fill(null));
});

it('keeps any name inside the text of the printed footer', () => {
  const css = edges('A "quoted" \\ name } </style> & a\nline', '');
  expect(css).toContain('content: "A \\22 quoted\\22  \\5c  name \\7d  \\3c \\2f style\\3e  \\26  a\\a line"');
  expect(css).not.toContain('top');
  expect(edges('Café Zoë, 北京', 'Waiting')).toMatch(/@top-center { content: "Waiting".*"Café Zoë, 北京"/);
});
