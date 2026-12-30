import type { Content, Question } from './api/types';
import { blank, isChoice } from './scoring';
import type { LocalAnswer } from './store/db';
import { given } from './validation';

// The answers and comments that a checklist fills in by itself. The person can change each one.

type Part = Partial<Pick<LocalAnswer, 'value' | 'comment'>>;

const questionsOf = (content: Content) => content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions));

export const questionOf = (content: Content, id: string) => questionsOf(content).find((question) => question.id === id);

// What an audit starts with: the usual answers of the questions that have one. A hidden question has its own too, for
// when it shows.
export function usualAnswers(content: Content, auditId: string): LocalAnswer[] {
  return questionsOf(content)
    .filter((question) => question.active && usualAnswer(question))
    .map((question) => ({ auditId, questionId: question.id, value: question.defaultAnswer, comment: question.defaultComment, rev: 1 }));
}

const usualAnswer = (question: Question) => isChoice(question) && question.answers.some(({ id }) => id === question.defaultAnswer);

// True for an answer that was filled in and that nobody touched since.
export function isUsual(question: Question, answer: LocalAnswer | undefined): boolean {
  return answer?.rev === 1 && usualAnswer(question) && answer.value === question.defaultAnswer;
}

// The answer with what the person changed. The first answer brings the usual comment with it, when there is no other.
export function changed(before: LocalAnswer, part: Part, question: Question | undefined): LocalAnswer {
  const next = { ...before, ...part, rev: before.rev + 1 };
  const first = !given(before.value) && given(next.value);
  return first && question && blank(next.comment) ? { ...next, comment: question.defaultComment } : next;
}
