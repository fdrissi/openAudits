import { applied, isEmpty, isWork, noDraft, usedAgain, type Change, type Draft } from '../actions';
import { ApiError, request } from '../api/client';
import type { ActionDetail, ActionPhoto, ActionRow } from '../api/types';
import { newId } from '../ids';
import { takeFiles } from '../taking';
import { change, store, type LocalChange, type LocalFile, type Store } from './db';
import { newFile } from './files';
import { dropGiven, hasWork, keepGiven } from './keepGiven';
import type { Item } from './outbox';
import { prepared } from './preparing';
import { fileItems, item, sendSoon } from './sending';

// The actions of finished audits on this phone: the open ones that this person has to fix, those they looked at, and
// what they did with them that the server does not have yet.

// Asks for one action. What comes shows through the store.
export async function fetchAction(id: string): Promise<'there' | 'gone' | 'not reached'> {
  const db = store();
  try {
    const action = await request<ActionDetail>('GET', `/api/actions/${id}`);
    await db.transaction('rw', db.given, () => keepGiven(db, action));
    return 'there';
  } catch (error) {
    if (!(error instanceof ApiError)) throw error;
    if (error.status !== 404) return 'not reached';
    await db.transaction('rw', [db.given, db.changes, db.drafts, db.files, db.blobs, db.thumbs, db.outbox], async () => {
      if (!(await hasWork(db, id))) await dropGiven(db, id);
    });
    return 'gone';
  }
}

type Refused = { change: LocalChange; problem: string };
// photos are the ones in the form. problem says why one of them could not be sent, if so.
export type OpenAction = { action: ActionDetail; waiting: boolean; refused: Refused[]; draft: Draft; photos: (LocalFile & { problem: string })[] };

// An action with what this person did with it, whether the server has that yet or not.
export async function openAction(id: string): Promise<OpenAction | null> {
  const db = store();
  return db.transaction('r', [db.given, db.changes, db.drafts, db.files, db.outbox], async () => {
    const given = await db.given.get(id);
    if (!given) return null;
    const [changes, draft, files, items] = await Promise.all([
      db.changes.where({ actionId: id }).sortBy('rev'),
      db.drafts.get(id),
      db.files.where({ auditId: id }).sortBy('takenAt'),
      db.outbox.where({ auditId: id }).toArray(),
    ]);
    const used = new Set(changes.flatMap(({ photos }) => photos));
    const { waiting, refused } = split(changes, items);
    const problemOf = (id: string) => items.find((item) => item.id === id && item.problem)?.problem ?? '';
    return {
      action: ahead(given, waiting, files),
      waiting: waiting.length > 0,
      refused,
      draft: draft ?? noDraft,
      photos: files.filter(({ id }) => !used.has(id)).map((file) => ({ ...file, problem: problemOf(file.id) })),
    };
  });
}

// What still goes, and what the server refused.
function split(changes: LocalChange[], items: Item[]): { waiting: LocalChange[]; refused: Refused[] } {
  const problems = new Map(items.flatMap(({ kind, id, problem }) => (kind === 'change' && problem ? [[id, problem]] : [])));
  return {
    waiting: changes.filter(({ id }) => !problems.has(id)),
    refused: changes.flatMap((change) => (problems.has(change.id) ? [{ change, problem: problems.get(change.id)! }] : [])),
  };
}

function ahead(given: ActionDetail, waiting: Change[], files: LocalFile[]): ActionDetail {
  return waiting.reduce((action, change) => applied(action, change, change.photos.flatMap((id) => photoOf(files, id, change.id))), given);
}

function photoOf(files: LocalFile[], id: string, eventId: string): ActionPhoto[] {
  const file = files.find((file) => file.id === id);
  return file ? [{ id, width: file.width, height: file.height, marks: [], eventId }] : [];
}

export type LocalAction = { own: boolean; pending: boolean; before: ActionDetail; now: ActionDetail };

// Every action on this phone, before and after what the server does not have yet.
export async function actionsHere(): Promise<LocalAction[]> {
  const db = store();
  return db.transaction('r', [db.given, db.changes, db.outbox], async () => {
    const [given, changes] = await Promise.all([db.given.toArray(), db.changes.toArray()]);
    const items = changes.length > 0 ? await db.outbox.toArray() : [];
    const { waiting } = split(changes.sort((a, b) => a.rev - b.rev), items);
    return given.map((before) => {
      const own = waiting.filter(({ actionId }) => actionId === before.id);
      return { own: before.own, pending: own.length > 0, before, now: ahead(before, own, []) };
    });
  });
}

export type Step = Pick<Change, 'step'> & Partial<Pick<Change, 'text' | 'date' | 'answer' | 'fixerUserId' | 'fixerEmail' | 'photos'>>;

// Takes a step with an action as it is on the screen. It counts here at once, and goes to the server after what was
// done before it. Returns false when it could not be kept.
export async function takeStep({ id: actionId, rev }: Pick<ActionRow, 'id' | 'rev'>, step: Step): Promise<boolean> {
  const db = store();
  const earlier = async () => split(await db.changes.where({ actionId }).sortBy('rev'), await db.outbox.where({ auditId: actionId }).toArray()).waiting;
  // One from a list can be here in an older state, or not at all.
  const given = await db.given.get(actionId);
  if ((!given || given.rev + (await earlier()).length < rev) && (await fetchAction(actionId)) !== 'there') return false;
  const added: LocalChange = { text: '', date: '', photos: [], ...step, id: newId(), actionId, rev, at: new Date().toISOString() };
  const saved = await change([db.changes, db.drafts, db.outbox], async () => {
    const before = (await earlier()).at(-1);
    // Tapped twice.
    if (before && before.rev >= rev) return;
    await db.changes.add(added);
    await db.outbox.put(item('change', actionId, added.id, 1, before && item('change', actionId, before.id, 1).key));
    if (isWork(step.step)) await db.drafts.delete(actionId);
  });
  sendSoon();
  return saved;
}

export async function saveDraft(id: string, draft: Draft): Promise<void> {
  const { drafts } = store();
  await change([drafts], () => keepDraft(drafts, id, draft));
}

// An empty one is no work, and would keep an action on the phone for ever.
async function keepDraft(drafts: Store['drafts'], id: string, draft: Draft): Promise<void> {
  if (isEmpty(draft)) await drafts.delete(id);
  else await drafts.put({ ...draft, id });
}

// Adds photos of the fix. before is how many the action has already. Returns what did not work, in words.
export function addFixPhotos(actionId: string, before: number, chosen: File[]): Promise<string> {
  const db = store();
  return takeFiles(
    'photo',
    chosen,
    before,
    async (picked, bytes) => {
      const file = { ...newFile(actionId, '', 'photo', picked), actionId };
      const { id } = file;
      if ((await db.blobs.count()) === 0) void navigator.storage.persist();
      const saved = await change([db.files, db.blobs, db.outbox], async () => {
        await db.blobs.add({ id, auditId: actionId, bytes });
        await db.files.add(file);
        await db.outbox.bulkPut(fileItems(file));
      });
      if (!saved) return false;
      prepared(db, id).catch(() => {});
      sendSoon();
      return true;
    },
    'An action',
  );
}

export async function removeFixPhoto(file: LocalFile): Promise<void> {
  const db = store();
  await change([db.files, db.blobs, db.thumbs, db.outbox], () => dropPhoto(db, file));
  sendSoon();
}

async function dropPhoto(db: Store, file: LocalFile): Promise<void> {
  const { id, auditId } = file;
  await db.files.delete(id);
  await db.blobs.delete(id);
  await db.thumbs.delete(id);
  await db.outbox.bulkDelete(fileItems(file).map(({ key }) => key));
  await db.outbox.put(item('unfile', auditId, id, 1));
}

// Puts the text and the photos of what did not get through back into the form. The photos get new ids: the server
// may have taken the earlier ones away when the action was closed.
export async function workAgain(id: string): Promise<void> {
  await settle(id, async (db, refused) => {
    const draft = (await db.drafts.get(id)) ?? noDraft;
    const work = refused.filter(({ step }) => isWork(step));
    await keepDraft(db.drafts, id, usedAgain(draft, work));
    for (const photo of work.flatMap(({ photos }) => photos)) {
      const [file, blob, thumb] = await Promise.all([db.files.get(photo), db.blobs.get(photo), db.thumbs.get(photo)]);
      if (!file || !blob) continue;
      const again = { ...file, id: newId() };
      await db.files.add(again);
      await db.blobs.add({ ...blob, id: again.id });
      if (thumb) await db.thumbs.add({ ...thumb, id: again.id });
      await db.outbox.bulkPut(fileItems(again));
    }
  });
}

export const dropRefused = (id: string) => settle(id, async () => {});

// Takes away what the server refused of an action, after work.
async function settle(id: string, work: (db: Store, refused: LocalChange[]) => Promise<void>): Promise<void> {
  const db = store();
  await change([db.changes, db.drafts, db.files, db.blobs, db.thumbs, db.outbox], async () => {
    const changes = await db.changes.where({ actionId: id }).sortBy('rev');
    const refused = split(changes, await db.outbox.where({ auditId: id }).toArray()).refused.map(({ change }) => change);
    await work(db, refused);
    for (const { id: changeId, photos } of refused) {
      for (const file of await db.files.bulkGet(photos)) if (file) await dropPhoto(db, file);
      await db.changes.delete(changeId);
      await db.outbox.delete(item('change', id, changeId, 1).key);
    }
  });
  sendSoon();
}
