import { expect, test } from 'vitest';
import type { Content, Question } from './api/types';
import { newQuestion } from './building';
import { changed, isUsual, usualAnswers } from './usual';

function question(id: string, part: Partial<Question> = {}): Question {
  const made = newQuestion();
  const answers = made.answers.map((answer) => ({ ...answer, id: answer.name.toLowerCase() }));
  return { ...made, id, text: id, answers, defaultAnswer: 'pass', ...part };
}

const contentOf = (...questions: Question[]): Content => ({ sections: [{ id: 's', name: 'Room', groups: [{ id: 'g', name: '', questions }] }] });

test('fills in the usual answers when an audit starts, also of a hidden question', () => {
  const content = contentOf(
    question('door', { defaultComment: 'All closed' }),
    question('none', { defaultAnswer: '' }),
    question('gone', { defaultAnswer: 'maybe' }),
    question('off', { active: false }),
    question('note', { type: 'text' }),
    question('lock', { showIf: { questionId: 'door', is: true, answerId: 'fail' } }),
  );
  expect(usualAnswers(content, 'a')).toEqual([
    { auditId: 'a', questionId: 'door', value: 'pass', comment: 'All closed', rev: 1 },
    { auditId: 'a', questionId: 'lock', value: 'pass', comment: '', rev: 1 },
  ]);
});

test('knows an answer that nobody touched', () => {
  const door = question('door');
  const [filled] = usualAnswers(contentOf(door), 'a');
  expect(isUsual(door, filled)).toBe(true);
  expect(isUsual(door, undefined)).toBe(false);
  // Chosen by hand, or with a comment: the person has looked at it.
  expect(isUsual(door, changed(filled!, { value: 'pass' }, door))).toBe(false);
  expect(isUsual(door, changed(filled!, { comment: 'Seen' }, door))).toBe(false);
  // The first answer of a question with no usual one.
  expect(isUsual(question('door', { defaultAnswer: '' }), filled)).toBe(false);
});

test('brings the usual comment with the first answer, and never over a comment', () => {
  const door = question('door', { defaultAnswer: '', defaultComment: 'All closed' });
  const empty = { auditId: 'a', questionId: 'door', value: null, comment: '', rev: 0 };
  const first = changed(empty, { value: 'fail' }, door);
  expect(first).toMatchObject({ value: 'fail', comment: 'All closed', rev: 1 });
  expect(changed({ ...empty, comment: 'Mine' }, { value: 'fail' }, door).comment).toBe('Mine');
  // It was taken out by hand, so it stays out.
  const without = changed(first, { comment: '' }, door);
  expect(changed(without, { value: 'pass' }, door).comment).toBe('');
  expect(changed(empty, { comment: 'Only a comment' }, door)).toMatchObject({ value: null, comment: 'Only a comment' });
});
