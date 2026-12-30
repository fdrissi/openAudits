import type { Approval, Decide, Decision, Signature } from './api/types';
import { dayInWords, timeAt } from './dates';
import { characters, maxText } from './validation';

// What the page to approve an audit says, the same for a person who signed in and for somebody with a link.

export type Decided = Pick<Approval, 'decision' | 'byName' | 'at'>;

export const onDay = (moment: string, timeZone: string) => `${dayInWords(new Date(moment), timeZone, true)}, ${timeAt(new Date(moment), timeZone)}`;

export const decidedText = ({ decision, byName, at }: Decided, timeZone: string) =>
  `${byName} ${decision === 'approved' ? 'approved this audit' : 'sent this audit back'}${at ? ` on ${onDay(at, timeZone)}` : ''}.`;

const people = (n: number) => (n === 1 ? '1 person' : `${n} people`);

// What happens next, before somebody decides.
export function nextText(decision: Decision, auditor: string, recipients: number): string {
  if (decision === 'sent_back') return `Next: the audit goes back to ${auditor} with your comment, to be corrected, signed and finished again.`;
  if (recipients === 0) return `Next: the audit is finished, and ${auditor} gets an email about it. Nobody was chosen to get the report.`;
  return `Next: the report goes to ${people(recipients)} at once, and ${auditor} gets an email about it. An email cannot be taken back.`;
}

export const decideText = (decision: Decision, auditor: string, recipients: number) =>
  decision === 'sent_back' ? `Send back to ${auditor}` : recipients === 0 ? 'Approve audit' : `Approve and send to ${people(recipients)}`;

// What is still missing, for the button that does not work yet.
export function missingText({ decision, comment, signature }: Decide, signs: boolean): string {
  if (decision === 'sent_back') {
    if (!comment.trim()) return 'Write a comment first';
    return characters(comment) > maxText ? 'The comment is too long' : '';
  }
  return signs && !signature ? 'Sign to approve' : '';
}

// Only what counts for the decision goes to the server.
export const decisionOf = (decision: Decision, comment: string, signature: Signature | null): Decide =>
  decision === 'sent_back' ? { decision, comment: comment.trim() } : { decision, comment: '', ...(signature && { signature }) };

export const doneText = ({ decision, signed }: Approval, auditor: string, recipients: number) =>
  decision === 'sent_back'
    ? `Sent back to ${auditor} with your comment.`
    : `${signed ? 'Approved and signed' : 'Approved'} by you.${recipients > 0 ? ` The report is on its way to ${people(recipients)}.` : ''}`;
