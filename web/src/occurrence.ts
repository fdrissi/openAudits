import type { Occurrence, OccurrenceView, Person } from './api/types';
import { dayAt, dayText, timeAt } from './dates';
import { standingOf } from './planned';
import { list } from './wording';

// The words about one planned audit that is open on a screen.

export const momentText = (moment: string, zone: string) => `${dayText(dayAt(new Date(moment), zone))} at ${timeAt(new Date(moment), zone)}`;

// Why one that nobody started cannot be started now, or nothing.
export function closedText(one: Occurrence, now: Date, zone: string): string {
  switch (standingOf(one, now)) {
    case 'early':
      return `It can be started from ${momentText(one.opensAt, zone).replace(' at 00:00', '')}.`;
    case 'missed':
      return `It was locked on ${momentText(one.dueAt, zone)}, because nobody had started it by then.`;
    default:
      return '';
  }
}

// Such as "08:00 to 15:00" or "By 15:00".
export const hoursText = ({ startTime, finishBy }: Occurrence) => (startTime ? `${startTime} to ${finishBy}` : `By ${finishBy}`);

type Who = { name: string; who: string; more: string };

// Who has to do it, or who did.
export function whoOf({ state, startedBy, assignedTo, assignedBy, people }: OccurrenceView): Who {
  if (state === 'started' || state === 'done') return { name: state === 'done' ? 'Done by' : 'Started by', who: startedBy || 'Not known, the audit was deleted', more: '' };
  if (assignedTo) return { name: 'Who', who: assignedTo.name, more: `For this day only, given by ${assignedBy}` };
  return { name: 'Who', who: people.length > 0 ? list(people.map(({ name }) => name), 'or') : 'Nobody who does audits', more: '' };
}

type Choice = { value: string; label: string };

// Whom I can give one to: first the people of its schedule, then anybody else of the company for who may ask them.
export function choicesOf(one: OccurrenceView, company: Person[], me: string): Choice[] {
  const covers = one.may.includes('cover');
  const inIt = new Set(one.people.map(({ id }) => id));
  const others = covers ? company.filter(({ id, noAudits }) => !inIt.has(id) && !noAudits) : [];
  const all = [...one.people.map(({ id, name }) => ({ value: id, label: name })), ...others.map(({ id, name }) => ({ value: id, label: `${name}, not in this schedule` }))];
  return all.filter(({ value }) => value !== one.assignedTo?.id && (covers || value !== me));
}
