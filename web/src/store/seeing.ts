import { change, store } from './db';
import { item, sendSoon } from './sending';
import type { Shown } from './messages';

// Writes down that somebody read a message, and that they confirmed it. The first time of each counts.
export async function see({ id, day, seen }: Shown, confirm: boolean): Promise<boolean> {
  const db = store();
  const key = `${id}/${day}`;
  const saved = await change([db.seen, db.outbox], async () => {
    const before = (await db.seen.get(key)) ?? seen;
    if (before && (!confirm || before.confirmedAt)) return;
    const at = new Date().toISOString();
    await db.seen.put({ id: key, readAt: before?.readAt ?? at, confirmedAt: confirm ? at : null });
    const waiting = await db.outbox.get(item('seen', '', key, 1).key);
    await db.outbox.put(item('seen', '', key, (waiting?.rev ?? 0) + 1));
  });
  sendSoon();
  return saved;
}

// Whether that still has to be sent. What the server refused is not sent again.
export async function isWaiting(key: string): Promise<boolean> {
  return (await store().outbox.get(item('seen', '', key, 1).key))?.problem === null;
}

// What the server refused was too late, and nobody can do anything about that.
export async function forgetSeen(key: string): Promise<void> {
  const db = store();
  await change([db.seen, db.outbox], async () => {
    await db.seen.delete(key);
    await db.outbox.delete(item('seen', '', key, 1).key);
  });
}
