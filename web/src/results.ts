import type { AnswerHow, Compared, ComparedRow, Counted, FieldChoice, NamedChoice, PeriodKind, Periods, QuestionRow, ResultChoices, TagChoice } from './api/types';
import { rangeText } from './dates';
import { nameOf, narrowOf, type Narrow } from './reports';
import { counted } from './setup';
import { list, notFilledIn, scoreText } from './wording';

// The words of the figures, and what they can be narrowed down to.

// How a percentage changed, in points. Without one before there is nothing to compare.
export function pointsText(change: number | null): string {
  if (change === null) return 'Nothing to compare';
  if (change === 0) return 'No change';
  return `${Math.abs(change)} ${Math.abs(change) === 1 ? 'point' : 'points'} ${change > 0 ? 'higher' : 'lower'}`;
}

// How a number of things changed.
export function moreText(now: number, before: number): string {
  if (now === before) return 'No change';
  return `${Math.abs(now - before).toLocaleString('en-GB')} ${now > before ? 'more' : 'fewer'}`;
}

export const periodNames: Record<PeriodKind, { name: string; this: string; before: string; one: string }> = {
  week: { name: 'Week', this: 'This week', before: 'Last week', one: 'week' },
  month: { name: 'Month', this: 'This month', before: 'Last month', one: 'month' },
  quarter: { name: 'Quarter', this: 'This quarter', before: 'Last quarter', one: 'quarter' },
  year: { name: 'Year', this: 'This year', before: 'Last year', one: 'year' },
  dates: { name: 'Choose dates', this: 'These days', before: 'Days before', one: 'period' },
};

// Both ranges in dates.
export const periodsText = ({ this: now, before }: Periods) => `${rangeText(now.from, now.to)}, compared with ${rangeText(before.from, before.to)}`;

export const unfinishedText = ({ kind, unfinished }: Periods) => (unfinished ? `The ${periodNames[kind].one} is not over, so it is compared with the same days of the one before.` : '');

// Which audits are left out of the figures, or nothing.
export function leftOutText({ waiting, sentBack }: Pick<Counted, 'waiting' | 'sentBack'>): string {
  const parts = [
    ...(waiting > 0 ? [`${counted(waiting, 'audit')} ${waiting === 1 ? 'waits' : 'wait'} for approval`] : []),
    ...(sentBack > 0 ? [`${waiting > 0 ? sentBack.toLocaleString('en-GB') : counted(sentBack, 'audit')} ${sentBack === 1 ? 'was' : 'were'} sent back to the auditor`] : []),
  ];
  return parts.length > 0 ? `${list(parts)}, and ${waiting + sentBack === 1 ? 'is' : 'are'} not counted.` : '';
}

export const limitedText = 'Only the sites and checklists that you may see.';

// Which days and which audits the figures are of, in what is not to be expected.
export const notesOf = (counted: Counted, periods?: Periods) => [periods && unfinishedText(periods), leftOutText(counted), counted.limited && limitedText].filter(Boolean).join(' ');

// A percentage, or that there is none.
export const percentText = (percent: number | null) => (percent === null ? 'None' : `${percent}%`);

// The average score of some audits, or why there is none.
export const averageText = ({ audits, score }: Pick<Compared['this'], 'audits' | 'score'>) => (audits === 0 ? 'No audits' : scoreText({ score }));

// What the average score of a period stands on.
export function scoredText({ audits, withoutScore }: Compared['this']): string {
  return `of ${counted(audits, 'audit')}${withoutScore > 0 ? `, ${withoutScore.toLocaleString('en-GB')} without a score` : ''}`;
}

// How a question was answered.
export const answersText = ({ passed, failed, notApplicable }: Pick<QuestionRow, 'passed' | 'failed' | 'notApplicable'>) =>
  [`${passed.toLocaleString('en-GB')} passed`, `${failed.toLocaleString('en-GB')} failed`, ...(notApplicable > 0 ? [`${notApplicable.toLocaleString('en-GB')} N/A`] : [])].join(', ');

export const howNames: Record<AnswerHow, string> = { passed: 'Pass', failed: 'Fail', not_applicable: 'N/A', none: 'No answer' };

// How many questions of an audit failed.
export const failedText = ({ failed, notApplicable }: Pick<QuestionRow, 'failed' | 'notApplicable'>) =>
  `${failed === 0 ? 'None' : failed.toLocaleString('en-GB')} failed${notApplicable > 0 ? `, ${notApplicable.toLocaleString('en-GB')} N/A` : ''}`;

// The one table of the summary: every measure is worded the same way.
export function summaryRows({ this: now, before, change }: Compared): { name: string; detail: string; now: string; before: string; change: string }[] {
  const row = (name: string, a: number, b: number) => ({ name, detail: '', now: a.toLocaleString('en-GB'), before: b.toLocaleString('en-GB'), change: moreText(a, b) });
  return [
    { name: 'Average score', detail: now.withoutScore > 0 ? `${counted(now.withoutScore, 'audit')} without a score` : '', now: averageText(now), before: averageText(before), change: pointsText(change) },
    row('Audits', now.audits, before.audits),
    row('Failed questions', now.failed, before.failed),
    row('Critical failures', now.critical, before.critical),
  ];
}

// An audit in which an extra field is empty has no name to be compared by.
export const comparedName = ({ name }: Pick<ComparedRow, 'name'>) => name || notFilledIn;

// What the figures can be compared by with a checklist, or without one. Only a list that all these audits can have.
export function comparedBy(fields: FieldChoice[], checklist: string): NamedChoice[] {
  return [
    { id: 'site', name: 'Site' },
    { id: 'section', name: 'Section' },
    { id: 'question', name: 'Question' },
    { id: 'person', name: 'Person' },
    ...fields.filter(({ type, checklistId }) => type === 'list' && (!checklistId || checklistId === checklist)).map(({ id, label }) => ({ id, name: label })),
  ];
}

// These two compare answers, all the others compare audits.
export const byAnswers = (by: string) => by === 'section' || by === 'question';

// Report tags that some question of these audits can have, each code once.
export function tagsFor(tags: TagChoice[], checklist: string): NamedChoice[] {
  const all = tags.filter(({ checklistId }) => !checklist || !checklistId || checklistId === checklist);
  return [...new Map(all.map(({ code, description }) => [code.toLowerCase(), { id: code, name: [code, description].filter(Boolean).join(', ') }])).values()];
}

const filters = ['department', 'site', 'checklist', 'auditor', 'result'] as const;

// What an address has set of the period and the filters, and nothing else of it.
export function askedOf(address: string): { period: PeriodKind; from: string; to: string; narrow: Narrow } {
  const all = new URLSearchParams(address);
  const of = (name: string) => all.get(name) ?? '';
  const kept = [...all].filter(([name]) => name.startsWith(nameOf('')) || (filters as readonly string[]).includes(name));
  const period = of('period');
  return { period: Object.hasOwn(periodNames, period) ? (period as PeriodKind) : 'month', from: of('from'), to: of('to'), narrow: narrowOf(String(new URLSearchParams(kept))) };
}

// The filters in words, such as "Site: Harbour Street", for paper and for a page that has none itself.
export function filterWords(narrow: Narrow, { departments, sites, checklists, auditors, fields }: ResultChoices): string[] {
  const one = (label: string, id: string, from: NamedChoice[]) => (id ? [`${label}: ${from.find((choice) => choice.id === id)?.name ?? 'another one'}`] : []);
  return [
    ...one('Department', narrow.department, departments),
    ...one('Site', narrow.site, sites),
    ...one('Checklist', narrow.checklist, checklists),
    ...one('Auditor', narrow.auditor, auditors),
    ...(narrow.result === 'failed' ? ['Failed audits only'] : narrow.result ? ['No failed audits'] : []),
    ...fields.flatMap(({ id, label }) => (narrow[nameOf(id)] ? [`${label}: ${narrow[nameOf(id)]}`] : [])),
  ];
}
