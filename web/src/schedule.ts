import type { Rule, RuleUnit, ScheduleDetails } from './api/types';
import { dayAfter } from './dates';
import { validAddress } from './send';
import { validDate } from './validation';

// Which days a schedule falls on, and when. The same functions as in internal/schedule on the server. The cases in
// testdata/schedule keep the two equal.

// The days of a rule between two days, both included.
export function daysOf(rule: Rule, from: string, to: string): string[] {
  const days: string[] = [];
  const last = rule.ends === 'date' && rule.until < to ? rule.until : to;
  let times = 0;
  for (let turn = 0; ; turn++) {
    const { first, found } = inTurn(rule, turn);
    if (first > last) return days;
    for (const day of found) {
      if (day < rule.start) continue;
      if (day > last || (rule.ends === 'count' && ++times > rule.times)) return days;
      if (day >= from) days.push(day);
    }
  }
}

// The days of one round of the rule, such as every second week, and the day the round begins on.
function inTurn(rule: Rule, turn: number): { first: string; found: string[] } {
  const [every, unit] = stepOf(rule);
  if (unit === 'days') {
    const day = dayAfter(rule.start, turn * every);
    return { first: day, found: [day] };
  }
  if (unit === 'weeks') {
    const monday = dayAfter(rule.start, turn * every * 7 - weekdayOf(rule.start) + 1);
    return { first: monday, found: [1, 2, 3, 4, 5, 6, 7].filter((n) => rule.weekdays.includes(n)).map((n) => dayAfter(monday, n - 1)) };
  }
  const start = new Date(rule.start);
  const first = new Date(Date.UTC(start.getUTCFullYear(), start.getUTCMonth() + turn * every, 1)).toISOString().slice(0, 10);
  return { first, found: [inMonth(rule, first)] };
}

function inMonth({ monthDay, day, week, weekday }: Rule, first: string): string {
  const length = monthLength(first);
  let number = length;
  if (monthDay === 'day') number = Math.min(day, length);
  if (monthDay === 'weekday') {
    number = 1 + ((weekday - weekdayOf(first) + 7) % 7) + (week - 1) * 7;
    if (number > length) number -= 7;
  }
  return dayAfter(first, number - 1);
}

export function monthLength(day: string): number {
  const date = new Date(day);
  return new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth() + 1, 0)).getUTCDate();
}

export function stepOf({ frequency, every, unit }: Pick<Rule, 'frequency' | 'every' | 'unit'>): [number, RuleUnit] {
  if (frequency === 'custom') return [Math.max(every, 1), unit];
  const steps: Partial<Record<Rule['frequency'], [number, RuleUnit]>> = { weekly: [1, 'weeks'], monthly: [1, 'months'], quarterly: [3, 'months'], yearly: [12, 'months'] };
  return steps[frequency] ?? [1, 'days'];
}

// 1 for Monday to 7 for Sunday.
export function weekdayOf(day: string): number {
  return ((new Date(day).getUTCDay() + 6) % 7) + 1;
}

export const maxTitle = 200;
export const maxCategory = 100;
export const maxText = 500;
export const maxChosen = 50;

export type ScheduleField =
  | 'title'
  | 'category'
  | 'description'
  | 'checklistId'
  | 'siteIds'
  | 'peopleIds'
  | 'frequency'
  | 'every'
  | 'weekdays'
  | 'monthDay'
  | 'day'
  | 'week'
  | 'start'
  | 'ends'
  | 'times'
  | 'until'
  | 'from'
  | 'rule'
  | 'startTime'
  | 'finishBy'
  | 'warnNumber'
  | 'notify'
  | 'early';
export type ScheduleProblems = Partial<Record<ScheduleField, string>>;

const forTheRule: ScheduleField[] = ['frequency', 'every', 'weekdays', 'monthDay', 'day', 'week', 'start', 'times', 'until', 'from'];

// What is wrong with each field of a schedule. today is the earliest day it is at one of its sites, and from the day a
// change counts from, which a new one does not have. A start that was there before the change can be in the past.
export function checkSchedule(d: ScheduleDetails, today: string, from: string, startBefore: string): ScheduleProblems {
  const wrong: ScheduleProblems = {};
  const add = (field: ScheduleField, message: string) => {
    wrong[field] ??= message;
  };
  const long = (field: ScheduleField, text: string, most: number) => {
    if ([...text].length > most) add(field, `Use up to ${most} characters.`);
  };
  if (!d.title.trim()) add('title', 'Type a title.');
  long('title', d.title, maxTitle);
  long('category', d.category, maxCategory);
  long('description', d.description, maxText);
  if (!d.checklistId) add('checklistId', 'Pick a checklist.');
  if (!d.siteIds.length) add('siteIds', 'Pick at least one site.');
  else if (d.siteIds.length > maxChosen) add('siteIds', `Pick ${maxChosen} sites at most.`);
  if (!d.peopleIds.length) add('peopleIds', 'Pick at least one person.');
  else if (d.peopleIds.length > maxChosen) add('peopleIds', `Pick ${maxChosen} people at most.`);
  checkRule(d.rule, today, startBefore, add);
  if (from && (!validDate(from) || from < today)) add('from', 'Pick today or a later date.');
  if (!forTheRule.some((field) => wrong[field]) && !firstDay(d.rule, from > d.rule.start ? from : d.rule.start)) {
    add('rule', 'These choices give no day at all. Look at the days, the start date and the end.');
  }
  if (d.startTime && !validTime(d.startTime)) add('startTime', 'Type a time such as 07:30.');
  if (!validTime(d.finishBy)) add('finishBy', 'Pick a time.');
  else if (d.startTime && d.finishBy <= d.startTime) add('finishBy', 'Finish after the start time.');
  if (d.warns && !(d.warnNumber >= 1 && d.warnNumber <= 99)) add('warnNumber', 'Type a number from 1 to 99.');
  if (d.notifies && !d.notify) add('notify', 'Type an email address.');
  else if (d.notifies && !validAddress(d.notify)) add('notify', 'Check this email address.');
  if (d.early && !d.earlyDays && !d.earlyHours) add('early', 'Type how many days or hours.');
  else if (d.early && !(d.earlyDays >= 0 && d.earlyDays <= 30 && d.earlyHours >= 0 && d.earlyHours <= 23)) add('early', 'Use up to 30 days and 23 hours.');
  return wrong;
}

function checkRule(rule: Rule, today: string, startBefore: string, add: (field: ScheduleField, message: string) => void) {
  const between = (number: number, least: number, most: number) => number >= least && number <= most;
  if (!rule.frequency) add('frequency', 'Pick how often.');
  if (rule.frequency === 'custom' && !between(rule.every, 1, 99)) add('every', 'Type a number from 1 to 99.');
  const unit = stepOf(rule)[1];
  if (unit === 'weeks' && !(rule.weekdays.length && rule.weekdays.every((day) => between(day, 1, 7)))) add('weekdays', 'Pick at least one day.');
  if (unit === 'months') {
    if (rule.monthDay === 'day') {
      if (!between(rule.day, 1, 31)) add('day', 'Type a day from 1 to 31.');
    } else if (rule.monthDay === 'weekday') {
      if (!between(rule.week, 1, 5) || !between(rule.weekday, 1, 7)) add('week', 'Pick a week and a day.');
    } else if (rule.monthDay !== 'last') add('monthDay', 'Pick a day of the month.');
  }
  if (!validDate(rule.start)) add('start', 'Pick a start date.');
  else if (rule.start < today && rule.start !== startBefore) add('start', 'Pick today or a later date.');
  if (rule.ends === 'count') {
    if (!between(rule.times, 1, 999)) add('times', 'Type a number from 1 to 999.');
  } else if (rule.ends === 'date') {
    if (!validDate(rule.until)) add('until', 'Pick the last date.');
    else if (rule.until < rule.start) add('until', 'Pick the start date or a later one.');
  } else if (rule.ends !== 'never') add('ends', 'Pick when it ends.');
}

// The first day of a rule from a day on, or nothing. Two rounds of the longest rule take 17 years.
export function firstDay(rule: Rule, from: string): string | undefined {
  return daysOf(rule, from, dayAfter(from, 366))[0] ?? daysOf(rule, from, dayAfter(from, 17 * 366))[0];
}

const validTime = (text: string) => /^([01]\d|2[0-3]):[0-5]\d$/.test(text);
