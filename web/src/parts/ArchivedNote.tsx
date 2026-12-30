import { useState } from 'react';
import { ApiError, request } from '../api/client';
import type { ArchiveAudits, ArchivedAudits, Archived, AuditReport } from '../api/types';
import { may } from '../companies';
import { useConnection } from '../connection';
import { onDay } from '../deciding';
import { useSession } from '../session';
import { Button } from './Button';

type Props = { report: AuditReport; archived: Archived; onReport: (report: AuditReport) => Promise<void> };

// Says at the top of a report that it is in the archive, and brings it back for who may.
export function ArchivedNote({ report: { id, site }, archived: { at, byName }, onReport }: Props) {
  const { me } = useSession();
  const { offline } = useConnection();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  async function bringBack() {
    if (busy) return;
    setBusy(true);
    setProblem('');
    try {
      const { leftOut } = await request<ArchivedAudits>('PUT', '/api/audits/archived', { ids: [id], archived: false } satisfies ArchiveAudits);
      setProblem(leftOut[0]?.reason ?? '');
      await onReport(await request<AuditReport>('GET', `/api/audits/${id}`));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    }
    setBusy(false);
  }

  return (
    <div role="note" aria-label="Archived" className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-hairline bg-tint px-4 py-3 text-small">
      <div className="min-w-[200px] flex-1 break-words">
        <p className="font-semibold">{`Archived ${onDay(at, site.timeZone)} by ${byName}`}</p>
        <p>It is in no list and no score, and it cannot be sent.</p>
        <p role="status" className="text-fail empty:hidden">
          {problem}
        </p>
      </div>
      {may(me, 'remove_audits') && (
        <Button look="secondary" disabled={offline} aria-disabled={busy} onClick={bringBack}>
          Move back to reports
        </Button>
      )}
    </div>
  );
}
