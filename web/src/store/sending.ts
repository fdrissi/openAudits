import { ask, read } from '../api/client';
import type { ActionChange, ActionDetail, ActionDetails, AnswerChange, AuditDetails, AuditField, AuditFile, AuditReport, AuditSaved, FileDetails, Finish, NewSite, SaveSeen, SaveSend, Send, Settings } from '../api/types';
import { isOffline, onConnection, setConnection } from '../connection';
import { answersOf, score } from '../scoring';
import { follow, takeOther } from './approval';
import { type LocalAudit, type LocalFile, type Store } from './db';
import { keepGiven } from './keepGiven';
import { Sender, type Item, type Outbox, type Request } from './outbox';
import { prepareAll, prepared } from './preparing';

export function item(kind: Item['kind'], auditId: string, id: string, rev: number, after = ''): Item {
  // Only what is typed or tapped needs a rest. The other things are done in one go.
  const at = kind === 'answer' ? Date.now() : 0;
  return { key: `${kind}:${auditId}:${id}`, kind, auditId, id, rev, after, at, problem: null };
}

export function siteItem(id: string): Item {
  return item('site', '', id, 1);
}

export function auditItem(audit: LocalAudit): Item {
  return item('audit', audit.id, audit.id, audit.rev, siteItem(audit.site.id).key);
}

// What is known about a file goes before its bytes.
export function fileItems({ auditId, id, rev }: LocalFile): Item[] {
  return [item('file', auditId, id, rev), item('content', auditId, id, 1)];
}

export const settingsKey = item('settings', '', '', 1).key;

const valuesOf = (fields?: AuditField[]) => fields?.map(({ id, version, value }) => ({ id, version, value }));

function outboxOf(db: Store): Outbox {
  async function requestOf({ kind, auditId, id }: Item): Promise<Request | null> {
    if (kind === 'remove') return { method: 'DELETE', path: `/api/audits/${auditId}` };
    if (kind === 'unfile') return { method: 'DELETE', path: `/api/files/${id}` };
    if (kind === 'settings') {
      const last = await db.bootstrap.get('last');
      if (!last) return null;
      const { firstName, lastName, timeZone, signature, photoQuality } = last.me;
      return { method: 'PUT', path: '/api/me', body: { firstName, lastName, timeZone, signature, photoQuality } satisfies Settings };
    }
    if (kind === 'file') {
      const file = await db.files.get(id);
      if (!file) return null;
      const { id: _, type: __, ready: ___, ...details } = file;
      // Here a photo of a fix is kept with its action. For the server it has no audit.
      if (file.actionId) details.auditId = '';
      return { method: 'PUT', path: `/api/files/${id}`, body: details satisfies FileDetails };
    }
    if (kind === 'content') {
      const [file, blob] = [await db.files.get(id), await db.blobs.get(id)];
      return file && blob ? { method: 'PUT', path: `/api/files/${id}/content`, bytes: blob.bytes, sha256: file.sha256 } : null;
    }
    if (kind === 'site') {
      const site = await db.sites.get(id);
      return site ? { method: 'PUT', path: `/api/sites/${id}`, body: { name: site.name, code: site.code, address: site.address } satisfies NewSite } : null;
    }
    if (kind === 'seen') {
      const seen = await db.seen.get(id);
      if (!seen) return null;
      const { readAt, confirmedAt } = seen;
      return { method: 'PUT', path: `/api/messages/${id.replace('/', '/days/')}`, body: { readAt, confirmedAt, sentAt: new Date().toISOString() } satisfies SaveSeen };
    }
    if (kind === 'action') {
      const action = await db.actions.get(id);
      if (!action) return null;
      const { id: _, fixerName: __, priorityName: ___, ...details } = action;
      return { method: 'PUT', path: `/api/actions/${id}`, body: details satisfies ActionDetails };
    }
    if (kind === 'answer') {
      const answer = await db.answers.get([auditId, id]);
      if (!answer) return null;
      const { value, comment, rev } = answer;
      return { method: 'PUT', path: `/api/audits/${auditId}/answers/${id}`, body: { value, comment, rev } satisfies AnswerChange };
    }
    if (kind === 'send') {
      const send = await db.sends.get(id);
      if (!send) return null;
      const recipients = send.recipients.map(({ kind, email }) => ({ kind, email }));
      return { method: 'PUT', path: `/api/audits/${auditId}/sends/${id}`, body: { recipients, subject: send.subject, message: send.message } satisfies SaveSend };
    }
    if (kind === 'change') {
      const change = await db.changes.get(id);
      if (!change) return null;
      const { id: _, actionId: __, ...details } = change;
      return { method: 'PUT', path: `/api/actions/${auditId}/changes/${id}`, body: details satisfies ActionChange };
    }
    const audit = await db.audits.get(auditId);
    if (!audit) return null;
    if (kind === 'audit') {
      const { checklistVersionId, site, auditor, date, startedAt, occurrenceId, rev, fields } = audit;
      // The server sees from sentAt how wrong the clock of this phone is.
      const details: AuditDetails = { checklistVersionId, siteId: site.id, auditorId: auditor.id, date, startedAt, occurrenceId, sentAt: new Date().toISOString(), rev, fields: valuesOf(fields) };
      return { method: 'PUT', path: `/api/audits/${auditId}`, body: details };
    }
    const { summary, signature, finishedAt, fields } = audit;
    if (!signature || !finishedAt) return null;
    const answers = await db.answers.where({ auditId }).toArray();
    const actions = await db.actions.where({ auditId }).toArray();
    const files = await db.files.where({ auditId }).toArray();
    const outcome = score(audit.content, answersOf(answers));
    const finish: Finish = {
      answers: Object.fromEntries(answers.map((a) => [a.questionId, a.rev])),
      actions: Object.fromEntries(actions.map((a) => [a.id, a.rev])),
      files: Object.fromEntries(files.map(({ id, rev, sha256 }) => [id, { rev, sha256 }])),
      summary,
      signature,
      finishedAt,
      score: outcome.score,
      result: outcome.result,
      round: audit.approval?.round,
      fields: valuesOf(fields),
    };
    return { method: 'PUT', path: `/api/audits/${auditId}/finish`, body: finish };
  }

  return {
    items: () => db.outbox.toArray(),

    async load(key) {
      const next = await db.outbox.get(key);
      // Only its final size and content can be sent.
      if (next?.kind === 'file' || next?.kind === 'content') await prepared(db, next.id);
      return db.transaction('rw', [db.outbox, db.sites, db.audits, db.answers, db.actions, db.files, db.blobs, db.bootstrap, db.sends, db.changes, db.seen], async () => {
        const waiting = await db.outbox.get(key);
        if (!waiting) return null;
        const request = await requestOf(waiting);
        if (request) return { item: waiting, request };
        await db.outbox.delete(key);
        return null;
      });
    },

    sent: (sent, answer) =>
      db.transaction('rw', [db.outbox, db.audits, db.answers, db.actions, db.places, db.reports, db.files, db.blobs, db.thumbs, db.sends, db.given, db.changes], async () => {
        if (sent.kind === 'finish') {
          // The server has it now, so it is finished whatever happened here in the meantime.
          const report = answer as AuditReport;
          await db.reports.put(report);
          const { status, finishedAt, plan, approval } = report;
          await db.audits.update(sent.auditId, { status: 'finished', finishedAt, sent: true, plan, approval, changedAt: undefined });
          // It can wait for somebody, or have been sent back by now.
          await follow(db, sent.auditId, status, approval);
          // An email with the report is not part of the audit: it goes now.
          await db.outbox.where({ auditId: sent.auditId }).and(({ kind }) => kind !== 'send').delete();
          // The full photos are on the server. The small ones stay for as long as the audit does: see cleanUp.
          await db.blobs.where({ auditId: sent.auditId }).delete();
          return;
        }
        if (sent.kind === 'audit') {
          const { plan, fields } = answer as AuditSaved;
          const refused = new Map(fields?.map(({ id, refused }) => [id, refused]));
          const own = (await db.audits.get(sent.auditId))?.fields;
          await db.audits.update(sent.auditId, { plan, fields: own?.map((field) => ({ ...field, refused: refused.get(field.id) })) });
        }
        if (answer) await takeOther(db, sent, answer as AnswerChange);
        if (sent.kind === 'content') {
          // The server knows the size of a photo that this browser could not open.
          const { type, width, height } = answer as AuditFile;
          await db.files.update(sent.id, { type, width, height });
        }
        if (sent.kind === 'send') await db.sends.put(answer as Send);
        if (sent.kind === 'change') {
          await keepGiven(db, answer as ActionDetail);
          const photos = (await db.changes.get(sent.id))?.photos ?? [];
          await db.changes.delete(sent.id);
          // The small copies stay for as long as the action does.
          await db.files.bulkDelete(photos);
          await db.blobs.bulkDelete(photos);
        }
        const waiting = await db.outbox.get(sent.key);
        if (waiting?.rev === sent.rev) await db.outbox.delete(sent.key);
      }),

    refused: (refused, problem, now) =>
      db.transaction('rw', [db.outbox, db.given, db.changes], async () => {
        const waiting = await db.outbox.get(refused.key);
        if (waiting?.rev === refused.rev) await db.outbox.put({ ...waiting, problem });
        if (now) await keepGiven(db, now);
        // A change cannot go without its photos, and the ones after it began where it ended.
        const changes = await db.changes.where({ actionId: refused.auditId }).toArray();
        const first = changes.find(({ id, photos }) => id === refused.id || photos.includes(refused.id));
        for (const { id, rev } of changes) {
          if (first && rev >= first.rev) await db.outbox.update(item('change', refused.auditId, id, 1).key, { problem: id === first.id ? problem : 'What you did before it did not get through.' });
        }
      }),

    sendAgain: (auditId, missing) =>
      db.transaction('rw', [db.outbox, db.audits, db.answers, db.actions, db.files], async () => {
        const audit = await db.audits.get(auditId);
        if (audit && missing.audit) await db.outbox.put(auditItem(audit));
        // Without the audit, nothing of it is there.
        const all = missing.audit;
        for (const { questionId, rev } of await db.answers.where({ auditId }).toArray()) {
          if (all || missing.answers.includes(questionId)) await db.outbox.put({ ...item('answer', auditId, questionId, rev), at: 0 });
        }
        for (const { id, rev } of await db.actions.where({ auditId }).toArray()) {
          if (all || missing.actions.includes(id)) await db.outbox.put(item('action', auditId, id, rev));
        }
        for (const file of await db.files.where({ auditId }).toArray()) {
          if (all || missing.files.includes(file.id)) await db.outbox.bulkPut(fileItems(file));
        }
      }),
  };
}

let sender: Sender | null = null;

export function startSending(userId: string, db: Store): void {
  sender?.stop();
  sender = new Sender({
    outbox: outboxOf(db),
    send: async ({ method, path, body, bytes, sha256 }) => {
      const response = await ask(method, path, { body, ...(bytes && { bytes, headers: { 'X-Content-Sha256': sha256! } }) });
      return response.status === 204 ? null : read(response);
    },
    onSignedOut: () => setConnection({ signedOut: true }),
    lock: `audit-send-${userId}`,
  });
  sender.wake();
  // Those that the app was closed on. What goes wrong here the sender meets too, and tells of it.
  prepareAll(db).catch(() => {});
}

export function stopSending(): void {
  sender?.stop();
  sender = null;
}

export const sendSoon = () => sender?.kick();
export const sendNow = () => sender?.wake();

// Good moments to try again. A phone sends nothing while the app is not in front.
export function sendAtGoodMoments(): void {
  addEventListener('online', sendNow);
  addEventListener('focus', sendNow);
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) sendNow();
  });
  // The server answered again, to whatever it was.
  let was = false;
  onConnection(() => {
    if (was && !isOffline()) sendNow();
    was = isOffline();
  });
  addEventListener('offline', () => setConnection({ offline: true }));
}
