import type { AuditReport, SaveSend } from './api/types';
import { scoreText } from './wording';

// The rules of one send. internal/validation/send.go holds the same ones, and the cases in testdata keep the
// two equal.
const maxRecipients = 50;
const maxSubject = 200;
const maxMessage = 5000;

const part = "[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+";
const label = '[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?';
const address = new RegExp(`^${part}(?:\\.${part})*@(?:${label}\\.)+${label}$`);

export function validAddress(email: string): boolean {
  return email.length <= 254 && email.indexOf('@') <= 64 && address.test(email);
}

// The emails that were typed in one field.
export const emailsIn = (text: string) => text.split(/[\s,;]+/).filter(Boolean);

export type SendProblems = Partial<Record<keyof SaveSend, string>>;

export function sendProblems({ recipients, subject, message }: SaveSend): SendProblems {
  const problems: SendProblems = {};
  const who = recipients.length === 0 ? 'Choose who gets it.' : recipientProblem(recipients);
  if (who) problems.recipients = who;
  const about = subjectProblem(subject);
  if (about) problems.subject = about;
  const text = messageProblem(message);
  if (text) problems.message = text;
  return problems;
}

export function recipientProblem(recipients: { email: string }[]): string {
  const seen = new Set<string>();
  for (const { email } of recipients) {
    if (!validAddress(email)) return 'Type a full email, like name@example.com.';
    if (seen.has(email.toLowerCase())) return 'That email is already in the list.';
    seen.add(email.toLowerCase());
  }
  return recipients.length > maxRecipients ? `Send it to ${maxRecipients} people at most.` : '';
}

export function subjectProblem(subject: string): string {
  if (/^[ \t\r\n]*$/.test(subject)) return 'Write a subject.';
  return [...subject].length > maxSubject ? `Use ${maxSubject} characters or fewer.` : '';
}

export function messageProblem(message: string): string {
  return [...message].length > maxMessage ? 'Use 5,000 characters or fewer.' : '';
}

export type Filling = { checklist: string; site: string; date: string; score: number | null; person: string };

export const fillingOf = ({ checklistName, site, date, outcome, auditor }: AuditReport): Filling => ({
  checklist: checklistName,
  site: site.name,
  date,
  score: outcome.score,
  person: auditor.name,
});

const longDay = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' });

// Puts the values in the place of the words in square brackets, once: a site that is called "[person]" keeps
// its name.
export function fill(text: string, values: Filling): string {
  return text.replace(/\[(checklist|site|date|score|person)\]/g, (_, name: keyof Filling) => {
    if (name === 'score') return scoreText(values);
    if (name === 'date') return longDay.format(new Date(`${values.date}T12:00:00Z`));
    return values[name];
  });
}
