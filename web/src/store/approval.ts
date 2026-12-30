import type { Table } from 'dexie';
import type { Approval, AuditStatus, OwnApproval } from '../api/types';
import { answersOf, shown } from '../scoring';
import { dropAudit, type LocalAudit, type Store } from './db';
import type { Item } from './outbox';

// What approving means for an audit on this phone. Each of these is part of a larger change.

export const isOpen = ({ status }: Pick<LocalAudit, 'status'>) => status === 'in_progress' || status === 'sent_back';

export const openStatus = ({ approval }: LocalAudit): AuditStatus => (approval ? 'sent_back' : 'in_progress');

// Takes over what the server says about an audit that it has. One that was sent back opens again, as it was finished
// here. One that was finished again on another phone is no longer the same as here, so it goes.
export async function follow(db: Store, id: string, status: AuditStatus, approval: Approval | undefined): Promise<void> {
  const here = await db.audits.get(id);
  if (!here?.sent) return;
  const [known, now] = [here.approval?.round ?? 0, approval?.round ?? 0];
  if (now < known) return; // from before it was finished again
  if (now > known && known > 0) return dropAudit(db, id);
  if (status !== 'sent_back') {
    await db.audits.update(id, { status, approval });
    return;
  }
  const asked = shown(here.content, answersOf(await db.answers.where({ auditId: id }).toArray()));
  await db.actions.where({ auditId: id }).modify((action) => {
    if (asked.has(action.questionId)) action.given = true;
  });
  await db.audits.update(id, { status, approval, sent: false, finishedAt: null, signature: null, signatureOffered: false });
}

// The audits on this phone that somebody has to approve or that were sent back, and how often each was finished. One
// with something on its way to the server is not among them.
export async function settled(db: Store): Promise<Map<string, number>> {
  const busy = new Set((await db.outbox.toArray()).map(({ auditId }) => auditId));
  const audits = await db.audits.where('status').anyOf('waiting', 'sent_back').toArray();
  return new Map(audits.filter(({ id, status, sent }) => !busy.has(id) && (sent || status === 'sent_back')).map(({ id, approval }) => [id, approval?.round ?? 0]));
}

// Whether any audit on this phone has to do with that. Mostly none has, and then nothing waits for the change below.
export async function concerns(db: Store, approvals: OwnApproval[], before: Map<string, number>): Promise<boolean> {
  return before.size > 0 || (await db.audits.bulkGet(approvals.map(({ id }) => id))).some((audit) => audit?.approval);
}

// Takes over the list of the server, which has every audit of this person that waits or was sent back. before is what
// was settled when the server was asked: what happened here since then it cannot know.
export async function followAll(db: Store, approvals: OwnApproval[], before: Map<string, number>): Promise<void> {
  const now = await settled(db);
  for (const { id, status, round, byName, comment } of approvals) {
    const known = (await db.audits.get(id))?.approval;
    if (known) await follow(db, id, status, status === 'sent_back' ? { round, decision: status, byName, comment } : { ...known, round });
  }
  const rounds = new Map(approvals.map(({ id, round }) => [id, round]));
  for (const [id, round] of before) {
    const theirs = rounds.get(id);
    if (now.get(id) !== round || (theirs !== undefined && theirs <= round)) continue;
    // Decided, or finished again on another phone.
    if ((await db.audits.get(id))?.status === 'waiting') await db.audits.update(id, { status: 'finished' });
    else await dropAudit(db, id);
  }
}

// Opens an audit that was finished here again. That may change what the report says, so an email with it is asked for
// again when it is finished.
export async function reopen(db: Store, audit: LocalAudit): Promise<void> {
  const auditId = audit.id;
  await db.audits.update(auditId, { status: openStatus(audit), finishedAt: null });
  await db.outbox
    .where({ auditId })
    .and(({ kind }) => kind === 'finish' || kind === 'send')
    .delete();
  await db.sends.where({ auditId }).delete();
}

// What of an answer, an action or a file can differ when two phones changed it at the same time.
const parts: Partial<Record<Item['kind'], string[]>> = { answer: ['value', 'comment'], action: ['text', 'fixerUserId', 'fixerEmail', 'dueDate'], file: ['marks'] };

type Row = object & { rev: number };

export function isOther(kind: Item['kind'], mine: Row, theirs: Row): boolean {
  const text = (row: Row, part: string) => {
    const written = JSON.stringify((row as Record<string, unknown>)[part] ?? '');
    return part === 'fixerEmail' ? written.toLowerCase() : written;
  };
  return theirs.rev > mine.rev || (theirs.rev === mine.rev && parts[kind]!.some((part) => text(mine, part) !== text(theirs, part)));
}

// Takes what the server kept when that is not what this phone sent, because another phone was first. Nobody has signed
// that here.
export async function takeOther(db: Store, { kind, auditId, id }: Item, theirs: Row): Promise<void> {
  const audit = await db.audits.get(auditId);
  if (!parts[kind] || !audit?.approval || audit.sent) return;
  const table = (kind === 'answer' ? db.answers : kind === 'action' ? db.actions : db.files) as Table<Row, unknown>;
  const mine = await table.get(kind === 'answer' ? [auditId, id] : id);
  if (!mine || !isOther(kind, mine, theirs)) return;
  await table.put({ ...mine, ...theirs });
  if (audit.status === 'finished') await reopen(db, audit);
  await db.audits.update(auditId, unsigned());
}

// For an audit in which something changed that nobody here has seen.
export const unsigned = () => ({ changedAt: new Date().toISOString(), signature: null, signatureOffered: false });
