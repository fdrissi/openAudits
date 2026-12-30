import { useState } from 'react';
import { ApiError, request } from '../api/client';
import type { AuditReport } from '../api/types';
import { useConnection } from '../connection';
import { designOf } from '../design';
import { useSession } from '../session';
import { keepReport } from '../useReport';
import { Button } from './Button';

// Offers the design that the checklist has now to a report that was finished with another one.
export function Rebuild({ report }: { report: AuditReport }) {
  const { offline } = useConnection();
  const design = designOf(useSession().designs, report.checklistId);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  if (!design || JSON.stringify(design) === JSON.stringify(report.design)) return null;

  async function rebuild() {
    if (busy) return;
    setBusy(true);
    setProblem('');
    try {
      await keepReport(await request<AuditReport>('PUT', `/api/audits/${report.id}/rebuilt`));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-hairline bg-tint px-4 py-3 text-small">
      <p role="status" className={`min-w-[200px] flex-1 ${problem ? 'text-fail' : ''}`}>
        {problem || 'The design of this checklist has changed since this audit was finished. Answers, names and score stay when you rebuild the PDF.'}
      </p>
      <Button look="secondary" aria-disabled={busy || offline} onClick={offline ? undefined : rebuild}>
        {busy ? 'Rebuilding' : 'Rebuild the PDF'}
      </Button>
    </div>
  );
}
