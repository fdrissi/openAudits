import type { ActionChange, ActionCounts, ActionDetail, ActionEvent, ActionPhoto, ActionRow, ActionStatus, ActionStep, ActionTab, TimeAnswer } from './api/types';
import { dayAt, dayText, timeAt } from './dates';

// What the screens know about actions, for people who sign in and for somebody with a link. Nothing here needs the
// store of the phone.

const steps: Record<Exclude<ActionStep, 'given'>, { from: ActionStatus[]; to?: ActionStatus }> = {
  start: { from: ['open'], to: 'in_progress' },
  stop: { from: ['in_progress'], to: 'open' },
  comment: { from: ['open', 'in_progress', 'waiting'] },
  fixed: { from: ['open', 'in_progress'], to: 'closed' },
  approve: { from: ['waiting'], to: 'closed' },
  send_back: { from: ['waiting'], to: 'in_progress' },
  open_again: { from: ['closed'], to: 'in_progress' },
  ask_time: { from: ['open', 'in_progress'] },
  answer_time: { from: ['open', 'in_progress'] },
  change_date: { from: ['open', 'in_progress'] },
  fixer: { from: ['open', 'in_progress'] },
  new_link: { from: ['open', 'in_progress', 'waiting'] },
};

// The status that a step makes of another one, or null when it cannot be taken from there. approval is whether
// somebody has to approve a fix. Leads in internal/actions has the same, and testdata/actions the cases for both.
export function leads(step: ActionStep, from: ActionStatus, approval: boolean): ActionStatus | null {
  if (step === 'given' || !steps[step].from.includes(from)) return null;
  return step === 'fixed' && approval ? 'waiting' : (steps[step].to ?? from);
}

export const isOpen = ({ status }: Pick<ActionRow, 'status'>) => status === 'open' || status === 'in_progress';

type Due = Pick<ActionRow, 'status' | 'dueDate' | 'timeZone'>;

// How many days an action is over its due date at its site. 0 for one that is not.
export function daysLate(action: Due, now: Date): number {
  if (!isOpen(action)) return 0;
  return Math.max(0, Math.round((Date.parse(dayAt(now, action.timeZone)) - Date.parse(action.dueDate)) / 86_400_000));
}

export function isIn(tab: ActionTab, action: Due, now: Date): boolean {
  if (tab === 'all') return true;
  if (tab === 'waiting') return action.status === 'waiting';
  if (tab === 'done') return action.status === 'closed';
  return isOpen(action) && (tab === 'open' || daysLate(action, now) > 0);
}

export const tabs: { tab: Exclude<ActionTab, 'all'>; name: string }[] = [
  { tab: 'overdue', name: 'Overdue' },
  { tab: 'open', name: 'Open' },
  { tab: 'waiting', name: 'Waiting for approval' },
  { tab: 'done', name: 'Done' },
];

export const onlyOwnText = 'Offline. These are the open actions that were given to you.';

export const countIn = (counts: ActionCounts, tab: ActionTab) => (tab === 'all' ? counts.open + counts.waiting + counts.done : counts[tab]);

// What a list is narrowed down to, besides its tab. fixer is the id of a person, or the email of somebody outside.
export type Narrow = { search: string; site: string; fixer: string; priority: string };

export const everything: Narrow = { search: '', site: '', fixer: '', priority: '' };

// Whether an action on this device is in a narrowed list. The server decides about its own with the same rules.
// siteName is the name of the chosen site.
export function fits({ search, site, fixer, priority }: Narrow, siteName: string | undefined, action: ActionDetail): boolean {
  const { question, text, fixerName, fixerUserId, fixerEmail, priorityName } = action;
  const words = search.trim().toLowerCase();
  return (
    (!site || action.siteName === siteName) &&
    (!fixer || fixer === (fixerUserId || fixerEmail)) &&
    (!priority || priority === priorityName) &&
    [question, text, action.siteName, fixerName, fixerEmail].some((one) => one.toLowerCase().includes(words))
  );
}

// A change as it waits on the phone.
export type Change = ActionChange & { id: string };

// The action as it will be once the server has a change. photos are the ones that came with it.
export function applied(action: ActionDetail, change: Change, photos: ActionPhoto[] = []): ActionDetail {
  const status = leads(change.step, action.status, action.needsApproval) ?? action.status;
  const { id, step: what, text, date, answer, at } = change;
  const event: ActionEvent = { id, what, status, text, date, ...(answer && { answer }), who: '', mine: true, at, phoneAt: '' };
  const next: ActionDetail = { ...action, rev: change.rev + 1, status, events: [...action.events, event], fix: [...action.fix, ...photos] };
  const today = dayAt(new Date(at), action.timeZone);
  const answered = { request: null, askedDate: '' };
  switch (what) {
    case 'fixed':
      return { ...next, ...answered, fixedOn: date, closedOn: status === 'closed' ? today : '' };
    case 'approve':
      return { ...next, closedOn: today };
    case 'send_back':
    case 'open_again':
      return { ...next, fixedOn: '', closedOn: '' };
    case 'ask_time':
      return { ...next, request: { date, reason: text, mine: true, who: '' }, askedDate: date };
    case 'answer_time': {
      const due = answer === 'no' ? action.dueDate : answer === 'yes' ? action.askedDate : date;
      return { ...next, ...answered, dueDate: due, events: [...action.events, { ...event, date: due }] };
    }
    case 'change_date':
      return { ...next, ...answered, dueDate: date };
    case 'fixer':
      return { ...next, ...answered, fixerName: text, fixerUserId: change.fixerUserId ?? '', fixerEmail: change.fixerEmail ?? '' };
    default:
      return next;
  }
}

type Pending = { before: ActionRow; now: ActionRow };
type Listed = { counts: ActionCounts; rows: ActionRow[] };

// A list from the server with what waits on this phone worked in: an action that is approved here is already done.
export function withPending({ counts, rows }: Listed, pending: Pending[], tab: ActionTab, now: Date): Listed {
  if (pending.length === 0) return { counts, rows };
  const ahead = new Set(pending.map(({ now: { id } }) => id));
  const count = (tab: keyof ActionCounts) => pending.reduce((sum, p) => sum + Number(isIn(tab, p.now, now)) - Number(isIn(tab, p.before, now)), counts[tab]);
  const here = pending.map((p) => p.now).filter((row) => isIn(tab, row, now));
  const there = rows.filter(({ id }) => !ahead.has(id));
  const counted = { overdue: count('overdue'), open: count('open'), waiting: count('waiting'), done: count('done') };
  if (tab === 'all') {
    // Nothing leaves this one, so that everything stays at its place.
    const listed = new Set(rows.map(({ id }) => id));
    return { counts: counted, rows: [...here.filter(({ id }) => !listed.has(id)), ...rows.map((row) => here.find(({ id }) => id === row.id) ?? row)] };
  }
  // The last ones done come first, and nothing is later than what is done here.
  return { counts: counted, rows: tab === 'done' ? [...here, ...there] : [...there, ...here].sort(dueFirst) };
}

export function countsOf(rows: Due[], now: Date): ActionCounts {
  const count = (tab: keyof ActionCounts) => rows.filter((row) => isIn(tab, row, now)).length;
  return { overdue: count('overdue'), open: count('open'), waiting: count('waiting'), done: count('done') };
}

const compare = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);

// The same order as the server's. What is done comes after everything else.
export const dueFirst = (a: ActionRow, b: ActionRow) =>
  Number(a.status === 'closed') - Number(b.status === 'closed') || compare(a.dueDate, b.dueDate) || compare(a.id, b.id);

// What somebody writes about their work on an action. It can be sent once it says enough.
export type Draft = { status: 'open' | 'in_progress' | 'closed' | ''; text: string; date: string };

export const noDraft: Draft = { status: '', text: '', date: '' };

export const isEmpty = ({ status, text, date }: Draft) => status === '' && text === '' && date === '';

// What is in the form of a link. The photos in it are on the server already. tried is what was sent last: the id of
// the change, and the draft as it was then. sent says that nothing came into the form after it got through.
export type Work = { draft: Draft; photos: string[]; tried?: { id: string; draft: Draft }; sent: boolean };

export const noWork: Work = { draft: noDraft, photos: [], sent: false };

// What stays in the form when the server has this action. A step can be in it whose answer was lost on the way.
// answered is the id of the change that this action is the answer to, if it is one.
export function leftOf(work: Work, { events, fix }: Pick<ActionDetail, 'events' | 'fix'>, answered = ''): Work {
  const { draft, tried } = work;
  const photos = work.photos.filter((photo) => !fix.some(({ id }) => id === photo));
  if (!tried || (tried.id !== answered && !events.some(({ id }) => id === tried.id))) return { ...work, photos };
  const same = draft.text === tried.draft.text && draft.status === tried.draft.status && draft.date === tried.draft.date;
  return { draft: same ? noDraft : draft, photos, sent: same && photos.length === 0 };
}

// Without another choice an action stays what it is.
export const chosen = ({ status }: Draft, action: Pick<ActionRow, 'status'>) => status || (action.status === 'in_progress' ? 'in_progress' : 'open');

export function stepOf(draft: Draft, action: Pick<ActionRow, 'status'>): 'fixed' | 'start' | 'stop' | 'comment' {
  const status = chosen(draft, action);
  if (status === 'closed') return 'fixed';
  if (status === action.status) return 'comment';
  return status === 'open' ? 'stop' : 'start';
}

// What the button says while something is missing, or nothing. today is the day at the site.
export function draftProblem(draft: Draft, action: Pick<ActionRow, 'status'>, photos: number, today: string): string {
  if (!draft.text.trim()) return 'Write a comment first';
  if (chosen(draft, action) !== 'closed') return '';
  if (!draft.date || draft.date > today) return 'Check the date';
  return photos === 0 ? 'Add a photo of the fix' : '';
}

// The work of changes that did not get through, put before what is in the form now, so that nothing is typed twice.
export function usedAgain(draft: Draft, refused: Pick<ActionChange, 'step' | 'text' | 'date'>[]): Draft {
  const fixed = refused.findLast(({ step }) => step === 'fixed');
  return {
    status: draft.status || (fixed ? 'closed' : refused.at(-1)?.step === 'start' ? 'in_progress' : ''),
    text: [...refused.map(({ text }) => text), draft.text].filter((text) => text.trim()).join('\n\n'),
    date: draft.date || fixed?.date || '',
  };
}

// Whether the text and the photos of a change can go into the form again.
export const isWork = (step: ActionStep) => step === 'start' || step === 'stop' || step === 'comment' || step === 'fixed';

// A day at the site, with the year when it is not this one.
export function siteDay(day: string, timeZone: string, now: Date): string {
  return dayText(day, !day.startsWith(dayAt(now, timeZone).slice(0, 4)));
}

export type Standing = { look: 'pass' | 'late' | 'open' | 'due'; text: string };

// How an action stands, in the few words of a list.
export function standing(action: ActionRow, now: Date): Standing {
  const { status, dueDate, fixedOn, closedOn, needsApproval, timeZone } = action;
  const day = (of: string) => siteDay(of, timeZone, now);
  if (status === 'closed') return { look: 'pass', text: `${needsApproval ? 'Approved' : 'Closed'} ${day(closedOn)}` };
  if (status === 'waiting') return { look: 'open', text: `Fixed ${day(fixedOn)}` };
  const late = daysLate(action, now);
  if (late > 0) return { look: 'late', text: `${late} ${late === 1 ? 'day' : 'days'} late` };
  return { look: 'due', text: `Due ${day(dueDate)}` };
}

export const statusName: Record<ActionStatus, string> = { open: 'Open', in_progress: 'In progress', waiting: 'Waiting for approval', closed: 'Closed' };

// One line of the history: what happened. Who did it and when stand beside it.
export function eventText({ what, text, date, answer }: Pick<ActionEvent, 'what' | 'text' | 'date'> & { answer?: TimeAnswer }, timeZone: string, now: Date): string {
  const day = date && siteDay(date, timeZone, now);
  switch (what) {
    case 'given':
      return 'Action given';
    case 'start':
      return 'In progress';
    case 'stop':
      return 'Open, no longer in progress';
    case 'comment':
      return 'Comment';
    case 'fixed':
      return `Fixed on ${day}`;
    case 'approve':
      return 'Approved';
    case 'send_back':
      return 'Sent back';
    case 'open_again':
      return 'Opened again';
    case 'ask_time':
      return `Asked for more time, until ${day}`;
    case 'answer_time':
      return answer === 'no' ? `No more time, still due ${day}` : `More time given, due ${day}`;
    case 'change_date':
      return `Due date changed to ${day}`;
    case 'fixer':
      return text ? `Given to ${text}` : 'Given to somebody else';
    case 'new_link':
      return 'New link sent';
  }
}

// When it happened, by the clock of the device it was done on when that one was offline.
export function eventTime({ at, phoneAt }: Pick<ActionEvent, 'at' | 'phoneAt'>, timeZone: string, now: Date): string {
  const words = (time: string) => `${siteDay(dayAt(new Date(time), timeZone), timeZone, now)}, ${timeAt(new Date(time), timeZone)}`;
  return phoneAt ? `${words(phoneAt)}, arrived ${words(at)}` : words(at);
}
