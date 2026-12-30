import type { Content, Fault, Question, ShowIf } from './api/types';
import { blank, isChoice } from './scoring';
import { characters, maxText, validLink } from './validation';

// What has to be put right before a checklist can be published. The same rules as internal/validation/checklist.go on
// the server. The cases in testdata/checklists keep the two equal.

export const maxName = 200;
export const maxQuestion = 1000;
export const maxLinks = 5;
export const maxTags = 20;
export const maxAnswers = 50;
export const maxQuestions = 1000;
const maxUnit = 20;

type Place = Omit<Fault, 'sectionId' | 'questionId'>;

// Lists the faults from the top.
export function faults(content: Content): Fault[] {
  const all = content.sections.flatMap((section) => section.groups.flatMap((group) => group.questions));
  const ids = new Set(all.map((question) => question.id));
  const earlier = new Map<string, Question>();
  const list: Fault[] = [];
  if (!all.some((question) => question.active)) list.push({ sectionId: '', questionId: '', answerId: '', field: 'questions', message: 'Add at least one active question.' });
  for (const section of content.sections) {
    const add = (field: string, message: string) => list.push({ sectionId: section.id, questionId: '', answerId: '', field, message });
    if (blank(section.name)) add('name', 'Every section needs a name.');
    else if (characters(section.name) > maxName) add('name', 'Use up to 200 characters.');
    for (const group of section.groups) {
      if (characters(group.name) > maxName) add(`group:${group.id}`, 'Use up to 200 characters.');
      for (const question of group.questions) {
        for (const place of questionFaults(question, earlier, ids)) list.push({ sectionId: section.id, questionId: question.id, ...place });
        earlier.set(question.id, question);
      }
    }
  }
  return list;
}

function questionFaults(question: Question, earlier: ReadonlyMap<string, Question>, all: ReadonlySet<string>): Place[] {
  const list: Place[] = [];
  const add = (field: string, message: string, answerId = '') => list.push({ answerId, field, message });
  if (blank(question.text)) add('text', 'Write the question.');
  else if (characters(question.text) > maxQuestion) add('text', 'Use up to 1,000 characters.');
  const choice = isChoice(question);
  const answers = new Set(question.answers.map((answer) => answer.id));
  if (choice) {
    if (question.answers.length < 2) add('answers', 'Add at least two answers.');
    const names = new Set<string>();
    for (const answer of question.answers) {
      const name = answer.name.replace(/^[ \t\r\n]+|[ \t\r\n]+$/g, '').toLowerCase();
      if (name === '') add('name', 'Name this answer.', answer.id);
      else if (characters(answer.name) > maxName) add('name', 'Use up to 200 characters.', answer.id);
      else if (names.has(name)) add('name', 'Another answer has this name.', answer.id);
      names.add(name);
      if (answer.score !== null && (answer.score < 0 || answer.score > 100)) add('score', 'Use a score from 0 to 100.', answer.id);
    }
    if (question.defaultAnswer !== '' && !answers.has(question.defaultAnswer)) add('defaultAnswer', 'The usual answer was removed. Pick another one.');
  }
  if (question.type === 'number' || question.type === 'temperature') {
    if (question.min !== null && question.max !== null && question.min > question.max) add('limits', 'The lower limit is above the upper one.');
    if (characters(question.unit) > maxUnit) add('unit', 'Use up to 20 characters.');
  }
  const { action } = question;
  if (action.on && choice) {
    if (action.answerIds.length === 0) add('action', 'Pick at least one answer.');
    else if (action.answerIds.some((id) => !answers.has(id))) add('action', 'An answer that creates an action was removed. Pick the answers again.');
  }
  if (characters(action.defaultText) > maxText) add('actionText', 'Use up to 10,000 characters.');
  if (question.active && question.showIf) {
    const wrong = ruleFault(question.showIf, earlier, all);
    if (wrong) add(...wrong);
  }
  if (characters(question.help) > maxText) add('help', 'Use up to 10,000 characters.');
  if (question.links.length > maxLinks) add('links', 'Use up to 5 links.');
  else if (!question.links.every(validLink)) add('links', 'Start with https:// and a site name.');
  if (question.weight < 1 || question.weight > 10) add('weight', 'Use a weight from 1 to 10.');
  if (characters(question.defaultComment) > maxText) add('defaultComment', 'Use up to 10,000 characters.');
  if (question.tags.length > maxTags) add('tags', 'Use up to 20 tags.');
  else if (question.tags.some((tag) => blank(tag) || characters(tag) > maxName)) add('tags', 'A tag needs a name of up to 200 characters.');
  return list;
}

// Says what is wrong with "show only if", and which of its two fields has to change.
function ruleFault(rule: ShowIf, earlier: ReadonlyMap<string, Question>, all: ReadonlySet<string>): [field: string, message: string] | null {
  const question = earlier.get(rule.questionId);
  if (rule.questionId === '') return ['showIf', 'Pick the question to check.'];
  if (!all.has(rule.questionId)) return ['showIf', 'The question this depends on was removed. Pick another one.'];
  if (!question) return ['showIf', 'The question this depends on has to come before this one.'];
  if (!question.active) return ['showIf', 'The question this depends on is not active. Pick another one.'];
  if (!isChoice(question)) return ['showIf', 'The question this depends on has no set answers. Pick another one.'];
  if (rule.answerId === '') return ['showIfAnswer', 'Pick the answer to match.'];
  if (!question.answers.some((answer) => answer.id === rule.answerId)) return ['showIfAnswer', 'The answer this depends on was removed. Pick another one.'];
  return null;
}
