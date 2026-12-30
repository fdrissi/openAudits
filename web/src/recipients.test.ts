import { expect, test } from 'vitest';
import type { Delivery, SendRecipient } from './api/types';
import { deliveryOf, leftOver, usualRecipients } from './recipients';

const delivery = (part: Partial<Delivery>): Delivery => ({ ...deliveryOf([], 'c'), ...part });
const site = [
  { siteId: 'hs', kind: 'to', email: 'tom@northside.example' },
  { siteId: 'hs', kind: 'cc', email: 'office@northside.example' },
  { siteId: 'mr', kind: 'to', email: 'priya@northside.example' },
];

test('puts the people of the site and of the checklist together, everybody once', () => {
  const both = delivery({ to: ['quality@northside.example', 'OFFICE@northside.example'], cc: ['Tom@Northside.example'], bcc: ['archive@northside.example', 'quality@northside.example'] });
  expect(usualRecipients(both, site, 'hs')).toEqual([
    { kind: 'to', email: 'tom@northside.example' },
    { kind: 'to', email: 'quality@northside.example' },
    { kind: 'to', email: 'OFFICE@northside.example' },
    { kind: 'bcc', email: 'archive@northside.example' },
  ]);
});

test('leaves the people of the site out when the checklist says so, and never takes those of another site', () => {
  expect(usualRecipients(delivery({ siteRecipients: false, cc: ['a@b.example'] }), site, 'hs')).toEqual([{ kind: 'cc', email: 'a@b.example' }]);
  expect(usualRecipients(delivery({}), site, 'new')).toEqual([]);
});

test('finds how a checklist is sent, and has something for one it does not know', () => {
  const own = delivery({ subject: 'Own' });
  expect(deliveryOf([own], 'c').subject).toBe('Own');
  expect(deliveryOf([own], 'other')).toMatchObject({ checklistId: 'other', attachPdf: true, to: [] });
  expect(deliveryOf(undefined, 'c').siteRecipients).toBe(true);
});

const to = (email: string, status: string): SendRecipient => ({ kind: 'to', email, status, reason: '' });

test('sends again only to those that did not get it and that no later email is for', () => {
  const first = { id: '1', recipients: [to('a@x.example', 'sent'), to('b@x.example', 'failed'), { ...to('c@x.example', 'failed'), kind: 'bcc' }] };
  expect(leftOver(first, [first])).toEqual([
    { kind: 'to', email: 'b@x.example' },
    { kind: 'bcc', email: 'c@x.example' },
  ]);
  // Whatever became of the later one: that has its own button.
  const second = { id: '2', recipients: [to('B@x.example', 'failed')] };
  expect(leftOver(first, [second, first])).toEqual([{ kind: 'bcc', email: 'c@x.example' }]);
  expect(leftOver(second, [second, first])).toEqual([{ kind: 'to', email: 'B@x.example' }]);
  const waiting = { id: '3', recipients: [to('b@x.example', 'waiting'), to('c@x.example', 'waiting')] };
  expect(leftOver(first, [waiting, second, first])).toEqual([]);
  expect(leftOver(waiting, [waiting, second, first])).toEqual([]);
});
