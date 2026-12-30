import type { AuditPlan, Occurrence, Site } from './api/types';
import { dayAt, dayText } from './dates';
import { list } from './wording';

// The planned audits of a person, as their phone knows them. The sentences and days of a rule are in schedule.ts,
// which the first screen goes without.

// What an audit on this phone says about the planned one it was started from.
type Held = { id: string; status: string; occurrenceId?: string; plan?: AuditPlan };

// here is the audit on this phone that counts for it, or empty.
export type Planned = Occurrence & { here: string };

// The planned audits with what this phone did since the server gave them.
export function plannedNow(occurrences: Occurrence[], audits: Held[], removed: string[]): Planned[] {
  const own = new Map(audits.flatMap((audit) => (audit.occurrenceId && !audit.plan?.apart ? [[audit.occurrenceId, audit]] : [])));
  const gone = new Set(removed);
  return occurrences.map((one) => {
    const audit = own.get(one.id);
    if (audit) return { ...one, state: audit.status === 'in_progress' ? 'started' : 'done', auditId: audit.id, here: audit.id };
    if (one.auditId && gone.has(one.auditId)) return { ...one, state: 'planned', auditId: '', startedBy: '', here: '' };
    return { ...one, here: '' };
  });
}

export type Standing = 'early' | 'open' | 'late' | 'missed';

// How one that nobody started stands. It can be started when it is open or late.
export function standingOf({ opensAt, dueAt, locks }: Occurrence, now: Date): Standing {
  if (now.getTime() < Date.parse(opensAt)) return 'early';
  if (now.getTime() <= Date.parse(dueAt)) return 'open';
  return locks ? 'missed' : 'late';
}

export type Plan = {
  late: Planned[];
  today: Planned[];
  // Today's that somebody else started or finished.
  others: Planned[];
  next: Planned[];
};

const mostNext = 3;

// What Today shows of them. today is the day at a site.
export function planOf(planned: Planned[], today: (siteId: string) => string, now: Date): Plan {
  const plan: Plan = { late: [], today: [], others: [], next: [] };
  const byTime = [...planned].sort((a, b) => Date.parse(a.dueAt) - Date.parse(b.dueAt));
  for (const one of byTime) {
    if (one.here) continue; // it is with the audits
    const day = today(one.siteId);
    if (one.state !== 'planned') {
      if (one.day === day) plan.others.push(one);
    } else if (one.day > day) {
      if (plan.next.length < mostNext) plan.next.push(one);
    } else if (standingOf(one, now) === 'late') {
      plan.late.push(one);
    } else if (one.day === day) {
      plan.today.push(one);
    }
  }
  return plan;
}

// Gives the day at a site, and works out each time zone once.
export function dayAtSites(sites: Site[], own: string, now: Date): (siteId: string) => string {
  const zones = new Map(sites.map(({ id, timeZone }) => [id, timeZone]));
  const days = new Map<string, string>();
  return (siteId) => {
    const zone = zones.get(siteId) ?? own;
    const day = days.get(zone) ?? dayAt(now, zone);
    days.set(zone, day);
    return day;
  };
}

// The day only when it is not today: "due by 17:00", "due Mon 18 January by 17:00".
export function dueText({ day, finishBy }: Occurrence, today: string): string {
  return day === today ? `due by ${finishBy}` : `due ${dayText(day, day.slice(0, 4) !== today.slice(0, 4))} by ${finishBy}`;
}

// Such as "1 sent back, 1 late, 3 due today, 1 finished".
export function countText(counts: { sentBack: number; late: number; due: number; waiting: number; finished: number }): string {
  const words = { sentBack: 'sent back', late: 'late', due: 'due today', waiting: 'waiting for approval', finished: 'finished' };
  return (Object.keys(words) as (keyof typeof words)[]).flatMap((name) => (counts[name] > 0 ? [`${counts[name]} ${words[name]}`] : [])).join(', ');
}

// Why an audit does not count for the schedule, or nothing when it does.
export function apartText({ apart, startedBy, assignedTo, reason }: AuditPlan): string {
  switch (apart) {
    case 'taken':
      return `${startedBy || 'Somebody else'} started this one first.`;
    case 'gone':
      return 'The schedule changed and no longer has this one.';
    case 'skipped':
      return reason ? `This one was skipped in the schedule: ${/[.!?]$/.test(reason) ? reason : `${reason}.`}` : 'This one was skipped in the schedule.';
    case 'early':
      return 'It was started earlier than the schedule allows.';
    case 'late':
      return 'It was started after the schedule locked it.';
    case 'not_yours':
      return `The schedule gives this one to ${assignedTo || 'other people'}.`;
    default:
      return '';
  }
}

export function alsoText(names: string[]): string {
  return names.length === 0 ? '' : `${list(names)} started it too.`;
}

// How wrong the clock of the phone was, in minutes ahead.
export function clockText(minutes: number): string {
  const by = Math.abs(minutes);
  const [count, unit] = by < 120 ? [by, 'minute'] : by < 2880 ? [Math.round(by / 60), 'hour'] : [Math.round(by / 1440), 'day'];
  return `The clock of the phone was ${count} ${unit}${count === 1 ? '' : 's'} ${minutes > 0 ? 'ahead' : 'behind'} when this audit was sent. Its times can be wrong by that much.`;
}
