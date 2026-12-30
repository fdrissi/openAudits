import { expect, test } from 'vitest';
import { pastKeeping } from './keeping';

const day = 86_400_000;
const now = Date.parse('2027-03-01T12:00:00Z');
const ago = (days: number) => new Date(now - days * day).toISOString();
const audit = (id: string, days: number, sent = true) => ({ id, status: 'finished' as const, finishedAt: ago(days), sent });

test('lets go of finished audits after 30 days', () => {
  expect(pastKeeping([audit('new', 1), audit('last day', 29.9), audit('old', 30.1)], [], [], now)).toEqual(['old']);
  // The report of an audit that was done on another phone, and one that is both here and there.
  expect(pastKeeping([audit('old', 40)], [audit('old', 40), audit('other', 31), audit('fresh', 3)], [], now)).toEqual(['old', 'other']);
});

test('keeps everything that the server does not have, whatever the clock says', () => {
  const audits = [
    audit('not confirmed', 400, false),
    audit('something waits', 400),
    audit('only its email waits', 400),
    { id: 'open', status: 'in_progress' as const, finishedAt: null, sent: false },
    audit('sent', 2),
  ];
  const items = [{ auditId: 'something waits' }, { auditId: 'only its email waits' }, { auditId: '' }];
  // Even when there is a report of it, from an earlier answer of the server.
  const reports = [audit('not confirmed', 400), audit('something waits', 400)];
  for (const years of [-50, -1, 0]) expect(pastKeeping(audits, reports, items, now + years * 365 * day)).toEqual([]);
  // A clock that is far ahead only lets go of what the server has.
  for (const years of [1, 50]) expect(pastKeeping(audits, reports, items, now + years * 365 * day)).toEqual(['sent']);
});
