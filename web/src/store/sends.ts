import { ApiError, request } from '../api/client';
import type { Me, SaveSend, Send, SendList } from '../api/types';
import { newId } from '../ids';
import { leftOver } from '../recipients';
import { change, store } from './db';
import { item, sendSoon } from './sending';

// The emails with a report. Each is written here and put in the outbox in one go, and is never changed after that:
// sending again is another one.
export async function sendReport(auditId: string, me: Me, send: SaveSend): Promise<boolean> {
  const db = store();
  const saved = await change([db.sends, db.outbox], () => put(auditId, me, send));
  sendSoon();
  return saved;
}

// Another email, only for those that this one did not reach. Tapped twice it is still one.
export async function sendAgain({ id, auditId, subject, message }: Send, me: Me): Promise<void> {
  const db = store();
  await change([db.sends, db.outbox], async () => {
    const all = await sendsOf(auditId);
    const recipients = leftOver(all.find((send) => send.id === id)!, all);
    if (recipients.length > 0) await put(auditId, me, { recipients, subject, message });
  });
  sendSoon();
}

async function put(auditId: string, me: Me, { recipients, subject, message }: SaveSend): Promise<void> {
  const db = store();
  const send: Send = {
    id: newId(),
    auditId,
    by: `${me.firstName} ${me.lastName}`.trim(),
    subject,
    message,
    status: 'waiting',
    reason: '',
    createdAt: new Date().toISOString(),
    sentAt: null,
    nextAt: null,
    recipients: recipients.map(({ kind, email }) => ({ kind, email, status: 'waiting', reason: '' })),
  };
  await db.sends.add(send);
  await db.outbox.put(item('send', auditId, send.id, 1));
}

// queued is one that the server does not have yet, with why it was refused.
export type ShownSend = Send & { queued: boolean; problem: string | null };

// The emails of an audit, the newest first. Those that wait here are newer than all that the server has, whatever the
// clock of the phone says.
export async function sendsOf(auditId: string): Promise<ShownSend[]> {
  const db = store();
  const [sends, items] = await db.transaction('r', db.sends, db.outbox, () =>
    Promise.all([db.sends.where({ auditId }).toArray(), db.outbox.where({ auditId }).toArray()]),
  );
  return sends
    .map((send) => {
      const waiting = items.find(({ kind, id }) => kind === 'send' && id === send.id);
      return { ...send, queued: waiting !== undefined, problem: waiting?.problem ?? null };
    })
    .sort((a, b) => Number(b.queued) - Number(a.queued) || (a.createdAt < b.createdAt ? 1 : -1));
}

// Whether the server still has to hear that the audit is finished. It can send emails of its own then.
export const finishing = async (auditId: string): Promise<boolean> =>
  (await store().outbox.where({ auditId }).and(({ kind }) => kind === 'finish').count()) > 0;

// Asks the server how they went. With no signal the last answer stays.
export async function refreshSends(auditId: string): Promise<void> {
  const db = store();
  try {
    const { sends } = await request<SendList>('GET', `/api/audits/${auditId}/sends`);
    await db.transaction('rw', db.sends, db.outbox, async () => {
      const queued = await queuedOf(auditId);
      await db.sends.bulkPut(sends.filter(({ id }) => !queued.has(id)));
    });
  } catch (error) {
    if (!(error instanceof ApiError)) throw error;
  }
}

// One that the server refused and that nobody wants any more.
export async function dropSend(auditId: string, id: string): Promise<void> {
  const db = store();
  await db.transaction('rw', db.sends, db.outbox, async () => {
    await db.sends.delete(id);
    await db.outbox.delete(item('send', auditId, id, 1).key);
  });
}

// Takes the emails of an audit that the server has off the phone, as part of a larger change, which holds sends and
// outbox.
export async function dropSends(auditId: string): Promise<void> {
  const db = store();
  const queued = await queuedOf(auditId);
  await db.sends.where({ auditId }).and(({ id }) => !queued.has(id)).delete();
}

async function queuedOf(auditId: string): Promise<Set<string>> {
  const items = await store().outbox.where({ auditId }).toArray();
  return new Set(items.filter(({ kind }) => kind === 'send').map(({ id }) => id));
}
