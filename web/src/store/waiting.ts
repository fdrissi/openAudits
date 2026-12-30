import { store } from './db';

// What waits to be sent, counted in one way for every screen that speaks of it.
export type Waiting = { audits: number; photos: number; files: number; removals: number; sites: number; settings: number; sends: number; changes: number; messages: number };

export async function waiting(): Promise<Waiting> {
  const db = store();
  const [items, files, given] = await db.transaction('r', db.outbox, db.files, db.given, () =>
    Promise.all([db.outbox.toArray(), db.files.toArray(), db.given.toCollection().primaryKeys()]),
  );
  // Photos of a fix wait with an action, and not with an audit.
  const actions = new Set(given);
  const of = (kind: string) => items.filter((item) => item.kind === kind);
  const kinds = of('content').map(({ id }) => files.find((file) => file.id === id)?.kind);
  return {
    audits: new Set(items.filter(({ auditId, kind }) => auditId && !actions.has(auditId) && kind !== 'remove' && kind !== 'send').map(({ auditId }) => auditId)).size,
    photos: kinds.filter((kind) => kind === 'photo').length,
    files: kinds.filter((kind) => kind === 'attachment').length,
    removals: of('remove').length,
    sites: of('site').length,
    settings: of('settings').length,
    sends: of('send').length,
    changes: of('change').length,
    messages: of('seen').length,
  };
}
