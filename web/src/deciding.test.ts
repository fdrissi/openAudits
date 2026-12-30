import { expect, test } from 'vitest';
import type { Signature } from './api/types';
import { decidedText, decideText, decisionOf, doneText, missingText, nextText } from './deciding';

const signature: Signature = { name: 'Tom Lindqvist', strokes: [], signedAt: '2027-01-11T08:00:00Z' };

test('says before a decision what happens and to how many people', () => {
  expect(decideText('approved', 'Joel Marsh', 0)).toBe('Approve audit');
  expect(decideText('approved', 'Joel Marsh', 1)).toBe('Approve and send to 1 person');
  expect(decideText('approved', 'Joel Marsh', 3)).toBe('Approve and send to 3 people');
  expect(decideText('sent_back', 'Joel Marsh', 3)).toBe('Send back to Joel Marsh');
  expect(nextText('approved', 'Joel Marsh', 0)).not.toContain('report goes');
  expect(nextText('approved', 'Joel Marsh', 2)).toContain('the report goes to 2 people at once');
  expect(nextText('sent_back', 'Joel Marsh', 2)).not.toContain('2 people');
});

test('asks for a comment to send back, and for a signature only when the rule does', () => {
  expect(missingText(decisionOf('sent_back', ' \n ', null), true)).toBe('Write a comment first');
  expect(missingText(decisionOf('sent_back', 'Look at the door.', null), true)).toBe('');
  expect(missingText(decisionOf('sent_back', 'x'.repeat(10_001), null), false)).toBe('The comment is too long');
  expect(missingText(decisionOf('approved', '', null), true)).toBe('Sign to approve');
  expect(missingText(decisionOf('approved', '', signature), true)).toBe('');
  expect(missingText(decisionOf('approved', '', null), false)).toBe('');
});

test('sends only what belongs to the decision', () => {
  expect(decisionOf('sent_back', ' Look at the door. ', signature)).toEqual({ decision: 'sent_back', comment: 'Look at the door.' });
  expect(decisionOf('approved', 'Look at the door.', signature)).toEqual({ decision: 'approved', comment: '', signature });
});

test('says who decided what and when', () => {
  const by = { round: 1, byName: 'Tom Lindqvist', at: '2027-01-11T08:05:00Z' };
  expect(decidedText({ ...by, decision: 'approved' }, 'Europe/Stockholm')).toBe('Tom Lindqvist approved this audit on Mon 11 January 2027, 09:05.');
  expect(decidedText({ ...by, decision: 'sent_back' }, 'Europe/London')).toMatch(/^Tom Lindqvist sent this audit back on .*, 08:05\.$/);
  expect(doneText({ ...by, decision: 'approved' }, 'Joel Marsh', 0)).toBe('Approved by you.');
  expect(doneText({ ...by, decision: 'approved', signed: signature }, 'Joel Marsh', 1)).toBe('Approved and signed by you. The report is on its way to 1 person.');
  expect(doneText({ ...by, decision: 'sent_back' }, 'Joel Marsh', 1)).toBe('Sent back to Joel Marsh with your comment.');
});
