import { useEffect, useId, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { EmailAgain, ReportEmails, ReportIDs } from '../api/types';
import { newId } from '../ids';
import { counted } from '../setup';
import { Button } from './Button';
import { LeftOutList } from './LeftOutList';
import { Notice } from './Notice';
import { Sheet } from './Sheet';

type Props = { reports: string[]; onSent: () => void; onClose: () => void };

// Says how many emails would go to how many people before any goes, and what came of it.
export function EmailReports({ reports, onSent, onClose }: Props) {
  const heading = useId();
  // One id for each email, so that a press that is sent twice sends them once.
  const [emails] = useState(() => reports.map((auditId) => ({ auditId, sendId: newId() })));
  const [size, setSize] = useState<ReportEmails | null>(null);
  const [sent, setSent] = useState<ReportEmails | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  async function call(work: () => Promise<void>) {
    setBusy(true);
    setProblem('');
    try {
      await work();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    }
    setBusy(false);
  }
  const ask = () => call(async () => setSize(await request<ReportEmails>('POST', '/api/audits/emails', { ids: reports } satisfies ReportIDs)));
  const send = () =>
    call(async () => {
      setSent(await request<ReportEmails>('PUT', '/api/audits/emails', { emails } satisfies EmailAgain));
      onSent();
    });
  useEffect(() => void ask(), []);

  const now = sent ?? size;
  const none = now?.reports === 0;
  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => (
        <>
          <h2 id={heading} tabIndex={-1} className="text-section font-semibold">
            {sent ? (none ? 'Nothing was sent' : 'Emails on their way') : 'Email these reports again'}
          </h2>
          {now && (
            <p role="status">
              {none
                ? 'None of these reports can be sent.'
                : sent
                  ? `${counted(sent.emails, 'email')} to ${counted(sent.people, 'person', 'people')}. If one cannot be sent, its report says so.`
                  : `${counted(now.emails, 'email')} ${now.emails === 1 ? 'goes' : 'go'} to ${counted(now.people, 'person', 'people')}, about ${counted(now.reports, 'report')}. Each goes to the usual recipients of its site, with the text of its checklist and the newest PDF.`}
            </p>
          )}
          {!now && !problem && <p className="text-secondary">Looking up who gets an email</p>}
          <div className="max-h-[40dvh] overflow-y-auto empty:hidden">{now && <LeftOutList title="Left out:" leftOut={now.leftOut} />}</div>
          <Notice look="problem">{problem}</Notice>
          {!size && problem && <Button onClick={() => void ask()}>Try again</Button>}
          {size && !sent && !none && (
            <Button disabled={busy} onClick={() => void send()}>
              {`Send ${counted(size.emails, 'email')}`}
            </Button>
          )}
          <Button look="secondary" onClick={close}>
            {sent || none ? 'Close' : 'Cancel'}
          </Button>
        </>
      )}
    </Sheet>
  );
}
