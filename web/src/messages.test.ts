import { describe, expect, it, test } from 'vitest';
import type { MessageDetails, MessagePerson, MessageRow, PhoneMessage } from './api/types';
import { confirmedText, copyOfMessage, countText, didText, newMessage, publishedText, readText, startsText, stateText } from './messages';
import { isToConfirm, shownNow } from './store/messages';

const now = new Date('2027-01-11T23:30:00Z');

describe('a message to write', () => {
  it('begins today, on the clocks of the person who writes it, and ends in a week', () => {
    expect(newMessage(now, 'Europe/London', 'all')).toMatchObject({ place: 'all', startOn: '2027-01-11', endOn: '2027-01-18', startTime: '09:00' });
    expect(newMessage(now, 'Asia/Tokyo', '')).toMatchObject({ startOn: '2027-01-12', endOn: '2027-01-19' });
  });

  it('is a copy with new days only where the old ones are over', () => {
    const old: MessageDetails = { ...newMessage(now, 'Europe/London', 'all'), title: 'Fridge doors', text: 'Keep them shut.', chosen: ['tom'], mustConfirm: true, frequency: 'daily', startTime: '07:15' };
    expect(copyOfMessage({ ...old, startOn: '2027-01-04', endOn: '2027-01-20' }, now, 'Europe/London')).toEqual(old);
    const later = { ...old, startOn: '2027-02-01', endOn: '2027-02-03' };
    expect(copyOfMessage(later, now, 'Europe/London')).toEqual(later);
  });
});

const row: MessageRow = { id: 'a', title: 'Fridge doors', author: 'Amara Osei', state: 'running', frequency: 'once', startOn: '2027-01-11', endOn: '2027-01-18', startTime: '09:00', mustConfirm: true, people: 5, read: 3, confirmed: 2 };

test.each<[Partial<MessageRow>, string, string, string]>([
  [{}, '3 of 5', '2 of 5', 'Read by 3 of 5, confirmed by 2'],
  [{ mustConfirm: false, confirmed: 0 }, '3 of 5', 'Not asked', 'Read by 3 of 5'],
  [{ state: 'planned', read: 0, confirmed: 0 }, 'Not sent', 'Not sent', 'Goes to 5 people'],
  // It has begun for somebody further east.
  [{ state: 'planned', read: 1, confirmed: 0, people: 1 }, '1 of 1', 'Not sent', 'Read by 1 of 1, confirmed by 0'],
  [{ state: 'stopped' }, '3 of 5', '2 of 5', 'Read by 3 of 5, confirmed by 2'],
])('counts %j', (part, read, confirmed, count) => {
  const one = { ...row, ...part };
  expect([readText(one), confirmedText(one), countText(one)]).toEqual([read, confirmed, count]);
});

it('says when it starts, and what became of it', () => {
  expect(startsText({ ...row, startOn: '', startTime: '' }, '2027-01-11')).toBe('No day yet');
  expect(startsText(row, '2027-01-12')).toContain('09:00');
  expect(stateText({ ...row, state: 'draft' }, '2027-01-12')).toBe('Draft');
  expect(stateText({ ...row, state: 'planned', startOn: '2027-01-13' }, '2027-01-12')).toBe('Planned, starts Wed 13 Jan 09:00');
  expect(stateText({ ...row, state: 'running', startOn: '2027-01-12' }, '2027-01-12')).toBe('Running, started today 09:00');
  expect(publishedText(row)).toBe('"Fridge doors" is published, to 5 people.');
  expect(publishedText({ ...row, state: 'planned', startOn: '2027-01-12', people: 1 })).toBe('"Fridge doors" goes out on Tue 12 January at 09:00, to 1 person.');
});

it('says what somebody did, and marks only those who still have something to do', () => {
  const person: MessagePerson = { id: 'tom', name: 'Tom', readAt: null, confirmedAt: null, begun: true, left: false };
  const at = '2027-01-11T09:05:00.000Z';
  expect(didText({ ...person, begun: false }, true)).toEqual({ text: 'Not sent yet', late: false });
  expect(didText(person, false)).toEqual({ text: 'Not read', late: true });
  expect(didText({ ...person, readAt: at }, false)).toEqual({ text: 'Read', late: false });
  expect(didText({ ...person, readAt: at }, true)).toEqual({ text: 'Read, not confirmed', late: true });
  expect(didText({ ...person, readAt: at, confirmedAt: at }, true)).toEqual({ text: 'Read and confirmed', late: false });
});

describe('the messages of now', () => {
  const message: PhoneMessage = { id: 'a', title: 'Fridge doors', text: 'Keep them shut.', author: 'Amara Osei', frequency: 'daily', startOn: '2027-01-10', endOn: '2027-01-12', startTime: '09:00', mustConfirm: true, seen: [{ day: '2027-01-10', readAt: '2027-01-10T10:00:00.000Z', confirmedAt: '2027-01-10T10:01:00.000Z' }] };
  const at = (time: string, here: { id: string; readAt: string; confirmedAt: string | null }[] = [], messages = [message]) => shownNow(messages, here, 'Europe/London', new Date(time));

  it('has a daily one anew each day', () => {
    expect(at('2027-01-10T12:00:00Z').map((one) => [one.day, isToConfirm(one)])).toEqual([['2027-01-10', false]]);
    expect(at('2027-01-11T08:59:59Z')).toEqual([]);
    expect(at('2027-01-11T09:00:00Z')).toMatchObject([{ day: '2027-01-11', seen: undefined }]);
    expect(at('2027-01-13T09:00:00Z')).toEqual([]);
  });

  it('puts what this phone did over what the server knows, and loses nothing of either', () => {
    const [read, confirmed] = ['2027-01-11T09:10:00.000Z', '2027-01-11T09:20:00.000Z'];
    const [mine] = at('2027-01-11T10:00:00Z', [{ id: 'a/2027-01-11', readAt: read, confirmedAt: null }]);
    expect(mine!.seen).toEqual({ day: '2027-01-11', readAt: read, confirmedAt: null });
    expect(isToConfirm(mine!)).toBe(true);
    // Another phone of the same person confirmed it.
    const known = { ...message, seen: [{ day: '2027-01-11', readAt: read, confirmedAt: confirmed }] };
    const [both] = at('2027-01-11T10:00:00Z', [{ id: 'a/2027-01-11', readAt: read, confirmedAt: null }], [known]);
    expect(isToConfirm(both!)).toBe(false);
  });
});
