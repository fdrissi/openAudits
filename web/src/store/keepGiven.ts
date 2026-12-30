import { ApiError, ask, read } from '../api/client';
import type { ActionDetail } from '../api/types';
import { dropFiles, store, type GivenAction, type Store } from './db';

// Keeps the actions on this phone up to date. It comes with the first screen; what people do with an action is in given.ts.

// Keeps what the server says about an action, unless something newer is here already. own is left as it was when
// the answer does not say it. Part of a larger change, which holds given.
export async function keepGiven(db: Store, action: ActionDetail): Promise<void> {
  await db.given.put(newestOf(await db.given.get(action.id), action));
}

function newestOf(before: GivenAction | undefined, action: ActionDetail, own = before?.own ?? false): GivenAction {
  return { ...(before && before.rev > action.rev ? before : action), own, seenAt: Date.now() };
}

// The answer that was kept last, so that the same one is not kept again.
let kept = { db: '', tag: '' };

// Asks for the open actions of this person, for when there is no signal.
export async function keepMine(db: Store): Promise<void> {
  try {
    const response = await ask('GET', '/api/actions/mine');
    const tag = response.headers.get('ETag') ?? '';
    if (tag && kept.db === db.name && kept.tag === tag) return;
    const mine = await read<ActionDetail[]>(response);
    await db.transaction('rw', db.given, async () => {
      const ids = new Set(mine.map(({ id }) => id));
      await db.given.filter(({ id, own }) => own && !ids.has(id)).modify({ own: false });
      // A few at a time, so that a tap on the screen does not wait for all of them.
      for (let from = 0; from < mine.length; from += 25) {
        const some = mine.slice(from, from + 25);
        const before = await db.given.bulkGet(some.map(({ id }) => id));
        await db.given.bulkPut(some.map((action, i) => newestOf(before[i], action, true)));
      }
    });
    await keepThumbs(db, mine);
    kept = { db: db.name, tag };
  } catch {} // it is asked again at the next screen
}

async function keepThumbs(db: Store, actions: ActionDetail[]): Promise<void> {
  const there = new Set(await db.thumbs.toCollection().primaryKeys());
  for (const { id: auditId, problem, fix } of actions) {
    for (const { id } of [...problem, ...fix]) {
      if (there.has(id)) continue;
      try {
        await db.thumbs.put({ id, auditId, bytes: await (await ask('GET', `/api/files/${id}/thumb`)).arrayBuffer() });
      } catch (error) {
        // One that cannot be had does not hold up the others. Without a connection, or signed out, none can be had.
        if (!(error instanceof ApiError) || error.status === 0 || error.status === 401) throw error;
      }
    }
  }
}

const longestKept = 30 * 86_400_000;

// Takes actions off the phone that are no longer for this person and that they have not looked at for a while.
export async function cleanGiven(): Promise<void> {
  const db = store();
  await db.transaction('rw', [db.given, db.changes, db.drafts, db.files, db.blobs, db.thumbs, db.outbox], async () => {
    // An earlier version of the app kept them empty.
    await db.drafts.filter(({ status, text, date }) => !status && !text && !date).delete();
    for (const { id, own, seenAt } of await db.given.toArray()) {
      if (!own && Date.now() - seenAt > longestKept && !(await hasWork(db, id))) await dropGiven(db, id);
    }
  });
}

export async function hasWork(db: Store, id: string): Promise<boolean> {
  const counts = await Promise.all([db.changes.where({ actionId: id }).count(), db.drafts.where({ id }).count(), db.files.where({ auditId: id }).count(), db.outbox.where({ auditId: id }).count()]);
  return counts.some((n) => n > 0);
}

export async function dropGiven(db: Store, id: string): Promise<void> {
  await db.given.delete(id);
  await db.drafts.delete(id);
  await dropFiles(db, id);
}
