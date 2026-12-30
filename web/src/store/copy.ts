import type { Me } from '../api/types';
import { dayAt } from '../dates';
import { filesOf } from './audits';
import { store, type LocalFile } from './db';
import { zip } from './zip';

// Everything on this phone that the server does not have, in one file. It only reads, and needs no signal.
export async function unsentCopy({ id, firstName, lastName, email, timeZone }: Me): Promise<File> {
  const db = store();
  const now = new Date();
  const [data, photos] = await db.transaction('r', [db.bootstrap, db.sites, db.audits, db.answers, db.actions, db.files, db.blobs, db.outbox, db.sends], async () => {
    const waiting = await db.outbox.toArray();
    const ids = new Set(waiting.map(({ auditId }) => auditId));
    const photos: { path: string; bytes: Uint8Array<ArrayBuffer> }[] = [];
    const audits = [];
    for (const audit of await db.audits.toArray()) {
      if (audit.sent && !ids.has(audit.id)) continue;
      const auditId = audit.id;
      const files = [];
      for (const [i, file] of (await filesOf(auditId)).entries()) {
        const blob = await db.blobs.get(file.id);
        const path = blob ? plain(`${audit.date} ${audit.checklistName}, ${audit.site.name} ${auditId.slice(-6)}`) + `/${i + 1} ${plain(nameOf(file))}` : null;
        if (blob) photos.push({ path: path!, bytes: new Uint8Array(blob.bytes) });
        files.push({ ...file, path });
      }
      audits.push({ ...audit, answers: await db.answers.where({ auditId }).toArray(), actions: await db.actions.where({ auditId }).toArray(), files });
    }
    const sites = (await db.sites.toArray()).filter((site) => waiting.some((item) => item.kind === 'site' && item.id === site.id));
    const sends = (await db.sends.toArray()).filter((send) => waiting.some((item) => item.kind === 'send' && item.id === send.id));
    const settings = waiting.some(({ kind }) => kind === 'settings') ? (await db.bootstrap.get('last'))?.me : undefined;
    return [{ savedAt: now.toISOString(), person: { id, firstName, lastName, email }, settings, sites, audits, sends, waiting }, photos] as const;
  });
  const json = new TextEncoder().encode(JSON.stringify(data, null, 2));
  return new File(zip([{ path: 'unsent.json', bytes: json }, ...photos], now), `Unsent work ${dayAt(now, timeZone)}.zip`, { type: 'application/zip' });
}

// A photo that was made smaller here is a JPEG, whatever it was before.
const nameOf = ({ name, width }: LocalFile) => (width > 0 ? `${name.replace(/\.[^.]*$/, '')}.jpg` : name);

// Without what some computer does not take in the name of a file.
const plain = (name: string) => name.replace(/[<>:"/\\|?*\p{Cc}]/gu, '-').replace(/[. ]+$/, '');
