import { useEffect } from 'react';
import type { AuditReport, Send } from '../api/types';
import { useConnection } from '../connection';
import { dayInWords, timeAt } from '../dates';
import { leftOver } from '../recipients';
import { fill, fillingOf } from '../send';
import { useSession } from '../session';
import { useLive } from '../store/live';
import { finishing, refreshSends, sendAgain, sendsOf, type ShownSend } from '../store/sends';
import { Button } from './Button';
import { StatusText } from './StatusText';

// How often to look again while an email is on its way, and while its next try is some time off.
const soon = 2_000;
const later = 30_000;

const kindText: Record<string, string> = { cc: 'copy', bcc: 'blind copy' };

type Props = { report: AuditReport };

// Who got the report by email, when, and what went wrong. What the server refused is above the report: see Unsent.
export function Sends({ report }: Props) {
  const auditId = report.id;
  const { offline } = useConnection();
  const sends = useLive(`sends ${auditId}`, () => sendsOf(auditId));
  const arrived = useLive(`finishing ${auditId}`, () => finishing(auditId)) === false;
  const under = sends?.filter(({ status, queued, held }) => status === 'waiting' && !queued && !held) ?? [];
  const wait = under.length === 0 ? 0 : under.some(({ nextAt }) => !nextAt || Date.parse(nextAt) - Date.now() < 10_000) ? soon : later;

  useEffect(() => {
    if (!offline && arrived) void refreshSends(auditId);
  }, [auditId, offline, arrived]);

  useEffect(() => {
    if (!wait || offline) return;
    const timer = setInterval(() => !document.hidden && void refreshSends(auditId), wait);
    return () => clearInterval(timer);
  }, [auditId, offline, wait]);

  const shown = sends?.filter(({ problem }) => !problem) ?? [];
  if (shown.length === 0) return null;
  return (
    <section aria-labelledby="sends" className="border-b border-hairline">
      <div className="mx-auto max-w-[760px] px-4 py-4">
        <h2 id="sends" className="pb-2 text-section font-semibold">
          Report by email
        </h2>
        <ul aria-live="polite">
          {shown.map((send) => (
            <li key={send.id} className="border-t border-hairline py-3">
              <One send={send} all={sends!} report={report} />
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}

function One({ send, all, report }: { send: ShownSend; all: Send[] } & Props) {
  const { me } = useSession();
  const { timeZone } = report.site;
  const shelved = send.held && !!report.archived;
  const again = send.status === 'failed' ? leftOver(send, all) : [];
  const when = (moment: string) => `${dayInWords(new Date(moment), timeZone, true)}, ${timeAt(new Date(moment), timeZone)}`;
  // Said beside each address when they differ.
  const reasons = new Set(send.recipients.filter(({ status }) => status !== 'sent').map(({ reason }) => reason));
  const reason = reasons.size === 1 ? [...reasons][0] : '';
  const mixed = send.recipients.some(({ status }) => status !== send.recipients[0]!.status);
  const missing = send.recipients.filter(({ status }) => status !== 'sent').length;
  // It got no further than a file. That can be so for some of them, or after a try that may have arrived.
  const allSaved = !mixed && !reason;
  const asFile = (send.status === 'saved' || send.status === 'failed') && send.recipients.some(({ status }) => status === 'saved');
  return (
    <div className="flex flex-col gap-1 break-words">
      <p className="flex flex-wrap items-baseline justify-between gap-x-4">
        {send.status === 'sent' && <StatusText status="pass">Sent</StatusText>}
        {send.status === 'saved' && <StatusText status="warning">Saved as a file</StatusText>}
        {send.status === 'waiting' && <StatusText status="open">{send.queued ? 'Waiting to send' : shelved ? 'On hold' : send.held ? 'Waiting for approval' : reason ? 'Not sent yet' : 'On its way'}</StatusText>}
        {send.status === 'failed' && <StatusText status="fail">{missing < send.recipients.length ? `Not sent to ${missing} of ${send.recipients.length}` : 'Not sent'}</StatusText>}
        <span className="text-small text-secondary">{`${when(send.sentAt ?? send.createdAt)}, by ${send.by}`}</span>
      </p>
      {/* The server fills in its text when it goes out. */}
      <p>{send.queued || send.held ? fill(send.subject, fillingOf(report)) : send.subject}</p>
      {asFile && (
        <p className="text-small text-secondary">
          {allSaved
            ? 'No mail server was set up, so nobody got this email. It is a file on the server.'
            : 'No mail server was set up at the last try, so the email was saved as a file on the server.'}
        </p>
      )}
      {send.queued && <p className="text-small text-secondary">It goes to the server when there is a connection.</p>}
      {send.held && <p className="text-small text-secondary">{shelved ? 'It does not go out while the report is in the archive.' : 'It goes out when the audit is approved.'}</p>}
      {!send.queued && reason && <p className="text-small text-secondary">{reason}</p>}
      {send.status === 'waiting' && !send.queued && reason && send.nextAt && <p className="text-small text-secondary">{`It is tried again ${when(send.nextAt)}.`}</p>}
      <ul>
        {send.recipients.map(({ kind, email, status, reason: own }) => (
          <li key={email} className="text-small">
            {email}
            {kindText[kind] && <span className="text-secondary">{`, ${kindText[kind]}`}</span>}
            {mixed && <span className="text-small text-secondary">{`, ${statusWords[status]}`}</span>}
            {reasons.size > 1 && own && <span className="block text-small text-secondary">{own}</span>}
          </li>
        ))}
      </ul>
      {again.length > 0 && (
        <Button look="secondary" className="mt-2 self-start" onClick={() => sendAgain(send, me)}>
          {again.length === 1 ? `Send again to ${again[0]!.email}` : `Send again to ${again.length} people`}
        </Button>
      )}
    </div>
  );
}

const statusWords: Record<string, string> = { sent: 'sent', saved: 'saved as a file', waiting: 'not sent yet', failed: 'not sent' };
