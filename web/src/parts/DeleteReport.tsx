import { useEffect, useId, useState, type FormEvent } from 'react';
import { ApiError, request } from '../api/client';
import type { AuditDeletion, AuditRow, DeleteAudit } from '../api/types';
import { dayText } from '../dates';
import { counted } from '../setup';
import { list } from '../wording';
import { Button } from './Button';
import { Notice } from './Notice';
import { Sheet } from './Sheet';
import { TextField } from './TextField';

type Props = { audit: AuditRow; onDeleted: () => void; onClose: () => void };

// Says what goes, and has the name of the checklist typed before it does.
export function DeleteReport({ audit: { id }, onDeleted, onClose }: Props) {
  const heading = useId();
  const [what, setWhat] = useState<AuditDeletion | null>(null);
  const [typed, setTyped] = useState('');
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [wrong, setWrong] = useState('');

  async function call(work: () => Promise<void>) {
    setBusy(true);
    setProblem('');
    setWrong('');
    try {
      await work();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const field = error.detail.fields['checklistName'] ?? '';
      setWrong(field);
      setProblem(field ? '' : error.message);
    }
    setBusy(false);
  }
  const load = () => call(async () => setWhat(await request<AuditDeletion>('GET', `/api/audits/${id}/deletion`)));
  useEffect(() => void load(), []);

  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => (
        <form
          noValidate
          className="flex flex-col gap-3"
          onSubmit={(event: FormEvent) => {
            event.preventDefault();
            if (busy) return;
            void call(async () => {
              await request('PUT', `/api/audits/${id}/deletion`, { checklistName: typed } satisfies DeleteAudit);
              onDeleted();
              close();
            });
          }}
        >
          <h2 id={heading} tabIndex={-1} className="text-section font-semibold break-words">
            {what ? `Delete the report of ${what.siteName} for good?` : 'Delete for good'}
          </h2>
          {!what && !problem && <p className="text-secondary">Loading</p>}
          <Notice look="problem">{problem}</Notice>
          {what && (
            <>
              <p className="break-words">
                {`${what.checklistName}, ${dayText(what.date, true)}, goes with ${list(['its answers', ...(what.photos > 0 ? [counted(what.photos, 'photo')] : []), ...(what.actions > 0 ? [counted(what.actions, 'action')] : []), 'its emails'])}. It cannot be brought back.`}
              </p>
              <TextField label={`Type "${what.checklistName}" to delete it`} required autoComplete="off" value={typed} error={wrong} onChange={setTyped} />
              <Button look="secondary" type="submit" className="text-fail" aria-disabled={busy}>
                {busy ? 'Deleting' : 'Delete for good'}
              </Button>
            </>
          )}
          {!what && problem && <Button onClick={() => void load()}>Try again</Button>}
          <Button look="secondary" onClick={close}>
            Keep it
          </Button>
        </form>
      )}
    </Sheet>
  );
}
