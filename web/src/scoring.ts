import type { Answers, AuditAnswer, Content, Outcome, Question, Tally } from './api/types';

// The same rules as internal/scoring on the server. The cases in testdata/scoring keep the two equal.

type Judged = { how: 'unanswered' | 'answered' | 'passed' | 'failed' | 'notApplicable'; score: number | null; critical: boolean };

type Sum = Tally & { points: number; weight: number };

const unanswered: Judged = { how: 'unanswered', score: null, critical: false };
// An answer that is neither right nor wrong, such as free text.
const answered: Judged = { how: 'answered', score: null, critical: false };

// The ids of the questions that are asked with these answers: the active ones whose rule fits. A rule fits when the
// earlier question it looks at is asked itself and has an answer, and that answer is the right one.
export function shown(content: Content, answers: Answers): Set<string> {
  const ids = new Set<string>();
  const chosen = new Map<string, unknown>();
  for (const question of content.sections.flatMap((section) => section.groups.flatMap((group) => group.questions))) {
    if (!question.active) continue;
    const rule = question.showIf;
    if (rule && (!chosen.has(rule.questionId) || (chosen.get(rule.questionId) === rule.answerId) !== rule.is)) continue;
    ids.add(question.id);
    const value = answers[question.id];
    if (isChoice(question) && judge(question, value).how !== 'unanswered') chosen.set(question.id, value);
  }
  return ids;
}

// Works out the result of the answers given to a checklist. Only the questions that are asked count, and a section
// whose questions are all hidden is left out.
export function score(content: Content, answers: Answers): Outcome {
  const ids = shown(content, answers);
  const sums = content.sections.flatMap((section) => {
    const active = section.groups.flatMap((group) => group.questions).filter((question) => question.active);
    const asked = active.filter((question) => ids.has(question.id));
    if (active.length > 0 && asked.length === 0) return [];
    const sum = newSum();
    for (const question of asked) add(sum, question, answers[question.id]);
    return [{ id: section.id, sum }];
  });
  const all = newSum();
  for (const { sum } of sums) join(all, sum);
  return { ...tally(all), sections: sums.map(({ id, sum }) => ({ id, ...tally(sum) })) };
}

function newSum(): Sum {
  return { score: null, result: 'none', passed: 0, failed: 0, notApplicable: 0, unanswered: 0, critical: [], points: 0, weight: 0 };
}

function add(sum: Sum, question: Question, value: unknown): void {
  const judged = judge(question, value);
  if (judged.how !== 'answered') sum[judged.how]++;
  if (judged.score !== null) {
    sum.points += judged.score * question.weight;
    sum.weight += question.weight;
  }
  if (judged.critical) sum.critical.push(question.id);
}

function join(all: Sum, sum: Sum): void {
  all.passed += sum.passed;
  all.failed += sum.failed;
  all.notApplicable += sum.notApplicable;
  all.unanswered += sum.unanswered;
  all.critical.push(...sum.critical);
  all.points += sum.points;
  all.weight += sum.weight;
}

function tally({ points, weight, ...sum }: Sum): Tally {
  // Whole numbers only: the nearest percent, half rounded up.
  const percent = weight > 0 ? Math.floor((2 * points + weight) / (2 * weight)) : null;
  return { ...sum, score: percent, result: sum.critical.length > 0 ? 'failed' : percent === null ? 'none' : 'passed' };
}

export function answersOf(answers: Pick<AuditAnswer, 'questionId' | 'value'>[]): Answers {
  return Object.fromEntries(answers.map(({ questionId, value }) => [questionId, value]));
}

// Says how one answer counts, its score if it has one, and whether it fails the whole audit.
export function judge(question: Question, value: unknown): Judged {
  switch (question.type) {
    case 'buttons':
    case 'list':
    case 'radio':
    case 'checkbox': {
      const answer = question.answers.find((a) => a.id === value);
      if (!answer) return unanswered;
      const failed = answer.countsAsFailed || answer.failsAudit;
      return { how: failed ? 'failed' : answer.score === null ? 'notApplicable' : 'passed', score: answer.score, critical: Boolean(answer.failsAudit) };
    }
    case 'number':
    case 'temperature': {
      if (typeof value !== 'number') return unanswered;
      const { min, max } = question;
      if (min === null && max === null) return answered;
      const outside = (min !== null && value < min) || (max !== null && value > max);
      return { how: outside ? 'failed' : 'passed', score: outside ? 0 : 100, critical: false };
    }
    default:
      return typeof value === 'string' && !blank(value) ? answered : unanswered;
  }
}

// Says whether a question is answered by picking one of its set answers.
export function isChoice({ type }: Question): boolean {
  return type === 'buttons' || type === 'list' || type === 'radio' || type === 'checkbox';
}

// Says whether there is nothing to read in a text.
export function blank(text: string): boolean {
  return !/[^ \t\r\n]/.test(text);
}
