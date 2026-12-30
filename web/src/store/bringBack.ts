import type { Table } from 'dexie';
import { request } from '../api/client';
import type { AuditSentBack } from '../api/types';
import { isOther, unsigned } from './approval';
import { change, store, type LocalAudit } from './db';
import { item } from './sending';

// Brings an audit that was sent back to this phone, with everything in it. What was changed here and is not sent yet
// stays, by the rule of the server: the higher rev wins, and of two with the same one, the one that the server has.
export async function bringBack(auditId: string): Promise<void> {
  const db = store();
  const rowsHere = async () => {
    const [answers, actions, files, items] = await Promise.all(([db.answers, db.actions, db.files, db.outbox] as Table[]).map((table) => table.where({ auditId }).toArray()));
    const ids: string[] = [...answers!.map(({ questionId }) => questionId), ...[...actions!, ...files!].map(({ id }) => id)];
    return { ids: new Set(ids), waits: new Set<string>(items!.map(({ id }) => id)) };
  };
  const tables = [db.audits, db.answers, db.actions, db.files, db.blobs, db.thumbs, db.outbox, db.bootstrap];
  const before = await db.transaction('r', tables, rowsHere);
  const { answers, actions, files, ...found } = await request<AuditSentBack>('GET', `/api/audits/${auditId}/sent-back`);

  await change(tables, async () => {
    const here = await db.audits.get(auditId);
    const again = found.approval!.round - (here?.approval?.round ?? 0);
    // Finished again here in the meantime.
    if (here && (here.status !== 'sent_back' || again < 0)) return;
    const now = await rowsHere();
    let changed = again > 0;

    async function merge<T extends { rev: number; given?: boolean }>(kind: 'answer' | 'action' | 'file', table: Table, theirs: T[], idOf: (row: T) => string): Promise<void> {
      const mine = new Map(((await table.where({ auditId }).toArray()) as T[]).map((row) => [idOf(row), row]));
      for (const row of theirs) {
        const id = idOf(row);
        const own = mine.get(id);
        mine.delete(id);
        // Taken away here, which the server does not know yet or did not when it was asked.
        if (!own && (before.ids.has(id) || now.waits.has(id))) continue;
        if (own && own.rev > row.rev) continue;
        // An action that was given changes by itself, and is not part of what is signed.
        if (!row.given && (!own || isOther(kind, own, row))) changed = true;
        await table.put(row);
        await db.outbox.bulkDelete([item(kind, auditId, id, 0).key, item('content', auditId, id, 0).key]);
      }
      // What the server had and has no longer. What it never had still waits to be sent.
      for (const id of mine.keys()) {
        if (!before.ids.has(id) || before.waits.has(id) || now.waits.has(id)) continue;
        await table.delete(kind === 'answer' ? [auditId, id] : id);
        await Promise.all([db.blobs.delete(id), db.thumbs.delete(id)]);
        changed = true;
      }
    }
    await merge('answer', db.answers, answers.map((one) => ({ ...one, auditId })), ({ questionId }) => questionId);
    await merge('action', db.actions, actions, ({ id }) => id);
    await merge('file', db.files, files.map((one) => ({ ...one, auditId, ready: true })), ({ id }) => id);

    const { company: _, outcome: __, ...report } = found;
    const inList = new Set((await db.bootstrap.get('last'))?.extraFields?.flatMap(({ id, inList }) => (inList ? id : [])));
    const fields = report.fields?.map((field) => ({ ...field, inList: inList.has(field.id) }));
    const audit: LocalAudit = { ...report, fields, status: 'sent_back', signature: null, finishedAt: null, sent: false };
    if (!here) await db.audits.add(audit);
    else await db.audits.put({ ...here, ...audit, ...(again === 0 && { summary: here.summary, fields: here.fields }), ...(changed ? unsigned() : { signature: here.signature }) });
  });
}
