import type { Answers, AuditAction, AuditAnswer, Content, Gap, Question, Section, Tally } from './api/types';
import { dayText } from './dates';
import type { Waiting } from './store/waiting';
import { isChoice, shown } from './scoring';
import { given } from './validation';

// What the screens and the report say about an audit. Every line follows from the answers and from nothing else.

export type Numbered = { number: number; section: Section; question: Question };

// The active questions, numbered from the top of the checklist. A hidden one keeps its number, so that no number
// changes while an audit is done.
export function numbered(content: Content): Numbered[] {
  return content.sections
    .flatMap((section) => section.groups.flatMap((group) => group.questions).map((question) => ({ section, question })))
    .filter(({ question }) => question.active)
    .map((entry, i) => ({ ...entry, number: i + 1 }));
}

// The ones of them that are asked with these answers.
export function askedOf(content: Content, answers: Answers): Numbered[] {
  const ids = shown(content, answers);
  return numbered(content).filter(({ question }) => ids.has(question.id));
}

// Instead of an extra field that is empty.
export const notFilledIn = 'Not filled in';

export function scoreText({ score }: Pick<Tally, 'score'>): string {
  return score === null ? 'No score' : `${score}%`;
}

// asked is how many questions there are with the answers so far.
export function answeredText(asked: number, { unanswered }: Tally): string {
  return `${asked - unanswered} of ${asked} answered`;
}

// What goes when an audit is removed.
export function removalText(answers: number, actions: number, photos: number, files: number): string {
  const parts = [...plural(answers, 'answer'), ...plural(actions, 'action'), ...plural(photos, 'photo'), ...plural(files, 'attached file')];
  return `${parts.length > 0 ? list(parts) : 'The audit'} will be removed. This cannot be undone.`;
}

export function outcomeTitle(tally: Tally, answered: number): string {
  if (tally.result === 'failed') return 'This audit failed';
  if (answered === 0) return 'Nothing answered';
  return tally.result === 'none' ? 'Nothing scored' : 'No critical failures';
}

// Which answers fail the whole audit, or nothing when none does.
export function criticalText(content: Content, { critical }: Tally): string {
  const questions = numbered(content).filter(({ question }) => critical.includes(question.id));
  if (questions.length < 2) return questions.map(({ question }) => `Critical failure: ${sentence(question.text)}`).join('');
  return `Critical failures: questions ${list(questions.map(({ number }) => String(number)))}.`;
}

// The same for a report that does not show its questions.
export function criticalCount({ critical }: Tally): string {
  return critical.length > 0 ? `${plural(critical.length, 'critical failure')[0]}.` : '';
}

export function countsText({ passed, failed }: Tally): string {
  return `${passed} passed, ${failed === 0 ? 'none' : failed} failed`;
}

// What did not count, or nothing.
export function restText({ unanswered, notApplicable }: Tally): string {
  return [unanswered > 0 && `${unanswered} unanswered`, notApplicable > 0 && `${notApplicable} not applicable`].filter(Boolean).join(', ');
}

export function answerText(question: Question, value: AuditAnswer['value']): string {
  if (!given(value)) return 'Not answered';
  if (isChoice(question)) return question.answers.find((a) => a.id === value)?.name ?? 'Not answered';
  switch (question.type) {
    case 'number':
    case 'temperature':
      return `${value}${question.unit ? ` ${question.unit}` : ''}`;
    case 'date':
      return dayText(String(value), true);
    case 'datetime': {
      const [day = '', time] = String(value).split('T');
      return `${dayText(day, true)}, ${time}`;
    }
    case 'photo':
      return 'Photo';
    default:
      return String(value);
  }
}

export function actionText({ fixerName, fixerEmail, priority, priorityName, dueDate }: AuditAction): string {
  // The reports from before a priority had a name of its own go on saying what they said.
  return `${fixerName || fixerEmail}, due ${dayText(dueDate, true)}, ${priorityName ? `priority ${priorityName}` : `${priority} priority`}`;
}

// The size of a file or of many, such as "340 KB".
export function sizeText(bytes: number): string {
  if (bytes >= 1_000_000_000) return `${(bytes / 1_000_000_000).toFixed(1)} GB`;
  return bytes < 1_000_000 ? `${Math.max(1, Math.round(bytes / 1000))} KB` : `${(bytes / 1_000_000).toFixed(1)} MB`;
}

// The limits of a number, or nothing when it has none.
export function limitsText({ min, max, unit }: Question): string {
  const of = (n: number) => `${n}${unit ? ` ${unit}` : ''}`;
  if (min !== null && max !== null) return `Between ${min} and ${of(max)}`;
  if (min !== null) return `${of(min)} or above`;
  return max !== null ? `${of(max)} or below` : '';
}

export const needText: Record<Gap['need'], string> = {
  answer: 'This question needs an answer.',
  other_answer: 'This answer does not fit the question.',
  comment: 'This answer needs a comment.',
  action: 'This answer needs an action.',
  photo: 'This question needs a photo.',
};

export function list(words: string[], last = 'and'): string {
  return words.length < 2 ? words.join('') : `${words.slice(0, -1).join(', ')} ${last} ${words.at(-1)}`;
}

export function sentence(text: string): string {
  return /[.!?]$/.test(text) ? text : `${text}.`;
}

// Who has to approve something that waits for that. There may be nobody.
export const askedText = (name = '') => `Waiting for approval${name && ` by ${name}`}`;

const plural = (n: number, one: string) => (n > 0 ? [`${n} ${one}${n === 1 ? '' : 's'}`] : []);

// What waits to be sent, such as "1 audit and 3 photos". Nothing when it is all there.
export function waitingText({ audits, photos, files, removals, sites, settings, sends, changes, messages }: Waiting): string {
  return list([
    ...plural(audits, 'audit'),
    ...plural(changes, 'action update'),
    ...plural(photos, 'photo'),
    ...plural(files, 'attached file'),
    ...plural(removals, 'removal'),
    ...plural(sites, 'new site'),
    ...plural(sends, 'email'),
    ...plural(messages, 'read message'),
    ...(settings > 0 ? ['your settings'] : []),
  ]);
}

// The same as a whole line, for when there is no signal.
export function offlineText(waiting: Waiting, device: string): string {
  const what = waitingText(waiting);
  if (!what) return 'Offline. Nothing is waiting to be sent';
  // "Your settings" are many already.
  const total = Object.values(waiting).reduce((sum, n) => sum + n) + waiting.settings;
  return `Offline. ${what.charAt(0).toUpperCase()}${what.slice(1)} ${total === 1 ? 'is' : 'are'} saved on this ${device}, waiting to be sent`;
}
