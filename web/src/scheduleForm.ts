import type { Rule, ScheduleChange, ScheduleClash, ScheduleDetails, ScheduleImportRow, ScheduleKept, ScheduleProblem, ScheduleRow, ScheduleView, Site } from './api/types';
import { companyFor } from './companies';
import { dayAfter, dayAt, dayText, timeAt } from './dates';
import { daysOf, firstDay, monthLength, stepOf, weekdayOf } from './schedule';
import type { Session } from './store/db';

// The form of a schedule: what is in it, what it sends, and all of it in words.

type RuleNumbers = 'every' | 'day' | 'times';
type Numbers = 'warnNumber' | 'earlyDays' | 'earlyHours';

// A number is null while its field is empty.
export type RuleDraft = Omit<Rule, RuleNumbers> & Record<RuleNumbers, number | null>;
export type ScheduleDraft = Omit<ScheduleDetails, 'rule' | Numbers> & Record<Numbers, number | null> & { rule: RuleDraft };

const newRule = { frequency: '' as Rule['frequency'], every: 2, unit: 'weeks', monthDay: 'day', ends: 'never', times: null, until: '' } as const;

export function newDraft(start: string, finishBy: string): ScheduleDraft {
  return {
    title: '',
    category: '',
    description: '',
    checklistId: '',
    siteIds: [],
    peopleIds: [],
    rule: { ...newRule, start, ...daysLike(start) },
    startTime: '',
    finishBy,
    warns: false,
    warnNumber: 24,
    warnUnit: 'hours',
    notifies: false,
    notify: '',
    locks: false,
    swaps: false,
    early: false,
    earlyDays: null,
    earlyHours: null,
  };
}

// The weekday and the day of the month that a start date suggests. A fifth one counts as the last, so that no month
// is missed.
export function daysLike(start: string): Pick<Rule, 'weekdays' | 'day' | 'week' | 'weekday'> {
  const [day, weekday] = [Number(start.slice(8)), weekdayOf(start)];
  return { weekdays: [weekday], day, week: Math.ceil(day / 7), weekday };
}

export function draftOf(view: ScheduleView): ScheduleDraft {
  const { id: _, rev: __, stoppedFrom: ___, gone: ____, otherSites: _____, ...draft } = view;
  const { rule } = view;
  return {
    ...draft,
    // What was off starts with the usual numbers.
    ...(!view.warns && { warnNumber: 24 }),
    ...(!view.early && { earlyDays: null, earlyHours: null }),
    rule: { ...rule, ...(rule.frequency !== 'custom' && { every: newRule.every, unit: newRule.unit }), times: rule.times || null },
  };
}

// A copy starts again from a day on, without what is archived now.
export function copyOf(view: ScheduleView, start: string): ScheduleDraft {
  const draft = draftOf(view);
  const here = (id: string) => !(id in view.gone);
  return {
    ...draft,
    checklistId: here(draft.checklistId) ? draft.checklistId : '',
    siteIds: draft.siteIds.filter(here),
    peopleIds: draft.peopleIds.filter(here),
    rule: { ...draft.rule, start: draft.rule.start < start ? start : draft.rule.start },
  };
}

export const ruleOf = ({ every, day, times, ...rule }: RuleDraft): Rule => ({ ...rule, every: every ?? 0, day: day ?? 0, times: times ?? 0 });

// Every number counts only with what it belongs to.
export function detailsOf({ warnNumber, earlyDays, earlyHours, rule, ...draft }: ScheduleDraft): ScheduleDetails {
  return { ...draft, rule: ruleOf(rule), warnNumber: warnNumber ?? 0, earlyDays: earlyDays ?? 0, earlyHours: earlyHours ?? 0 };
}

export const changeOf = (draft: ScheduleDraft, from: string, rev: number): ScheduleChange => ({ ...detailsOf(draft), from, rev });

// The usual finish of the department all these sites are of, or else the one of the company.
export function usualFinish(session: Pick<Session, 'company' | 'departments' | 'sites'>, sites: Site[]): string {
  const finishes = new Set(sites.map((site) => companyFor(session, site).usualFinish));
  const [only] = finishes;
  return finishes.size === 1 && only ? only : session.company.usualFinish;
}

export const weekdays = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
export const weeksOfMonth = ['1st', '2nd', '3rd', '4th', 'last'];

const all = (names: string[]) => (names.length > 1 ? `${names.slice(0, -1).join(', ')} and ${names.at(-1)}` : (names[0] ?? ''));

// Such as "19 January", with the year when it is not this one.
function dateText(day: string, today: string): string {
  return dayText(day, day.slice(0, 4) !== today.slice(0, 4)).replace(/^\w+ /, '');
}

// Such as "every Tuesday and Friday" and "every 3 months on the last Friday". Empty while something is missing.
export function ruleText(rule: Rule): string {
  if (!rule.frequency || !rule.start) return '';
  const [every, unit] = stepOf(rule);
  if (unit === 'days') return every === 1 ? 'every day' : `every ${every} days`;
  if (unit === 'weeks') {
    const days = [...rule.weekdays].sort((a, b) => a - b);
    if (days.length === 0) return '';
    const names = days.join('') === '12345' ? 'Monday to Friday' : all(days.map((day) => weekdays[day - 1]!));
    if (every > 1) return `every ${every} weeks on ${days.length === 7 ? 'every day' : names}`;
    return days.length === 7 ? 'every day' : `every ${names}`;
  }
  const month = dayText(`${rule.start.slice(0, 7)}-01`).split(' ')[2]!;
  const yearly = every === 12;
  const often = yearly ? 'every year' : every === 1 ? 'every month' : `every ${every} months`;
  if (rule.monthDay !== 'day') {
    const which = rule.monthDay === 'last' ? 'last day' : `${weeksOfMonth[rule.week - 1]} ${weekdays[rule.weekday - 1]}`;
    return `${often} on the ${which}${yearly ? ` of ${month}` : ''}`;
  }
  if (!rule.day) return '';
  if (!yearly) return `${often} on day ${rule.day}${rule.day > 28 ? ' (or the last day)' : ''}`;
  const length = monthLength(rule.start);
  if (month === 'February' && rule.day > 28) return `${often} on the last day of February`;
  return `${often} on ${Math.min(rule.day, length)} ${month}`;
}

function endText({ ends, times, until }: Rule, today: string): string {
  if (ends === 'count' && times) return `, ${times.toLocaleString('en-GB')} ${times === 1 ? 'time' : 'times'}`;
  return ends === 'date' && until ? `, until ${dateText(until, today)}` : '';
}

// Such as "Food safety at 2 sites, every Tuesday by 15:00, starting 19 January". names has the checklist and the
// sites, and from is the first day that counts. What is not filled in yet is left out.
export function summaryText(d: ScheduleDetails, names: { checklist: string; sites: string[] }, from: string, today: string): string {
  const what = names.checklist || 'An audit';
  const where = names.sites.length === 0 ? '' : ` at ${names.sites.length === 1 ? names.sites[0] : `${names.sites.length} sites`}`;
  const often = ruleText(d.rule);
  const by = d.finishBy && ` by ${d.finishBy}`;
  if (!often) return `${what}${where}${by}`;
  const first = firstDay(d.rule, from);
  const parts = [`${what}${where}, ${often}${by}${endText(d.rule, today)}`, first && `starting ${dateText(first, today)}`];
  return parts.filter(Boolean).join(', ');
}

// The same for the list, where the schedule may have started long ago.
export function rowText({ rule, finishBy }: Pick<ScheduleRow, 'rule' | 'finishBy'>, today: string): string {
  const text = `${ruleText(rule)} by ${finishBy}${endText(rule, today)}`;
  return text[0]!.toUpperCase() + text.slice(1);
}

// Whether a day is over at a place. The server plans nothing new for such a day.
export const isOver = (day: string, finishBy: string, timeZone: string, now: Date) => `${dayAt(now, timeZone)} ${timeAt(now, timeZone)}` >= `${day} ${finishBy}`;

export type Beginning = { from: string; over: number; note: string };

// From which day on there are audits, when from is the first day that counts. Today may be over at some of the sites or
// at all of them, and the note says so. over is at how many.
export function beginning({ rule, finishBy }: Pick<ScheduleDetails, 'rule' | 'finishBy'>, from: string, today: string, sites: number, over: number): Beginning {
  if (over === 0 || from > today || daysOf(rule, today, today).length === 0) return { from, over: 0, note: '' };
  const tomorrow = dayAfter(today, 1);
  const next = firstDay(rule, tomorrow);
  const day = next && `${weekdays[weekdayOf(next) - 1]} ${dateText(next, today)}`;
  if (over === sites) return { from: tomorrow, over: 0, note: `Today is over at ${finishBy}, so ${day ? `the first audit is on ${day}` : 'there is no audit'}.` };
  const they = over === 1 ? (day ? `That site starts on ${day}` : 'That site gets no audit') : day ? `They start on ${day}` : 'They get no audit';
  return { from, over, note: `Today is over at ${over} of the ${sites} sites. ${they}.` };
}

const shownDays = 4;

export type Preview = { next: string[]; total: string };

// The first dates and how many audits there will be, one for each site on each day. The first day is over at some sites.
export function preview(rule: Rule, sites: number, from: string, over = 0): Preview {
  const year = daysOf(rule, from, dayAfter(from, 364));
  const next = year.length < shownDays ? daysOf(rule, from, dayAfter(from, 17 * 366)) : year;
  const count = year.length * sites - over;
  const audits = `${count.toLocaleString('en-GB')} ${count === 1 ? 'audit' : 'audits'}`;
  const goesOn = firstDay(rule, dayAfter(from, 365)) !== undefined;
  return { next: next.slice(0, shownDays), total: count === 0 ? '' : `${audits} ${goesOn ? 'in the first 12 months' : 'in all'}` };
}

export const timesText = ({ startTime, finishBy }: Pick<ScheduleDetails, 'startTime' | 'finishBy'>) =>
  startTime && finishBy ? `${startTime} to ${finishBy}` : finishBy ? `By ${finishBy}` : startTime ? `From ${startTime}` : '';

// Such as "Email 24 hours before, locked when late, can start early".
export function settingsText(d: ScheduleDetails): string {
  const unit = d.warnNumber === 1 ? d.warnUnit.slice(0, -1) : d.warnUnit;
  const parts = [
    d.warns && d.warnNumber > 0 && `email ${d.warnNumber} ${unit} before`,
    d.notifies && d.notify.trim() && `tells ${d.notify.trim()} when it is done or late`,
    d.locks && 'locked when late',
    d.swaps && 'can be swapped',
    d.early && 'can start early',
  ];
  const text = parts.filter(Boolean).join(', ');
  return text.slice(0, 1).toUpperCase() + text.slice(1);
}

const mostNamed = 3;

// A few lines, and how many more there are.
function few(lines: string[]): string[] {
  return lines.length > mostNamed ? [...lines.slice(0, mostNamed), `And ${lines.length - mostNamed} more.`] : lines;
}

export const clashLines = (clashes: ScheduleClash[]) => few(clashes.map(({ siteName, title, day }) => `${siteName} already has ${title} on ${dayText(day)}.`));

// The same for a row of an import, where the server gives the first few with their first day.
export function importClashLines({ clashes, clashCount }: Pick<ScheduleImportRow, 'clashes' | 'clashCount'>, today: string): string[] {
  const lines = clashes.map(({ siteName, title, day, row }) => {
    const on = dayText(day, day.slice(0, 4) !== today.slice(0, 4));
    return row > 0 ? `${siteName} gets ${title} of row ${row} too, first on ${on}.` : `${siteName} already has ${title}, first on ${on}.`;
  });
  return clashCount > lines.length ? [...lines, `And ${clashCount - lines.length} more.`] : lines;
}

// A planned one stays when it is late already.
const keptWords: Record<string, string> = { planned: 'late', started: 'started', done: 'finished', skipped: 'skipped' };

export const keptLines = (kept: ScheduleKept[]) =>
  few(kept.map(({ siteName, day, state, assignedTo }) => `${siteName}, ${dayText(day)}, ${assignedTo ? `given to ${assignedTo}` : keptWords[state]}`));

// Why nothing new is planned, or not everything.
export const problemWords: Record<ScheduleProblem, string> = {
  '': '',
  checklist: 'No new audits: its checklist is archived',
  sites: 'No new audits: its sites are archived',
  people: 'No new audits: nobody in it can do audits any more',
  site: 'Some of its sites are archived',
  person: 'Some of its people cannot do audits any more',
};

export function problemOf({ checklistId, siteIds, peopleIds, gone }: Pick<ScheduleView, 'checklistId' | 'siteIds' | 'peopleIds' | 'gone'>): ScheduleProblem {
  const isGone = (id: string) => id in gone;
  if (isGone(checklistId)) return 'checklist';
  if (siteIds.every(isGone)) return 'sites';
  if (peopleIds.every(isGone)) return 'people';
  return siteIds.some(isGone) ? 'site' : peopleIds.some(isGone) ? 'person' : '';
}
