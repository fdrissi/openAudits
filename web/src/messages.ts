import type { MessageDetails, MessagePerson, MessageRow, MessageState } from './api/types';
import { dayAfter, dayAt, dayText, shortDay } from './dates';
import { counted } from './setup';

// What the page that writes messages says of them.

export const stateNames: Record<MessageState, string> = { draft: 'Draft', planned: 'Planned', running: 'Running', ended: 'Ended', stopped: 'Stopped' };

// A message is on the phones for a week unless somebody chooses other days.
const usualDays = 7;

export function newMessage(now: Date, timeZone: string, place: string): MessageDetails {
  const today = dayAt(now, timeZone);
  return { place, sendTo: 'people', chosen: [], title: '', text: '', frequency: 'once', startOn: today, endOn: dayAfter(today, usualDays), startTime: '09:00', mustConfirm: false };
}

// A copy has the words and the people of another message. Days that are over make no sense in it.
export function copyOfMessage(details: MessageDetails, now: Date, timeZone: string): MessageDetails {
  const { startOn, endOn } = newMessage(now, timeZone, '');
  return details.startOn < startOn ? { ...details, startOn, endOn } : details;
}

export const startsText = ({ startOn, startTime }: MessageRow, today: string) => (startOn ? `${shortDay(startOn, today)} ${startTime}`.trim() : 'No day yet');

// The same as a sentence, where the table has no columns.
export function stateText(row: MessageRow, today: string): string {
  const days = row.state === 'draft' ? '' : `, ${row.state === 'planned' ? 'starts' : 'started'} ${startsText(row, today).replace(/^Today/, 'today')}`;
  return `${stateNames[row.state]}${days}`;
}

export function readText({ state, read, people }: MessageRow): string {
  return state === 'draft' || (state === 'planned' && read === 0) ? 'Not sent' : `${read} of ${people}`;
}

export function confirmedText({ mustConfirm, state, confirmed, people }: MessageRow): string {
  if (!mustConfirm) return 'Not asked';
  return state === 'draft' || (state === 'planned' && confirmed === 0) ? 'Not sent' : `${confirmed} of ${people}`;
}

export const countText = ({ state, people, read, confirmed, mustConfirm }: MessageRow) =>
  state === 'planned' && read === 0 ? `Goes to ${counted(people, 'person', 'people')}` : `Read by ${read} of ${people}${mustConfirm ? `, confirmed by ${confirmed}` : ''}`;

// What somebody did with a message. late is for whoever still has something to do.
export function didText({ readAt, confirmedAt, begun }: MessagePerson, mustConfirm: boolean): { text: string; late: boolean } {
  if (confirmedAt) return { text: 'Read and confirmed', late: false };
  if (readAt) return mustConfirm ? { text: 'Read, not confirmed', late: true } : { text: 'Read', late: false };
  return begun ? { text: 'Not read', late: true } : { text: 'Not sent yet', late: false };
}

export function publishedText({ title, state, startOn, startTime, people }: MessageRow): string {
  const to = counted(people, 'person', 'people');
  return state === 'planned' ? `"${title}" goes out on ${dayText(startOn)} at ${startTime}, to ${to}.` : `"${title}" is published, to ${to}.`;
}

export const everyDay = ({ frequency }: Pick<MessageDetails, 'frequency'>) => (frequency === 'daily' ? ', every day' : '');
