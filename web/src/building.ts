import type { Answer, Content, Fault, Group, Question, QuestionType, Section } from './api/types';
import { newId } from './ids';
import { faults, maxLinks } from './faults';
import { blank, isChoice } from './scoring';

// The changes a person makes to a checklist in the builder. Each one gives a new content and leaves everything it does
// not touch the same object, so that only the rows that changed are drawn again.

export const colours = [
  { value: '#2E6B4F', label: 'Green' },
  { value: '#2F5D8C', label: 'Blue' },
  { value: '#7A5200', label: 'Amber' },
  { value: '#A8322A', label: 'Red' },
  { value: '#56606E', label: 'Grey' },
];
const [green, , amber, red, grey] = colours.map((colour) => colour.value) as [string, string, string, string, string];

export const questionTypes: { value: QuestionType; label: string }[] = [
  { value: 'buttons', label: 'Buttons' },
  { value: 'list', label: 'List' },
  { value: 'radio', label: 'Radio buttons' },
  { value: 'checkbox', label: 'Checkbox' },
  { value: 'text', label: 'Text' },
  { value: 'number', label: 'Number' },
  { value: 'temperature', label: 'Temperature' },
  { value: 'date', label: 'Date' },
  { value: 'datetime', label: 'Date and time' },
  { value: 'photo', label: 'Photo' },
  { value: 'signature', label: 'Signature' },
];

type Ready = [name: string, score: number | null, colour: string, failed?: boolean];

const sets = {
  pass: [['Pass', 100, green], ['Fail', 0, red, true], ['N/A', null, grey]],
  yesna: [['Yes', 100, green], ['No', 0, red, true], ['N/A', null, grey]],
  yes: [['Yes', 100, green], ['No', 0, red, true]],
  level: [['Compliant', 100, green], ['Low', 70, amber], ['Medium', 40, amber], ['High', 0, red, true]],
  five: [['1', 0, red, true], ['2', 25, red, true], ['3', 50, amber], ['4', 75, green], ['5', 100, green]],
  ten: [['5', 0, red, true], ['6', 20, red, true], ['7', 40, amber], ['8', 60, amber], ['9', 80, green], ['10', 100, green]],
  tick: [['Ticked', 100, green], ['Not ticked', 0, red, true]],
} satisfies Record<string, Ready[]>;

export type SetName = keyof typeof sets;

export const readySets: { value: SetName; label: string }[] = [
  { value: 'pass', label: 'Pass, Fail, N/A' },
  { value: 'yesna', label: 'Yes, No, N/A' },
  { value: 'yes', label: 'Yes, No' },
  { value: 'level', label: 'Compliant, Low, Medium, High' },
  { value: 'five', label: '1 to 5' },
  { value: 'ten', label: '5 to 10' },
];

function readyAnswers(name: SetName): Answer[] {
  return (sets[name] as Ready[]).map(([text, score, colour, failed = false]) => ({
    id: newId(), name: text, score, colour, countsAsFailed: failed, commentRequired: false, photoRequired: false, failsAudit: false,
  }));
}

// The ready set these answers come from, or null for the person's own answers.
export function setOf(answers: Answer[]): SetName | null {
  const names = Object.keys(sets) as SetName[];
  return names.find((name) => sets[name].length === answers.length && sets[name].every(([text], i) => text === answers[i]!.name)) ?? null;
}

const failing = (answers: Answer[]) => answers.filter((answer) => answer.countsAsFailed || answer.failsAudit).map((answer) => answer.id);

// Another set of answers keeps what the failed ones asked for. An answer that has the same name in both sets keeps its
// id, so that a rule about it goes on working.
export function withSet(question: Question, name: SetName): Question {
  const before = question.answers;
  const critical = before.some((answer) => answer.failsAudit);
  const photo = before.some((answer) => answer.countsAsFailed && answer.photoRequired);
  const comment = before.some((answer) => answer.countsAsFailed && answer.commentRequired);
  const answers = readyAnswers(name).map((answer) => {
    const same = before.find((old) => old.name === answer.name);
    const kept = same ? { ...answer, id: same.id } : answer;
    return kept.countsAsFailed ? { ...kept, failsAudit: critical, photoRequired: photo, commentRequired: comment } : kept;
  });
  const usual = answers.some((answer) => answer.id === question.defaultAnswer) ? question.defaultAnswer : '';
  return { ...question, answers, defaultAnswer: usual, action: { ...question.action, answerIds: failing(answers) } };
}

// The answers stay when a question becomes one without set answers, so that they are there when it changes back.
export function withType(question: Question, type: QuestionType): Question {
  const next = { ...question, type, unit: type === 'temperature' ? question.unit || '°C' : question.unit === '°C' ? '' : question.unit };
  if (type === 'checkbox') return setOf(question.answers) === 'tick' ? next : withSet(next, 'tick');
  if (isChoice(next) && (question.answers.length === 0 || setOf(question.answers) === 'tick')) return withSet(next, 'pass');
  return next;
}

export function newQuestion(): Question {
  const answers = readyAnswers('pass');
  return {
    id: newId(), text: '', type: 'buttons', required: true, active: true, weight: 1, colour: '', help: '', picture: '',
    defaultAnswer: '', defaultComment: '', critical: false, answers, min: null, max: null, unit: '',
    action: { on: false, required: false, answerIds: failing(answers), defaultFixer: '', defaultText: '' }, tags: [], links: [], emailOnFail: '',
  };
}

export function newAnswer(question: Question): Answer {
  const taken = new Set(question.answers.map((answer) => answer.name));
  let number = question.answers.length + 1;
  while (taken.has(`Answer ${number}`)) number++;
  return { id: newId(), name: `Answer ${number}`, score: null, colour: grey, countsAsFailed: false, commentRequired: false, photoRequired: false, failsAudit: false };
}

export function withoutAnswer(question: Question, id: string): Question {
  return {
    ...question,
    answers: question.answers.filter((answer) => answer.id !== id),
    defaultAnswer: question.defaultAnswer === id ? '' : question.defaultAnswer,
    action: { ...question.action, answerIds: question.action.answerIds.filter((other) => other !== id) },
  };
}

// Puts a removed answer back where it was in the question as it is now.
export function withAnswerBack(question: Question, before: Question, id: string): Question {
  const at = before.answers.findIndex((answer) => answer.id === id);
  if (at < 0 || question.answers.some((answer) => answer.id === id)) return question;
  return {
    ...question,
    answers: question.answers.toSpliced(at, 0, before.answers[at]!),
    defaultAnswer: question.defaultAnswer || (before.defaultAnswer === id ? id : ''),
    action: before.action.answerIds.includes(id) ? { ...question.action, answerIds: [...question.action.answerIds, id] } : question.action,
  };
}

// index is the place among all questions. number is the one on phones and in reports, which only active questions have.
export type Row = { question: Question; index: number; number: number | null; section: Section; group: Group };

// Every question in order, and where it is.
export function rowsOf(content: Content): Row[] {
  let [index, number] = [0, 0];
  return content.sections.flatMap((section) =>
    section.groups.flatMap((group) => group.questions.map((question) => ({ question, index: index++, number: question.active ? ++number : null, section, group }))),
  );
}

export const titleOf = ({ number }: Row) => (number ? `Question ${number}` : 'Question that is not active');

// Where a question is now, for somebody who cannot see the list.
export function placeInWords(rows: Row[], { index, number, section }: Row): string {
  const before = rows.slice(0, index).findLast((row) => row.number)?.number;
  const where = number ? `Now question ${number}` : before ? `Now after question ${before}` : 'Now before every active question';
  return `${where}, in ${section.name || 'a section without a name'}.`;
}

export type Place = { sectionId: string; groupId: string; index: number };

export function placeOf(content: Content, id: string): Place | null {
  for (const section of content.sections) {
    for (const group of section.groups) {
      const index = group.questions.findIndex((question) => question.id === id);
      if (index >= 0) return { sectionId: section.id, groupId: group.id, index };
    }
  }
  return null;
}

export function editSection(content: Content, id: string, change: (section: Section) => Section): Content {
  return { ...content, sections: content.sections.map((section) => (section.id === id ? change(section) : section)) };
}

export function editGroup(content: Content, id: string, change: (group: Group) => Group): Content {
  return {
    ...content,
    sections: content.sections.map((section) =>
      section.groups.some((group) => group.id === id) ? { ...section, groups: section.groups.map((group) => (group.id === id ? change(group) : group)) } : section,
    ),
  };
}

export function editQuestion(content: Content, id: string, change: (question: Question) => Question): Content {
  const place = placeOf(content, id);
  if (!place) return content;
  return editGroup(content, place.groupId, (group) => ({ ...group, questions: group.questions.map((question) => (question.id === id ? marked(change(question)) : question)) }));
}

// The server works out what is critical when it saves. The page does it at once.
function marked(question: Question): Question {
  const critical = isChoice(question) && question.answers.some((answer) => answer.failsAudit);
  return critical === question.critical ? question : { ...question, critical };
}

export function deleteQuestion(content: Content, id: string): Content {
  const place = placeOf(content, id);
  return place ? editGroup(content, place.groupId, (group) => ({ ...group, questions: group.questions.filter((question) => question.id !== id) })) : content;
}

function insert(content: Content, groupId: string, index: number, question: Question): Content {
  return editGroup(content, groupId, (group) => ({ ...group, questions: group.questions.toSpliced(index, 0, question) }));
}

const emptyGroup = (name = ''): Group => ({ id: newId(), name, questions: [] });

// Puts a deleted question back where it was, or as near as there still is a place.
export function putBack(content: Content, question: Question, place: Place): Content {
  if (placeOf(content, question.id)) return content;
  const section = content.sections.find((one) => one.id === place.sectionId) ?? content.sections.at(-1);
  if (!section) return { ...content, sections: [{ id: newId(), name: 'Section 1', groups: [{ ...emptyGroup(), questions: [question] }] }] };
  const group = section.groups.find((one) => one.id === place.groupId) ?? section.groups.at(-1);
  if (!group) return editSection(content, section.id, (one) => ({ ...one, groups: [{ ...emptyGroup(), questions: [question] }] }));
  return insert(content, group.id, group.id === place.groupId ? place.index : group.questions.length, question);
}

export function addQuestion(content: Content, sectionId: string, question: Question): Content {
  return editSection(content, sectionId, (section) => {
    const groups = section.groups.length > 0 ? section.groups : [emptyGroup()];
    return { ...section, groups: groups.map((group, i) => (i === groups.length - 1 ? { ...group, questions: [...group.questions, question] } : group)) };
  });
}

export function addGroup(content: Content, sectionId: string, question: Question): Content {
  return editSection(content, sectionId, (section) => ({ ...section, groups: [...section.groups, { ...emptyGroup(unused('New group', section.groups)), questions: [question] }] }));
}

export function removeGroup(content: Content, id: string): Content {
  return { ...content, sections: content.sections.map((section) => (section.groups.some((group) => group.id === id) ? { ...section, groups: section.groups.filter((group) => group.id !== id) } : section)) };
}

function unused(name: string, others: { name: string }[]): string {
  let text = name;
  for (let number = 2; others.some((other) => other.name === text); number++) text = `${name} ${number}`;
  return text;
}

export function addSection(content: Content): Content {
  let number = content.sections.length + 1;
  while (content.sections.some((section) => section.name === `Section ${number}`)) number++;
  return { ...content, sections: [...content.sections, { id: newId(), name: `Section ${number}`, groups: [emptyGroup()] }] };
}

export function sectionUp(content: Content, id: string): Content {
  const at = content.sections.findIndex((section) => section.id === id);
  if (at < 1) return content;
  return { ...content, sections: content.sections.toSpliced(at - 1, 2, content.sections[at]!, content.sections[at - 1]!) };
}

export function removeSection(content: Content, id: string): Content {
  return { ...content, sections: content.sections.filter((section) => section.id !== id) };
}

// The copy comes right after the question. Everything in it gets an id of its own, and what points inside the question
// points inside the copy.
export function copyQuestion(content: Content, id: string): { content: Content; copy: Question } | null {
  const place = placeOf(content, id);
  const question = rowsOf(content).find((row) => row.question.id === id)?.question;
  if (!place || !question) return null;
  const ids = new Map(question.answers.map((answer) => [answer.id, newId()]));
  const own = (old: string) => ids.get(old) ?? old;
  const copy: Question = {
    ...question,
    id: newId(),
    answers: question.answers.map((answer) => ({ ...answer, id: own(answer.id) })),
    defaultAnswer: own(question.defaultAnswer),
    action: { ...question.action, answerIds: question.action.answerIds.map(own) },
  };
  return { content: insert(content, place.groupId, place.index + 1, copy), copy };
}

function relocate(content: Content, id: string, groupId: string, index: number): Content {
  const question = rowsOf(content).find((row) => row.question.id === id)?.question;
  return question ? insert(deleteQuestion(content, id), groupId, index, question) : content;
}

// One place up or down. At the edge of a group or a section the question steps into the next one.
export function move(content: Content, id: string, step: -1 | 1): Content {
  const place = placeOf(content, id);
  if (!place) return content;
  const groups = content.sections.flatMap((section) => section.groups);
  const at = groups.findIndex((group) => group.id === place.groupId);
  const index = place.index + step;
  if (index >= 0 && index < groups[at]!.questions.length) return relocate(content, id, place.groupId, index);
  const next = groups[at + step];
  return next ? relocate(content, id, next.id, step > 0 ? 0 : next.questions.length) : content;
}

// Puts a question right before or after another one.
export function place(content: Content, id: string, over: string, after: boolean): Content {
  const without = deleteQuestion(content, id);
  const there = id === over ? null : placeOf(without, over);
  return there ? relocate(content, id, there.groupId, there.index + (after ? 1 : 0)) : content;
}

// A question that is dragged into another section goes in at the start on the way down and at the end on the way up.
export function enter(content: Content, id: string, sectionId: string): Content {
  const from = placeOf(content, id);
  const at = (section: string) => content.sections.findIndex((one) => one.id === section);
  const section = content.sections[at(sectionId)];
  if (!from || !section || from.sectionId === sectionId) return content;
  const down = at(sectionId) > at(from.sectionId);
  const group = section.groups.at(down ? 0 : -1);
  return group ? relocate(content, id, group.id, down ? 0 : group.questions.length) : content;
}

// Moves a question to the end of a group of its section. '' is no group.
export function regroup(content: Content, id: string, groupId: string): Content {
  const from = placeOf(content, id);
  if (!from) return content;
  const section = content.sections.find((one) => one.id === from.sectionId)!;
  const group = section.groups.find((one) => (groupId === '' ? one.name === '' : one.id === groupId));
  if (group) return group.id === from.groupId ? content : relocate(content, id, group.id, group.questions.length);
  const first = emptyGroup();
  return relocate(editSection(content, section.id, (one) => ({ ...one, groups: [first, ...one.groups] })), id, first.id, 0);
}

// The earlier questions that a rule of this one can look at.
export function targets(rows: Row[], row: Row): Row[] {
  return rows.slice(0, row.index).filter(({ question }) => question.active && isChoice(question));
}

export type Affected = Fault & { number: number | null };

// The questions whose rule, action or usual answer lost what it pointed to, because that was moved, removed or changed.
export function affected(content: Content, found: Fault[] = faults(content)): Affected[] {
  const rows = new Map(rowsOf(content).map((row) => [row.question.id, row]));
  return found.flatMap((fault) => {
    const row = rows.get(fault.questionId);
    if (!row) return [];
    const { question } = row;
    const lost =
      (fault.field === 'showIf' && Boolean(question.showIf?.questionId)) ||
      (fault.field === 'showIfAnswer' && Boolean(question.showIf?.answerId)) ||
      (fault.field === 'action' && question.action.answerIds.length > 0) ||
      fault.field === 'defaultAnswer';
    return lost ? [{ ...fault, number: row.number }] : [];
  });
}

// True for what is only not filled in yet. The builder says nothing about it until the person publishes.
export function unfinished(fault: Fault, question: Question | undefined): boolean {
  const { field, answerId } = fault;
  if (field === 'questions' || field === 'answers') return true;
  if (!question) return field === 'name';
  return (
    (field === 'text' && blank(question.text)) ||
    (field === 'name' && blank(question.answers.find((answer) => answer.id === answerId)?.name ?? '')) ||
    (field === 'showIf' && question.showIf?.questionId === '') ||
    (field === 'showIfAnswer' && question.showIf?.answerId === '') ||
    (field === 'action' && question.action.answerIds.length === 0)
  );
}

const plural = (count: number, one: string) => `${count} ${one}${count === 1 ? '' : 's'}`;
export const upper = (text: string) => text.replace(/^./, (first) => first.toUpperCase());

export function sizeInWords(content: Content): string {
  const all = content.sections.reduce((sum, section) => sum + questionsIn(section), 0);
  const active = content.sections.reduce((sum, section) => sum + activeIn(section), 0);
  return all === 0 ? 'No questions yet' : `${plural(active, 'question')} in ${plural(content.sections.length, 'section')}${notActive(all - active)}`;
}

// A phone shows the active ones only.
const notActive = (count: number) => (count > 0 ? `, ${count} not active` : '');

export const questionsIn = (section: Section) => section.groups.reduce((sum, group) => sum + group.questions.length, 0);
export const activeIn = (section: Section) => section.groups.reduce((sum, group) => sum + group.questions.filter((question) => question.active).length, 0);
export const questionsInWords = (section: Section) => plural(activeIn(section), 'question') + notActive(questionsIn(section) - activeIn(section));

// What an answer does.
export function answerInWords(answer: Answer): string {
  const how = answer.failsAudit ? 'fails the whole audit' : answer.countsAsFailed ? 'counts as failed' : answer.score === null ? 'not scored' : `score ${answer.score}`;
  const score = answer.countsAsFailed && !answer.failsAudit && answer.score ? `score ${answer.score}` : '';
  return upper([how, score, answer.photoRequired && 'photo required', answer.commentRequired && 'comment required'].filter(Boolean).join(', '));
}

export function ruleInWords(question: Question, rows: Row[]): string {
  const rule = question.showIf;
  if (!rule) return 'Always shown';
  const target = rows.find((row) => row.question.id === rule.questionId);
  const answer = target?.question.answers.find((one) => one.id === rule.answerId);
  if (!target || !answer) return 'Needs a question and an answer';
  if (!target.number) return 'Depends on a question that is not active';
  return `Shown only if question ${target.number} ${rule.is ? 'is' : 'is not'} ${answer.name || 'No name'}.`;
}

export function actionInWords(question: Question, fixer: string): string {
  if (!isChoice(question)) return 'Works with set answers';
  if (!question.action.on) return 'Off';
  const names = question.answers.filter((answer) => question.action.answerIds.includes(answer.id)).map((answer) => answer.name || 'No name');
  return `On ${names.join(' or ') || 'no answer yet'}, for ${fixer || 'the usual fixer'}`;
}

export function helpInWords(question: Question): string {
  const parts = [!blank(question.help) && 'help', question.picture && 'a picture', question.links.length > 0 && plural(question.links.length, 'link')];
  return upper(parts.filter(Boolean).join(', ')) || 'None';
}

export function scoringInWords(question: Question): string {
  const parts = [question.required ? 'Required' : 'Optional', !question.active && 'not active', `weight ${question.weight}`];
  const usual = isChoice(question) && question.answers.find((answer) => answer.id === question.defaultAnswer);
  return [...parts, usual && `starts as ${usual.name}`].filter(Boolean).join(', ');
}

export function tagsInWords(question: Question, group: string, email: string): string {
  return [group.trim(), ...question.tags, email && `emails ${email}`].filter(Boolean).join(', ') || 'None';
}

export const roomForLinks = (question: Question) => question.links.length < maxLinks;
