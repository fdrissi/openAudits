import { useState } from 'react';
import { Navigate, useLocation, useNavigate, useParams } from 'react-router';
import type { AuditReport, RecipientKind } from '../api/types';
import { useConnection } from '../connection';
import { Button } from '../parts/Button';
import { CheckRow } from '../parts/CheckRow';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Screen } from '../parts/Screen';
import { TextArea } from '../parts/TextArea';
import { TextField } from '../parts/TextField';
import { SignedOut } from '../parts/Unsent';
import { deliveryOf, same, usualRecipients } from '../recipients';
import { fill, fillingOf, recipientProblem, sendProblems } from '../send';
import { useSession } from '../session';
import { isOpen } from '../store/approval';
import { sendReport } from '../store/sends';
import { useReport } from '../useReport';
import { askedText } from '../wording';

export function SendReport() {
  const id = useParams().id!;
  const found = useReport(id);
  if (!found) return null;
  const { report, gone, problem } = found;
  // Only a finished audit can be sent. The report says how things are when this one is not.
  if (report ? isOpen(report) : gone || problem) return <Navigate to={`/audits/${id}/report`} replace />;
  return report && <Form key={id} report={report} />;
}

type Row = { kind: RecipientKind; email: string; name: string; why: string | undefined; on: boolean };

const usualWhy: Record<RecipientKind, string> = { to: 'Usual recipient', cc: 'Usual copy', bcc: 'Usual blind copy, the others do not see it' };

function Form({ report }: { report: AuditReport }) {
  const { id, status, checklistId, checklistName, site, files, approval } = report;
  const { me, siteRecipients, deliveries } = useSession();
  const { offline } = useConnection();
  const navigate = useNavigate();
  const justFinished = (useLocation().state as { finished?: boolean } | null)?.finished;
  const delivery = deliveryOf(deliveries, checklistId);
  const filled = (text: string) => fill(text, fillingOf(report));
  const [rows, setRows] = useState<Row[]>(() => {
    const usual = usualRecipients(delivery, siteRecipients ?? [], site.id).map((r) => ({ ...r, name: r.email, why: usualWhy[r.kind], on: true }));
    const own: Row = { kind: 'to', email: me.email, name: 'Send me a copy', why: me.email, on: false };
    return usual.some(({ email }) => same(email, me.email)) ? usual : [...usual, own];
  });
  // null until they write one of their own.
  const [ownSubject, setSubject] = useState<string | null>(null);
  const [ownMessage, setMessage] = useState<string | null>(null);
  const subject = ownSubject ?? filled(delivery.subject);
  const message = ownMessage ?? filled(delivery.message);
  const [extra, setExtra] = useState('');
  const [extraProblem, setExtraProblem] = useState('');
  // Nothing is wrong before the person tried.
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);

  const recipients = rows.filter(({ on }) => on).map(({ kind, email }) => ({ kind, email }));
  const problems = sendProblems({ recipients, subject, message });
  const shown = tried ? problems : {};
  const back = `/audits/${id}/report`;
  const photos = files.filter(({ kind }) => kind === 'photo').length;
  const people = recipients.length === 1 ? '1 person' : `${recipients.length} people`;

  function add() {
    const email = extra.trim();
    const problem = recipientProblem([{ email }]) || (rows.some((row) => same(row.email, email)) ? 'That email is already in the list.' : '');
    setExtraProblem(problem);
    if (problem) return;
    setRows([...rows, { kind: 'to', email, name: email, why: 'Added for this report', on: true }]);
    setExtra('');
  }

  async function submit() {
    setTried(true);
    if (extra.trim()) return setExtraProblem('Add this email to the list, or clear it.');
    if (busy || Object.keys(problems).length > 0) return;
    setBusy(true);
    // The server fills in the usual text when it sends it. The score can be another one by then.
    const saved = await sendReport(id, me, { recipients, subject: ownSubject?.trim() ?? delivery.subject, message: ownMessage ?? delivery.message });
    // Without room on the phone nothing was sent, and the line above the button says so.
    if (saved) await navigate(back, { replace: true });
    else setBusy(false);
  }

  return (
    <Screen
      title="Send report"
      detail={`${checklistName}, ${site.name}`}
      back={{ to: back, label: 'To the report' }}
      footer={
        <>
          {offline && (
            <p className="flex gap-2 text-small text-secondary">
              <Icon name="offline" />
              You are offline. The report goes out when you reconnect.
            </p>
          )}
          {recipients.length > 0 || extra.trim() ? (
            <Button aria-disabled={busy} onClick={submit}>
              {recipients.length === 0 ? 'Send' : `Send to ${people}${status === 'waiting' ? ' once approved' : ''}`}
            </Button>
          ) : (
            <LinkButton look="secondary" to={back} replace>
              {justFinished ? 'Finish without sending' : 'Do not send'}
            </LinkButton>
          )}
        </>
      }
    >
      <SignedOut />
      {status === 'waiting' && (
        <p role="status" className="border-b border-hairline bg-tint px-4 py-3 text-small break-words">
          <span className="block font-semibold">{askedText(approval?.askedName)}</span>
          The report goes out when the audit is approved, not before.
        </p>
      )}
      <div className="flex flex-col gap-6 py-4">
        <section aria-labelledby="who">
          <h2 id="who" className="px-4 pb-2 text-section font-semibold">
            Who gets it
          </h2>
          <div className="border-y border-hairline bg-surface">
            {rows.map((row, i) => (
              <CheckRow key={row.email} name={row.name} detail={row.why} checked={row.on} onChange={(on) => setRows(rows.with(i, { ...row, on }))} />
            ))}
            <form
              noValidate
              className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-2 px-4 py-3"
              onSubmit={(e) => {
                e.preventDefault();
                add();
              }}
            >
              <TextField
                label="Add an email"
                type="email"
                autoCapitalize="none"
                autoComplete="off"
                value={extra}
                error={extraProblem || shown.recipients}
                onChange={(value) => {
                  setExtra(value);
                  setExtraProblem('');
                }}
              />
              {/* Beside the box, under the height of its label, also when an error is below. */}
              <Button look="secondary" type="submit" className="mt-8 self-start">
                Add
              </Button>
            </form>
          </div>
        </section>
        <div className="flex flex-col gap-4 px-4">
          <TextField label="Subject" required value={subject} error={shown.subject} onChange={setSubject} />
          <TextArea label="Message" rows={5} value={message} error={shown.message} onChange={setMessage} />
          <div className="flex items-start gap-3 rounded-panel border border-hairline bg-surface p-4">
            <Icon name="report" className="mt-0.5 text-secondary" />
            <p className="min-w-0">
              <span className="block font-semibold">Report as a PDF</span>
              <span className="block text-small text-secondary">
                {delivery.attachPdf
                  ? `Attached, with ${photos > 0 ? `${photos === 1 ? '1 photo' : `${photos} photos`} and ` : ''}the signature`
                  : 'Not attached. The email has a link to the report, for people who can sign in.'}
              </span>
            </p>
          </div>
        </div>
      </div>
    </Screen>
  );
}
