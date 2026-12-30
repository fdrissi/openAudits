import type { Scaled } from '../scale.worker';
import { hash, longestSide, scale } from '../scaling';
import { isFull, type LocalFile, type Store } from './db';

// Makes the photos on the phone ready to send, one at a time and beside everything else: smaller, upright, and
// without what a camera writes in them, such as the place.

// Resolves when the file is ready, or is no longer there. The lock is for two tabs, and for the sender, which
// comes here too.
export async function prepared(db: Store, id: string): Promise<void> {
  await navigator.locks.request(`${db.name}-prepare`, async () => {
    const file = await db.files.get(id);
    const original = await db.blobs.get(id);
    if (!file || !original || file.ready) return;
    const quality = (await db.bootstrap.get('last'))?.me.photoQuality ?? 'standard';
    const scaled = file.kind === 'photo' ? await scale(original.bytes, longestSide[quality]) : null;
    try {
      await save(db, file, scaled, original.bytes);
    } catch (error) {
      if (!scaled || !isFull(error)) throw error;
      // No room to change it for the smaller one. The server takes it as it is.
      await save(db, file, null, original.bytes);
    }
  });
}

export async function prepareAll(db: Store): Promise<void> {
  const waiting = await db.files.filter((file) => !file.ready).primaryKeys();
  for (const id of waiting) await prepared(db, id);
}

// Without a smaller one the original goes, and the server makes what is needed of it.
async function save(db: Store, { id, auditId }: LocalFile, scaled: Scaled | null, original: ArrayBuffer): Promise<void> {
  const bytes = scaled?.full ?? original;
  const { width, height } = scaled ?? { width: 0, height: 0 };
  const sha256 = await hash(bytes);
  await db.transaction('rw', [db.files, db.blobs, db.thumbs], async () => {
    // Nothing when it was removed in the meantime.
    if ((await db.files.update(id, { ready: true, size: bytes.byteLength, sha256, width, height })) === 0 || !scaled) return;
    await db.blobs.put({ id, auditId, bytes });
    await db.thumbs.put({ id, auditId, bytes: scaled.thumb });
  });
}
