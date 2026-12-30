import { useEffect, useState } from 'react';

// Dates are written like "Tue 12 January", with the year where it matters.
export function dayInWords(date: Date, timeZone: string, withYear = false): string {
  const part = partsOf(date, timeZone, { weekday: 'short', day: 'numeric', month: 'long', year: 'numeric' });
  return [part('weekday'), part('day'), part('month'), withYear ? part('year') : ''].filter(Boolean).join(' ');
}

// The same for a day without a time, such as 2027-01-12.
export function dayText(day: string, withYear = false): string {
  return dayInWords(new Date(`${day}T12:00:00Z`), 'UTC', withYear);
}

// A day where there is little room: "Today", "Mon 11 Jan", or "11 Dec 2026" when it is of another year than today.
export function shortDay(day: string, today: string): string {
  if (day === today) return 'Today';
  const part = partsOf(new Date(day), 'UTC', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' });
  const date = `${part('day')} ${part('month')}`;
  return day.slice(0, 4) === today.slice(0, 4) ? `${part('weekday')} ${date}` : `${date} ${part('year')}`;
}

// The day it is at a place, such as 2027-01-12.
export function dayAt(date: Date, timeZone: string): string {
  const part = partsOf(date, timeZone, { day: '2-digit', month: '2-digit', year: 'numeric' });
  return `${part('year')}-${part('month')}-${part('day')}`;
}

// The time at a place, such as 07:40.
export function timeAt(date: Date, timeZone: string): string {
  const part = partsOf(date, timeZone, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
  return `${part('hour')}:${part('minute')}`;
}

// How far a day is from another in words, or nothing for a day that is over.
export function daysAway(day: string, today: string): string {
  const days = Math.round((Date.parse(day) - Date.parse(today)) / 86_400_000);
  if (days === 0) return 'Today';
  if (days === 1) return 'Tomorrow';
  return days > 1 ? `In ${days} days` : '';
}

// The day that is so many days after another.
export function dayAfter(day: string, days: number): string {
  return new Date(Date.parse(day) + days * 86_400_000).toISOString().slice(0, 10);
}

// Such as "11 to 17 January 2027", with the month and the year twice only where they differ.
export function rangeText(from: string, to: string): string {
  const [first, last] = [from, to].map((day) => partsOf(new Date(day), 'UTC', { day: 'numeric', month: 'long', year: 'numeric' })) as [Part, Part];
  const whole = `${last('day')} ${last('month')} ${last('year')}`;
  if (from === to) return whole;
  const start = [first('day'), first('month') !== last('month') && first('month'), first('year') !== last('year') && first('year')];
  return `${start.filter(Boolean).join(' ')} to ${whole}`;
}

// Making one takes far longer than using it, and a list asks for the day of hundreds of rows.
const formats = new Map<string, Intl.DateTimeFormat>();

type Part = (type: Intl.DateTimeFormatPartTypes) => string;

function partsOf(date: Date, timeZone: string, options: Intl.DateTimeFormatOptions): Part {
  const key = JSON.stringify([timeZone, options]);
  const format = formats.get(key) ?? new Intl.DateTimeFormat('en-GB', { ...options, timeZone });
  formats.set(key, format);
  const parts = format.formatToParts(date);
  return (type) => parts.find((p) => p.type === type)?.value ?? '';
}

// The time now, read again when the person comes back to the app, which may be the next day. Where the time of the day
// counts it is read again every so many milliseconds too.
export function useNow(every = 0): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const update = () => setNow(new Date());
    document.addEventListener('visibilitychange', update);
    const timer = every && setInterval(update, every);
    return () => {
      document.removeEventListener('visibilitychange', update);
      clearInterval(timer);
    };
  }, [every]);
  return now;
}
