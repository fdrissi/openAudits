import type { AuditAnswer, AuditFile, AuditReport, Checklist, Company, Person, Question, Signature, Site } from './api/types';
import { dayAfter, dayAt } from './dates';
import { answersOf, isChoice, judge, score, shown } from './scoring';
import { numbered } from './wording';

// A report of an audit that never was, to show what a design looks like before there is a finished one: two answers failed,
// one of them has a photo and an action, and everything else is right.

const failures = 2;

const strokes: Signature['strokes'] = [
  [[20, 80], [34, 30], [46, 20], [50, 84]],
  [[28, 60], [62, 54], [74, 62], [84, 44], [96, 66], [110, 48], [124, 64], [140, 46]],
  [[150, 70], [172, 24], [180, 72], [196, 52], [214, 66], [240, 50]],
];

const passed = (question: Question) => question.answers.find(({ id }) => judge(question, id).how === 'passed');
const failed = (question: Question) => question.answers.find(({ id }) => judge(question, id).how === 'failed');

// An answer that fits. Photos and drawings stay unanswered.
function fits(question: Question, day: string): AuditAnswer['value'] {
  if (isChoice(question)) return (passed(question) ?? question.answers[0])?.id ?? null;
  switch (question.type) {
    case 'number':
    case 'temperature':
      return question.min ?? question.max ?? 1;
    case 'date':
      return day;
    case 'datetime':
      return `${day}T09:00`;
    case 'text':
      return 'An example of what somebody wrote.';
    default:
      return null;
  }
}

export function sampleReport({ id: checklistId, name: checklistName, content }: Checklist, company: Company, site: Site, auditor: Person, now: Date): AuditReport {
  const moment = now.toISOString();
  const date = dayAt(now, site.timeZone);
  const answers: AuditAnswer[] = numbered(content).map(({ question }) => ({ questionId: question.id, value: fits(question, date), comment: '', rev: 1 }));
  const wrong = [];
  for (const { question } of numbered(content)) {
    const answer = failed(question);
    if (!answer || wrong.length === failures || !shown(content, answersOf(answers)).has(question.id)) continue;
    const mine = answers.find(({ questionId }) => questionId === question.id)!;
    mine.value = answer.id;
    mine.comment = wrong.length === 0 ? 'An example of a comment about what was found.' : '';
    wrong.push(question);
  }
  const first = wrong[0];
  const asked = shown(content, answersOf(answers));
  const photo: Omit<AuditFile, 'questionId'> = { id: 'sample', auditId: 'sample', kind: 'photo', name: 'photo.jpg', type: '', size: 0, sha256: '', width: 4, height: 3, marks: [], takenAt: moment, rev: 1 };
  return {
    id: 'sample',
    status: 'finished',
    company,
    checklistId,
    checklistName,
    content,
    site,
    auditor,
    date,
    startedAt: moment,
    finishedAt: moment,
    summary: '',
    signature: { name: auditor.name, strokes, signedAt: moment },
    answers: answers.filter(({ questionId }) => asked.has(questionId)),
    actions: first
      ? [{ id: 'sample', auditId: 'sample', questionId: first.id, text: 'Put this right', fixerUserId: auditor.id, fixerEmail: '', fixerName: auditor.name, priority: 'medium', dueDate: dayAfter(date, 2), rev: 1 }]
      : [],
    files: first ? [{ ...photo, questionId: first.id }] : [],
    outcome: score(content, answersOf(answers)),
  };
}
