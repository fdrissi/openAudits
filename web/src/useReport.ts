import { useEffect, useState } from 'react';
import { ApiError, request } from './api/client';
import type { AuditReport } from './api/types';
import { companyFor } from './companies';
import { designOf, logosOf } from './design';
import { useSession } from './session';
import { follow } from './store/approval';
import { forgetAudit, fullAudit, reportOf } from './store/audits';
import { dropAudit, store } from './store/db';
import { keepLogos } from './store/files';
import { useLive } from './store/live';

// own is one that the server does not have whole yet. gone is one that the server does not know, and problem says
// why it could not be asked. take is for what the server says after a change on the page.
type Found = { report: AuditReport | null; own: boolean; gone: boolean; problem: string; take: (report: AuditReport) => Promise<void> };

// Keeps what the server says about an audit. Every page that shows it follows.
export async function keepReport(report: AuditReport) {
  const db = store();
  await db.transaction('rw', [db.reports, db.audits, db.answers, db.actions, db.files, db.blobs, db.thumbs, db.places], async () => {
    await db.reports.put(report);
    await follow(db, report.id, report.status, report.approval);
    // One in the archive is in none of the lists of this phone.
    if (report.archived && (await db.audits.get(report.id))?.sent) await dropAudit(db, report.id);
  });
  // It has the logos that it was finished with, which can have changed since.
  await keepLogos(store(), logosOf(report));
}

// The report of an audit: from the phone for as long as the server does not have it all, after that what the
// server says. Undefined until the phone has been asked.
export function useReport(id: string): Found | undefined {
  const session = useSession();
  const found = useLive(`report ${id}`, async () => {
    const own = await fullAudit(id);
    if (own && !own.audit.sent) return { report: reportOf(own, companyFor(session, own.audit.site), designOf(session.designs, own.audit.checklistId)), own: true };
    return { report: (await store().reports.get(id)) ?? null, own: false };
  });
  // What the server just said. The phone lets go of an archived one while its page may still be open.
  const [said, setSaid] = useState<AuditReport>();
  const [problem, setProblem] = useState('');
  const [gone, setGone] = useState(false);
  const ask = found && !found.own;

  function take(report: AuditReport) {
    setSaid(report);
    return keepReport(report);
  }

  useEffect(() => {
    if (!ask) return;
    setProblem('');
    setGone(false);
    request<AuditReport>('GET', `/api/audits/${id}`).then(
      take,
      async (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        if (error.status !== 404) return setProblem(error.message);
        // Removed on another device, so what this one kept of it goes too.
        setGone(true);
        await forgetAudit(id);
      },
    );
  }, [id, ask]);

  if (!found) return undefined;
  const report = found.report ?? (said?.id === id ? said : null);
  return { report: gone && !found.own ? null : report, own: found.own, gone, problem, take };
}
