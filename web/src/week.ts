import type { ScheduleWeek, WeekEntry, WeekSite } from './api/types';
import { dayAfter, dayText, rangeText } from './dates';
import { weekdayOf } from './schedule';
import { askedText } from './wording';

// The words of the week view.

const isDay = (text: string) => /^\d{4}-\d\d-\d\d$/.test(text) && !Number.isNaN(Date.parse(text));

// The Monday of the week that a day is in. today counts for a text that is no day.
export function mondayOf(day: string, today: string): string {
  const on = isDay(day) ? day : today;
  return dayAfter(on, 1 - weekdayOf(on));
}

export const weekDays = (monday: string) => [0, 1, 2, 3, 4, 5, 6].map((n) => dayAfter(monday, n));

export const weekText = (monday: string) => rangeText(monday, dayAfter(monday, 6));

// The checklist, or the title of the schedule when the site has the same checklist twice on that day.
export function nameOf(entry: WeekEntry, { entries }: WeekSite): string {
  const twice = entries.some(({ id, day, checklistName }) => id !== entry.id && day === entry.day && checklistName === entry.checklistName);
  return twice ? entry.title : entry.checklistName;
}

export function whoText({ who, people }: Pick<WeekEntry, 'who' | 'people'>): string {
  if (people === 0) return 'Nobody who does audits';
  return people < 3 ? who.join(' or ') : `${who[0]} or ${people - 1} others`;
}

type Said = { status: 'pass' | 'late' | 'open' | 'fail' | null; text: string };

// How one stands, in words, with the time that it is due.
export function stateOf({ state, late, locks, finishBy, approval, askedName }: Pick<WeekEntry, 'state' | 'late' | 'locks' | 'finishBy' | 'approval' | 'askedName'>): Said {
  if (approval) {
    const said = approval === 'waiting' ? askedText(askedName) : 'Sent back';
    return { status: approval === 'waiting' ? 'open' : 'fail', text: late ? `${said}, done late` : said };
  }
  const due = `due ${finishBy}`;
  switch (state) {
    case 'done':
      return { status: 'pass', text: late ? `Done late, ${due}` : `Done, ${due}` };
    case 'skipped':
      return { status: null, text: 'Skipped' };
    case 'started':
      return late ? { status: 'late', text: `Started, late, ${due}` } : { status: null, text: `Started, ${due}` };
    default:
      if (!late) return { status: null, text: `Due ${finishBy}` };
      return { status: 'late', text: locks ? `Missed, ${due}` : `Late, ${due}` };
  }
}

// What to say about days that are too far ahead to be there already, or nothing.
export function beyondText({ from, until }: ScheduleWeek): string {
  return dayAfter(from, 6) <= until ? '' : `Audits show here 60 days ahead, for now until ${dayText(until, true)}. Later ones come day by day.`;
}
