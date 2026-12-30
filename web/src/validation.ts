import type { AnswerChange, Content, Gap, Need, Question } from './api/types';
import { blank, isChoice, judge, shown } from './scoring';

// What an audit still needs before it can be finished. The same rules as internal/validation on the server.
// The cases in testdata/validation keep the two equal.

// How many characters a comment, a text answer or a summary can have.
export const maxText = 10_000;

// Far more than a signature has.
const maxPoints = 10_000;

const maxId = 36;

export type Given = Pick<AnswerChange, 'value' | 'comment'>;

// Lists what is missing, in the order of the questions. actions and photos hold the questions that have one.
export function gaps(content: Content, answers: ReadonlyMap<string, Given>, actions: ReadonlySet<string>, photos: ReadonlySet<string>): Gap[] {
  const ids = shown(content, Object.fromEntries([...answers].map(([id, { value }]) => [id, value])));
  return content.sections
    .flatMap((section) => section.groups)
    .flatMap((group) => group.questions)
    .filter((question) => ids.has(question.id))
    .flatMap((question) =>
      needs(question, answers.get(question.id), actions.has(question.id), photos.has(question.id)).map((need) => ({ questionId: question.id, need })),
    );
}

export function needs(question: Question, answer: Given | undefined, hasAction: boolean, hasPhoto: boolean): Need[] {
  const value = answer?.value ?? null;
  if (!validAnswer(question, value)) return ['other_answer'];
  if (question.type === 'photo') return question.required && !hasPhoto ? ['photo'] : [];
  if (!given(value)) return question.required ? ['answer'] : [];
  const list: Need[] = [];
  // For a number: one that is outside its limits.
  let asksAction = judge(question, value).how === 'failed';
  if (isChoice(question)) {
    const chosen = question.answers.find((a) => a.id === value)!;
    if (chosen.commentRequired && blank(answer?.comment ?? '')) list.push('comment');
    if (chosen.photoRequired && !hasPhoto) list.push('photo');
    asksAction = question.action.answerIds.includes(chosen.id);
  } else if (question.photoRequired && !hasPhoto) list.push('photo');
  if (question.action.on && question.action.required && asksAction && !hasAction) list.push('action');
  return list;
}

// Says whether there is an answer at all.
export function given(value: unknown): boolean {
  return value !== null && value !== undefined && !(typeof value === 'string' && blank(value));
}

// Says whether a value fits its question. No answer always does.
function validAnswer(question: Question, value: unknown): boolean {
  if (!given(value)) return true;
  if (question.type === 'number' || question.type === 'temperature') return typeof value === 'number';
  if (typeof value !== 'string') return false;
  if (isChoice(question)) return question.answers.some((a) => a.id === value);
  switch (question.type) {
    case 'text':
      return characters(value) <= maxText;
    case 'date':
      return validDate(value);
    case 'datetime': {
      const [, day, hour, minute] = /^(\d{4}-\d{2}-\d{2})T(\d{2}):(\d{2})$/.exec(value) ?? [];
      return day !== undefined && validDate(day) && Number(hour) < 24 && Number(minute) < 60;
    }
    case 'photo':
      // The first of its photos, which makes it an answered question.
      return value.length <= maxId;
    case 'signature':
      return validStrokes(readStrokes(value));
    default:
      return false;
  }
}

export function validEmail(text: string): boolean {
  return /^\S+@\S+\.\S+$/.test(text.trim());
}

// Counted the way the server does, so that an emoji is one.
export function characters(text: string): number {
  return Array.from(text).length;
}

// Says whether text is a day that exists, such as 2027-01-12.
export function validDate(text: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(text)) return false;
  const day = new Date(`${text}T00:00:00Z`);
  return !Number.isNaN(day.getTime()) && day.toISOString().startsWith(text);
}

export function readStrokes(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return null;
  }
}

// Says whether something was drawn: at least one line, made of [x, y] points.
export function validStrokes(strokes: unknown): strokes is number[][][] {
  if (!Array.isArray(strokes) || !strokes.every(Array.isArray)) return false;
  const points: unknown[] = strokes.flat();
  return (
    points.length <= maxPoints &&
    strokes.some((stroke) => stroke.length > 1) &&
    points.every((point) => Array.isArray(point) && point.length === 2 && point.every((n) => typeof n === 'number'))
  );
}

const maxLink = 2000;

// A site name and nothing in front of it, so that a link goes where it seems to go.
const link = /^https?:\/\/[^ \t\n\f\r/?#@\\"<>]+([/?#][^ \t\n\f\r"<>]*)?$/i;

export function validLink(text: string): boolean {
  return characters(text) <= maxLink && link.test(text);
}
