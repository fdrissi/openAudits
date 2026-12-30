import type { AuditReport } from '../api/types';
import type { LocalAudit } from './db';
import type { Item } from './outbox';

// How long a finished audit stays on the phone after the server has it.
const days = 30;

type Kept = Pick<AuditReport, 'id' | 'status' | 'finishedAt'>;

// The audits that can go from the phone. The clock of a phone can be wrong, so it only says how old something is.
// Whether the server has an audit follows from the audit itself and from what waits to be sent.
export function pastKeeping(audits: (Kept & Pick<LocalAudit, 'sent'>)[], reports: Kept[], items: Pick<Item, 'auditId'>[], now: number): string[] {
  const unsent = new Set([...items.map(({ auditId }) => auditId), ...audits.filter(({ sent }) => !sent).map(({ id }) => id)]);
  const old = [...audits, ...reports].filter(({ id, status, finishedAt }) => !unsent.has(id) && status === 'finished' && finishedAt && now - Date.parse(finishedAt) > days * 86_400_000);
  return [...new Set(old.map(({ id }) => id))];
}
