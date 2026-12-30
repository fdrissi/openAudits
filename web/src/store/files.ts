import { ask } from '../api/client';
import type { Bootstrap, FileKind, Mark, Question } from '../api/types';
import { newId } from '../ids';
import { cleanName, takeFiles } from '../taking';
import { questionOf } from '../usual';
import { gaps } from '../validation';
import { filesOf, fullAudit, mustBeOpen, putAnswer } from './audits';
import { openStatus } from './approval';
import { change, store, type LocalFile, type Store } from './db';
import { prepared } from './preparing';
import { fileItems, item, sendSoon } from './sending';

// The photos and attachments of an audit. What was chosen is on the phone before anything else happens to it.

// Adds what the person chose, one by one. Returns what did not work, in words, or nothing.
export async function addFiles(auditId: string, question: Question, kind: FileKind, chosen: File[]): Promise<string> {
  const before = (await filesOf(auditId)).filter((file) => file.questionId === question.id && file.kind === kind);
  return takeFiles(kind, chosen, before.length, (file, bytes) => add(auditId, question, kind, file, bytes));
}

export function newFile(auditId: string, questionId: string, kind: FileKind, { name, size }: File): LocalFile {
  return {
    id: newId(),
    auditId,
    questionId,
    kind,
    name: cleanName(name),
    type: '',
    size,
    sha256: '',
    width: 0,
    height: 0,
    marks: [],
    takenAt: new Date().toISOString(),
    rev: 1,
    ready: false,
  };
}

async function add(auditId: string, question: Question, kind: FileKind, chosen: File, bytes: ArrayBuffer): Promise<boolean> {
  const db = store();
  const file = newFile(auditId, question.id, kind, chosen);
  const { id } = file;
  // Asks the browser not to clear the store when it is short of room.
  if (kind === 'photo' && (await db.blobs.count()) === 0) void navigator.storage.persist();
  const saved = await change([db.audits, db.answers, db.files, db.blobs, db.outbox], async () => {
    await mustBeOpen(auditId);
    await db.blobs.add({ id, auditId, bytes });
    await db.files.add(file);
    await db.outbox.bulkPut(fileItems(file));
    await answerWithPhoto(auditId, question);
  });
  if (!saved) return false;
  // What goes wrong here the sender meets too, and tells of it.
  prepared(db, id).catch(() => {});
  sendSoon();
  return true;
}

// The answer of a photo question is the id of its first photo.
async function answerWithPhoto(auditId: string, question: Question): Promise<void> {
  if (question.type !== 'photo') return;
  const first = (await filesOf(auditId)).find((file) => file.questionId === question.id && file.kind === 'photo')?.id ?? null;
  const before = (await store().answers.get([auditId, question.id]))?.value ?? null;
  if (before !== first) await putAnswer(auditId, question.id, { value: first });
}

export async function saveMarks(id: string, marks: Mark[]): Promise<boolean> {
  const db = store();
  const saved = await change([db.audits, db.files, db.outbox], async () => {
    const file = await db.files.get(id);
    if (!file) return;
    await mustBeOpen(file.auditId);
    const rev = file.rev + 1;
    await db.files.update(id, { marks, rev });
    await db.outbox.put(item('file', file.auditId, id, rev));
  });
  sendSoon();
  return saved;
}

// Takes a file away: here at once, and on the server with the one item that stays. The server may refuse a file
// of an audit that is finished here. When the audit cannot do without that file, it is in progress again.
export async function removeFile(id: string): Promise<void> {
  const db = store();
  await change([db.audits, db.answers, db.actions, db.files, db.blobs, db.thumbs, db.outbox], async () => {
    const file = await db.files.get(id);
    const full = file && (await fullAudit(file.auditId));
    if (!full || full.audit.sent) return;
    const { auditId, questionId } = file;
    const { content, status } = full.audit;
    await db.files.delete(id);
    await db.blobs.delete(id);
    await db.thumbs.delete(id);
    await db.outbox.bulkDelete(fileItems(file).map(({ key }) => key));
    await db.outbox.put(item('unfile', auditId, id, 1));
    await answerWithPhoto(auditId, questionOf(content, questionId)!);
    if (status === 'finished' && (await isShort(auditId))) {
      await db.audits.update(auditId, { status: openStatus(full.audit), finishedAt: null });
      await db.outbox.delete(item('finish', auditId, auditId, 1).key);
    }
  });
  sendSoon();
}

async function isShort(auditId: string): Promise<boolean> {
  const { audit, answers, actions, files } = (await fullAudit(auditId))!;
  const photos = files.filter(({ kind }) => kind === 'photo');
  return gaps(audit.content, new Map(answers.map((a) => [a.questionId, a])), new Set(actions.map((a) => a.questionId)), new Set(photos.map((p) => p.questionId))).length > 0;
}

// Fetches the logos and the example pictures of the checklists, to show them with no signal too. Those that do not
// come now come another time, and are asked from the server when somebody opens them.
export async function keepPictures(db: Store, { company, departments, checklists, designs }: Bootstrap): Promise<void> {
  const logos = [...[company, ...departments, ...designs].map(({ logoId }) => logoId), ...designs.map(({ rightLogoId }) => rightLogoId)].flatMap((id) => id || []);
  const examples = checklists.flatMap(({ content }) => content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions.map(({ picture }) => picture)))).filter(Boolean);
  await keepLogos(db, logos);
  await keep(db, examples, (id) => `/api/files/${id}/thumb`);
}

export const keepLogos = (db: Store, ids: string[]) => keep(db, ids, (id) => `/api/logos/${id}`);

async function keep(db: Store, wanted: string[], address: (id: string) => string): Promise<void> {
  try {
    const kept = new Set(await db.pictures.toCollection().primaryKeys());
    for (const id of new Set(wanted)) {
      if (!kept.has(id)) await db.pictures.put({ id, bytes: await (await ask('GET', address(id))).arrayBuffer() });
    }
  } catch {}
}
