import type { Table } from 'dexie';
import type { ActionDetails, AnswerChange, AuditAction, AuditReport, AuditRow, Checklist, Company, NewSite, Person, ReportDesign, Signature, Site } from '../api/types';
import { newId } from '../ids';
import { answersOf, score, shown } from '../scoring';
import { changed, questionOf, usualAnswers } from '../usual';
import { isOpen, reopen } from './approval';
import { change, dropAudit, noAnswer, store, type LocalAnswer, type LocalAudit, type LocalField, type LocalFile, type Store } from './db';
import { pastKeeping } from './keeping';
import { dropSends } from './sends';
import { auditItem, fileItems, item, sendNow, sendSoon, siteItem } from './sending';

// Every change to an audit. Each one is written to the phone and put in the outbox in one go, so that there is
// never a change that would not be sent. When the phone is full they change nothing: see change in db.ts.

export type FullAudit = { audit: LocalAudit; answers: LocalAnswer[]; actions: AuditAction[]; files: LocalFile[] };

export async function addSite(site: NewSite, timeZone: string): Promise<Site | null> {
  const db = store();
  const added: Site = { id: newId(), ...site, postcode: '', latitude: null, longitude: null, timeZone };
  const saved = await change([db.sites, db.outbox], async () => {
    await db.sites.add(added);
    await db.outbox.put(siteItem(added.id));
  });
  sendSoon();
  return saved ? added : null;
}

type Made = { id: string };
const made = { site: (): Table<Made, string> => store().sites, seen: (): Table<Made, string> => store().seen };

async function notWaiting(kind: keyof typeof made): Promise<Made[]> {
  const waiting = new Set((await store().outbox.filter((item) => item.kind === kind).toArray()).map(({ id }) => id));
  return (await made[kind]().toArray()).filter(({ id }) => !waiting.has(id));
}

// What was made on this phone and the server has, as it is now: sites, and messages that were read. The next start-up
// data has them too, or no longer.
export function sentOnes(kind: keyof typeof made): Promise<Made[]> {
  return store().transaction('r', [made[kind](), store().outbox], async () => await notWaiting(kind));
}

// Takes them off the phone. One that was changed since then stays until the next time: the start-up data is older.
export async function dropOnes(kind: keyof typeof made, sent: Made[]): Promise<void> {
  if (sent.length === 0) return;
  const before = new Map(sent.map((one) => [one.id, JSON.stringify(one)]));
  await store().transaction('rw', [made[kind](), store().outbox], async () => {
    const same = (await notWaiting(kind)).filter((one) => before.get(one.id) === JSON.stringify(one));
    await made[kind]().bulkDelete(same.map(({ id }) => id));
  });
}

// occurrenceId is the planned audit it is for. Started twice here, that one opens again.
export async function startAudit(checklist: Checklist, site: Site, auditor: Person, date: string, occurrenceId = '', fields: LocalField[] = []): Promise<string | null> {
  const db = store();
  const audit: LocalAudit = {
    id: newId(),
    checklistVersionId: checklist.versionId,
    checklistId: checklist.id,
    checklistName: checklist.name,
    content: checklist.content,
    site,
    auditor,
    date,
    startedAt: new Date().toISOString(),
    ...(occurrenceId && { occurrenceId }),
    fields,
    rev: 1,
    status: 'in_progress',
    summary: '',
    signature: null,
    finishedAt: null,
    sent: false,
  };
  const answers = usualAnswers(audit.content, audit.id);
  let id = audit.id;
  const saved = await change([db.audits, db.answers, db.outbox], async () => {
    const before = occurrenceId && (await db.audits.filter((one) => one.occurrenceId === occurrenceId && !one.plan?.apart).first());
    if (before) {
      id = before.id;
      return;
    }
    await db.audits.add(audit);
    await db.answers.bulkAdd(answers);
    await db.outbox.bulkPut([auditItem(audit), ...answers.map(({ questionId, rev }) => item('answer', audit.id, questionId, rev))]);
  });
  sendSoon();
  return saved ? id : null;
}

type AnswerPart = Partial<Pick<AnswerChange, 'value' | 'comment'>>;

export async function saveAnswer(auditId: string, questionId: string, part: AnswerPart): Promise<boolean> {
  const db = store();
  const saved = await change([db.audits, db.answers, db.outbox], async () => {
    await mustBeOpen(auditId);
    await putAnswer(auditId, questionId, part);
  });
  sendSoon();
  return saved;
}

// Part of a larger change, which holds audits, answers and outbox.
export async function putAnswer(auditId: string, questionId: string, part: AnswerPart): Promise<void> {
  const db = store();
  const before = (await db.answers.get([auditId, questionId])) ?? { ...noAnswer, auditId, questionId };
  const question = questionOf((await db.audits.get(auditId))!.content, questionId);
  const answer = changed(before, part, question);
  await db.answers.put(answer);
  await db.outbox.put(item('answer', auditId, questionId, answer.rev));
}

// Makes the action of a question, or changes the one it has.
export async function saveAction(details: Omit<ActionDetails, 'rev'>, names: Pick<AuditAction, 'fixerName' | 'priorityName'>): Promise<boolean> {
  const db = store();
  const { auditId, questionId } = details;
  const saved = await change([db.audits, db.actions, db.outbox], async () => {
    await mustBeOpen(auditId);
    const before = (await db.actions.where({ auditId }).toArray()).find((a) => a.questionId === questionId);
    if (before?.given) throw new Error('This action was given already and cannot be changed here.');
    const action: AuditAction = { ...details, ...names, id: before?.id ?? newId(), rev: (before?.rev ?? 0) + 1 };
    await db.actions.put(action);
    await db.outbox.put(item('action', auditId, action.id, action.rev));
  });
  sendSoon();
  return saved;
}

// The summary, the signature and the extra fields go to the server when the audit is finished.
export async function saveSignOff(auditId: string, part: { summary?: string; signature?: Signature | null; signatureOffered?: true; fields?: LocalField[] }): Promise<void> {
  const db = store();
  await change([db.audits], async () => {
    await mustBeOpen(auditId);
    await db.audits.update(auditId, part);
  });
}

export async function finishAudit(auditId: string): Promise<void> {
  const db = store();
  await change([db.audits, db.places, db.outbox], async () => {
    await mustBeOpen(auditId);
    await db.audits.update(auditId, { status: 'finished', finishedAt: new Date().toISOString() });
    // One that is sent back starts at the top, with what was written about it.
    await db.places.delete(auditId);
    await db.outbox.put(item('finish', auditId, auditId, 1));
  });
  sendSoon();
}

// Takes an audit in progress away: here at once, and on the server with the one item that stays.
export async function removeAudit(auditId: string): Promise<void> {
  const db = store();
  await change([db.audits, db.answers, db.actions, db.files, db.blobs, db.thumbs, db.places, db.rows, db.removed, db.outbox], async () => {
    if (!(await db.audits.get(auditId))) return; // tapped twice
    await mustBeOpen(auditId);
    await dropAudit(db, auditId);
    await db.rows.delete(auditId);
    await db.removed.put({ id: auditId });
    await db.outbox.where({ auditId }).delete();
    await db.outbox.put(item('remove', auditId, auditId, 1));
  });
  sendSoon();
}

// After somebody removed it on another device. What still has to be sent stays.
export async function forgetAudit(auditId: string): Promise<void> {
  const db = store();
  await db.transaction('rw', [db.audits, db.answers, db.actions, db.files, db.blobs, db.thumbs, db.places, db.rows, db.reports, db.sends, db.outbox], async () => {
    const audit = await db.audits.get(auditId);
    if (audit && !audit.sent) return;
    await dropAudit(db, auditId);
    await db.rows.delete(auditId);
    await db.reports.delete(auditId);
    await dropSends(auditId);
  });
}

// Takes audits off the phone that were archived or deleted for good. Not one with something still to be sent.
export async function letGo(db: Store, ids: string[]): Promise<void> {
  const kept = ids.length > 0 ? await Promise.all([db.audits, db.reports, db.rows].map((table) => table.where('id').anyOf(ids).primaryKeys())) : [];
  for (const id of new Set(kept.flat())) if ((await db.outbox.where({ auditId: id }).count()) === 0) await forgetAudit(id);
}

// Takes finished audits off the phone some time after the server has them. The list keeps their row, and opening
// one asks the server. What is still to be sent is looked at in the same transaction, so nothing can slip in between.
export async function cleanUp(): Promise<void> {
  const db = store();
  await db.transaction('rw', [db.audits, db.answers, db.actions, db.files, db.blobs, db.thumbs, db.places, db.reports, db.sends, db.outbox], async () => {
    const [audits, reports, items] = await Promise.all([db.audits.toArray(), db.reports.toArray(), db.outbox.toArray()]);
    for (const id of pastKeeping(audits, reports, items, Date.now())) {
      await dropAudit(db, id);
      await db.reports.delete(id);
      await dropSends(id);
    }
  });
}

// After the server refused to finish it, for something that has to be put right first.
export async function openAgain(auditId: string): Promise<void> {
  const db = store();
  await db.transaction('rw', [db.audits, db.outbox, db.sends], async () => {
    const audit = await db.audits.get(auditId);
    if (audit && !audit.sent) await reopen(db, audit);
  });
}

// Takes what was changed here off the phone, for an audit that was finished again on another one.
export async function dropChanges(auditId: string): Promise<void> {
  const db = store();
  await db.transaction('rw', [db.audits, db.answers, db.actions, db.files, db.blobs, db.thumbs, db.places, db.outbox], async () => {
    await db.outbox.where({ auditId }).delete();
    await dropAudit(db, auditId);
  });
}

export async function tryAgain(key: string): Promise<void> {
  const db = store();
  await db.transaction('rw', db.outbox, db.files, async () => {
    await db.outbox.update(key, { problem: null });
    // With the bytes of a file goes again what they are checked against.
    const waiting = await db.outbox.get(key);
    const file = waiting?.kind === 'content' && (await db.files.get(waiting.id));
    if (file) await db.outbox.bulkPut(fileItems(file));
  });
  sendNow();
}

export async function mustBeOpen(auditId: string): Promise<void> {
  const audit = await store().audits.get(auditId);
  if (!audit || !isOpen(audit)) throw new Error('This audit is finished and cannot be changed.');
}

export async function fullAudit(auditId: string): Promise<FullAudit | null> {
  const db = store();
  const audit = await db.audits.get(auditId);
  if (!audit) return null;
  const [answers, actions, files] = await Promise.all([db.answers.where({ auditId }).toArray(), db.actions.where({ auditId }).toArray(), filesOf(auditId)]);
  return { audit, answers, actions, files };
}

// The files of an audit, in the order the server gives them.
export async function filesOf(auditId: string): Promise<LocalFile[]> {
  const files = await store().files.where({ auditId }).toArray();
  const order = (file: LocalFile) => `${file.takenAt} ${file.id}`;
  return files.sort((a, b) => (order(a) < order(b) ? -1 : 1));
}

// The audit as the server's list would show it.
export function rowOf({ audit, answers }: FullAudit): AuditRow {
  const { sections: _, ...tally } = score(audit.content, answersOf(answers));
  const { id, checklistId, checklistName, site, auditor, date, status, startedAt, finishedAt, approval, fields } = audit;
  return { id, checklistId, checklistName, siteId: site.id, siteName: site.name, departmentId: site.departmentId ?? '', auditorId: auditor.id, auditorName: auditor.name, date, status, startedAt, finishedAt, askedName: approval?.askedName, fields: fields?.filter(({ inList }) => inList), ...tally };
}

// The report from what is on the phone, for as long as the server does not have it all.
// design is the one that the checklist has now, when it has one. The server freezes the one of the moment it takes the audit.
export function reportOf({ audit, answers, actions, files }: FullAudit, company: Company, design?: ReportDesign): AuditReport {
  const { id, status, checklistId, checklistName, content, site, auditor, date, startedAt, finishedAt, summary, signature, plan, approval, fields } = audit;
  const outcome = score(content, answersOf(answers));
  const ids = shown(content, answersOf(answers));
  const asked = ({ questionId }: { questionId: string }) => ids.has(questionId);
  const parts = { answers: answers.filter(asked), actions: actions.filter(asked), files: files.filter(asked) };
  return { id, status, company, checklistId, checklistName, content, site, auditor, date, startedAt, finishedAt, summary, signature, ...parts, outcome, plan, approval, fields, ...(design && { design }) };
}
