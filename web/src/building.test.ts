import { expect, test } from 'vitest';
import type { Content, Question } from './api/types';
import * as build from './building';
import { numbered } from './wording';

function ask(id: string, change: Partial<Question> = {}): Question {
  const question = build.newQuestion();
  const answers = question.answers.map((answer) => ({ ...answer, id: `${id}-${answer.name}` }));
  return { ...question, id, text: id, answers, action: { ...question.action, answerIds: [`${id}-Fail`] }, ...change };
}

// Two sections: a group without a name (a, b), a named group (c), and one more section (d).
function checklist(): Content {
  return {
    sections: [
      { id: 's1', name: 'Kitchen', groups: [{ id: 'g1', name: '', questions: [ask('a'), ask('b')] }, { id: 'g2', name: 'Cooling', questions: [ask('c')] }] },
      { id: 's2', name: 'Store', groups: [{ id: 'g3', name: '', questions: [ask('d')] }] },
      { id: 's3', name: 'Yard', groups: [{ id: 'g4', name: '', questions: [] }] },
    ],
  };
}

const order = (content: Content) => content.sections.map((section) => section.groups.map((group) => group.questions.map((q) => q.id).join('')).join('|')).join(' / ');
const find = (content: Content, id: string) => build.rowsOf(content).find((row) => row.question.id === id)!.question;

test('a question moves through its group, the next group and the next section, and back', () => {
  let content = checklist();
  expect(order(content)).toBe('ab|c / d / ');
  const down = ['ba|c / d / ', 'b|ac / d / ', 'b|ca / d / ', 'b|c / ad / ', 'b|c / da / ', 'b|c / d / a', 'b|c / d / a'];
  for (const wanted of down) {
    content = build.move(content, 'a', 1);
    expect(order(content)).toBe(wanted);
  }
  const up = ['b|c / da / ', 'b|c / ad / ', 'b|ca / d / ', 'b|ac / d / ', 'ba|c / d / ', 'ab|c / d / ', 'ab|c / d / '];
  for (const wanted of up) {
    content = build.move(content, 'a', -1);
    expect(order(content)).toBe(wanted);
  }
});

test('a dragged question goes next to another one or into another section', () => {
  const content = checklist();
  expect(order(build.place(content, 'a', 'b', true))).toBe('ba|c / d / ');
  expect(order(build.place(content, 'd', 'a', false))).toBe('dab|c /  / ');
  expect(order(build.place(content, 'a', 'c', true))).toBe('b|ca / d / ');
  expect(order(build.place(content, 'a', 'a', true))).toBe('ab|c / d / ');
  expect(order(build.enter(content, 'a', 's2'))).toBe('b|c / ad / ');
  expect(order(build.enter(content, 'd', 's1'))).toBe('ab|cd /  / ');
  expect(order(build.enter(content, 'a', 's3'))).toBe('b|c / d / a');
  expect(order(build.enter(content, 'a', 's1'))).toBe('ab|c / d / ');
  expect(order(build.regroup(content, 'a', 'g2'))).toBe('b|ca / d / ');
  expect(order(build.regroup(content, 'c', ''))).toBe('abc| / d / ');
});

test('only what changed becomes a new object', () => {
  const content = checklist();
  const next = build.editQuestion(content, 'a', (question) => ({ ...question, text: 'New' }));
  expect(find(next, 'a').text).toBe('New');
  expect(find(next, 'b')).toBe(find(content, 'b'));
  expect(next.sections[1]).toBe(content.sections[1]);
});

test('a copy has its own ids and points to itself', () => {
  const content = build.editQuestion(checklist(), 'b', (question) => ({ ...question, defaultAnswer: 'b-Pass', showIf: { questionId: 'a', is: true, answerId: 'a-Pass' } }));
  const made = build.copyQuestion(content, 'b')!;
  expect(order(made.content)).toBe(`ab${made.copy.id}|c / d / `);
  const ids = build.rowsOf(made.content).flatMap(({ question }) => [question.id, ...question.answers.map((answer) => answer.id)]);
  expect(new Set(ids).size).toBe(ids.length);
  expect(made.copy.defaultAnswer).toBe(made.copy.answers[0]!.id);
  expect(made.copy.action.answerIds).toEqual([made.copy.answers[1]!.id]);
  expect(made.copy.showIf).toEqual({ questionId: 'a', is: true, answerId: 'a-Pass' });
  expect(find(made.content, 'b')).toBe(find(content, 'b'));
});

test('a deleted question comes back to its place, also after other changes', () => {
  const content = checklist();
  const place = build.placeOf(content, 'b')!;
  const without = build.deleteQuestion(content, 'b');
  const b = find(content, 'b');
  expect(order(without)).toBe('a|c / d / ');
  expect(order(build.putBack(without, b, place))).toBe('ab|c / d / ');
  expect(order(build.putBack(build.move(without, 'a', 1), b, place))).toBe('b|ac / d / ');
  expect(order(build.putBack(build.removeGroup(without, 'g1'), b, place))).toBe('cb / d / ');
  expect(order(build.putBack(build.removeSection(without, 's1'), b, place))).toBe('d / b');
  expect(order(build.putBack({ sections: [] }, b, place))).toBe('b');
  expect(build.putBack(content, b, place)).toBe(content);
});

test('a removed answer comes back with what it did', () => {
  const question = ask('a', { defaultAnswer: 'a-Fail' });
  const without = build.withoutAnswer(question, 'a-Fail');
  expect(without.answers.map((answer) => answer.name)).toEqual(['Pass', 'N/A']);
  expect([without.defaultAnswer, without.action.answerIds]).toEqual(['', []]);
  expect(build.withAnswerBack(without, question, 'a-Fail')).toEqual(question);
});

test('another set of answers keeps the marks of the failed ones and the ids of equal names', () => {
  const question = ask('a');
  const critical = { ...question, defaultAnswer: 'a-N/A', answers: question.answers.map((answer) => (answer.name === 'Fail' ? { ...answer, failsAudit: true, photoRequired: true } : answer)) };
  const next = build.withSet(critical, 'yesna');
  expect(next.answers.map(({ name, failsAudit, photoRequired }) => [name, failsAudit, photoRequired])).toEqual([['Yes', false, false], ['No', true, true], ['N/A', false, false]]);
  expect(next.action.answerIds).toEqual([next.answers[1]!.id]);
  expect(next.defaultAnswer).toBe('a-N/A');
  expect(next.answers[2]!.id).toBe('a-N/A');
  expect(build.setOf(next.answers)).toBe('yesna');
  expect(build.setOf(build.withoutAnswer(next, 'a-N/A').answers)).toBe('yes');
});

test('changing the type and back keeps the answers', () => {
  const own = { ...ask('a'), answers: [build.newAnswer(ask('x')), build.newAnswer(ask('y'))] };
  const text = build.withType(own, 'text');
  expect(build.withType(text, 'list').answers).toEqual(own.answers);
  expect(build.setOf(build.withType(own, 'checkbox').answers)).toBe('tick');
  expect(build.withType(own, 'temperature').unit).toBe('°C');
  expect(build.withType(build.withType(own, 'temperature'), 'number').unit).toBe('');
});

test('the page names the questions that lost what they point to', () => {
  const content = build.editQuestion(checklist(), 'c', (question) => ({ ...question, showIf: { questionId: 'a', is: true, answerId: 'a-Pass' } }));
  expect(build.affected(content)).toEqual([]);
  const said = (changed: Content) => build.affected(changed).map(({ number, field }) => [number, field]);
  expect(said(build.deleteQuestion(content, 'a'))).toEqual([[2, 'showIf']]);
  expect(said(build.place(content, 'a', 'd', true))).toEqual([[2, 'showIf']]);
  expect(said(build.editQuestion(content, 'a', (question) => build.withoutAnswer(question, 'a-Pass')))).toEqual([[3, 'showIfAnswer']]);
  // A rule that is not filled in yet is no loss.
  expect(said(build.editQuestion(content, 'c', (question) => ({ ...question, showIf: { questionId: '', is: true, answerId: '' } })))).toEqual([]);
});

test('a question that is not active has no number, and the others have the same one as on phones and in reports', () => {
  const off = (id: string, content = checklist()) => build.editQuestion(content, id, (question) => ({ ...question, active: false }));
  const content = build.editQuestion(off('b'), 'd', (question) => ({ ...question, showIf: { questionId: 'c', is: true, answerId: 'c-Pass' } }));
  const rows = build.rowsOf(content);
  const [a, b, c, d] = rows as [build.Row, build.Row, build.Row, build.Row];
  expect(rows.map(({ index, number }) => [index, number])).toEqual([[0, 1], [1, null], [2, 2], [3, 3]]);
  expect(rows.flatMap(({ number, question }) => (number ? [[number, question.id]] : []))).toEqual(numbered(content).map(({ number, question }) => [number, question.id]));
  expect(rows.map(build.titleOf)).toEqual(['Question 1', 'Question that is not active', 'Question 2', 'Question 3']);
  // What a rule can look at goes by the place, not by the number.
  expect(build.targets(rows, d).map(({ question }) => question.id)).toEqual(['a', 'c']);
  expect(build.targets(rows, b).map(({ question }) => question.id)).toEqual(['a']);
  expect(build.ruleInWords(d.question, rows)).toBe('Shown only if question 2 is Pass.');
  expect(build.ruleInWords({ ...a.question, showIf: { questionId: 'b', is: true, answerId: 'b-Pass' } }, rows)).toBe('Depends on a question that is not active');
  expect([a, b, c].map((row) => build.placeInWords(rows, row))).toEqual(['Now question 1, in Kitchen.', 'Now after question 1, in Kitchen.', 'Now question 2, in Kitchen.']);
  const first = build.rowsOf(off('a'));
  expect(build.placeInWords(first, first[0]!)).toBe('Now before every active question, in Kitchen.');
});

test('sections and groups are added, moved and removed', () => {
  let content = build.addSection(checklist());
  expect(content.sections.at(-1)!.name).toBe('Section 4');
  content = build.sectionUp(content, 's2');
  expect(order(content)).toBe('d / ab|c /  / ');
  expect(build.sectionUp(content, 's2')).toBe(content);
  content = build.addQuestion(content, 's3', ask('e'));
  content = build.addGroup(content, 's3', ask('f'));
  content = build.addGroup(content, 's3', ask('g'));
  expect(order(content)).toBe('d / ab|c / e|f|g / ');
  expect(content.sections[2]!.groups.map((group) => group.name)).toEqual(['', 'New group', 'New group 2']);
});

test('each part says in words what is set', () => {
  const content = build.editQuestion(checklist(), 'c', (question) => ({ ...question, showIf: { questionId: 'a', is: false, answerId: 'a-N/A' }, action: { ...question.action, on: true }, weight: 3, required: false }));
  const rows = build.rowsOf(content);
  const c = find(content, 'c');
  expect(build.sizeInWords(content)).toBe('4 questions in 3 sections');
  expect(build.sizeInWords({ sections: [] })).toBe('No questions yet');
  const without = build.editQuestion(content, 'a', (question) => ({ ...question, active: false }));
  expect(build.sizeInWords(without)).toBe('3 questions in 3 sections, 1 not active');
  expect(build.questionsInWords(without.sections[0]!)).toBe(`${build.activeIn(without.sections[0]!)} question${build.activeIn(without.sections[0]!) === 1 ? '' : 's'}, 1 not active`);
  expect(build.ruleInWords(c, rows)).toBe('Shown only if question 1 is not N/A.');
  expect(build.actionInWords(c, '')).toBe('On Fail, for the usual fixer');
  expect(build.scoringInWords(c)).toBe('Optional, weight 3');
  expect(c.answers.map(build.answerInWords)).toEqual(['Score 100', 'Counts as failed', 'Not scored']);
  expect(build.answerInWords({ ...c.answers[1]!, failsAudit: true, photoRequired: true })).toBe('Fails the whole audit, photo required');
  expect(build.helpInWords({ ...c, help: 'x', links: ['https://a.example'] })).toBe('Help, 1 link');
});
