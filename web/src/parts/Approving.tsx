import { useRef, useState, type ReactNode } from 'react';
import { ApiError } from '../api/client';
import type { Approval, Approving as Opened, AuditReport, Decide, Decision, Signature } from '../api/types';
import { dayText } from '../dates';
import { usualDesign } from '../design';
import { decidedText, decideText, decisionOf, doneText, missingText, nextText, onDay, type Decided } from '../deciding';
import { answersOf, judge } from '../scoring';
import { characters, maxText } from '../validation';
import { askedOf, askedText } from '../wording';
import { Button } from './Button';
import { Choice } from './Choice';
import { fromServer } from './FromServer';
import { Icon } from './Icon';
import { Notice } from './Notice';
import { Page, type PageProps } from './Page';
import { ReportDocument, type Logo } from './ReportDocument';
import { Critical, Result, SectionTable } from './Result';
import { Shots } from './Shots';
import { SignatureBox, signed } from './SignatureBox';
import { TextArea } from './TextArea';

type Props = {
  opened: Opened;
  // The address below which the photos and the attached files are.
  files: string;
  Logo: Logo;
  // What stands around the title: the way back, or the logo and where the page was opened from.
  frame: Pick<PageProps, 'start' | 'aside' | 'windowTitle'>;
  send: (round: number, decide: Decide) => Promise<Approval>;
  // Goes to the whole report, which takes the place of this page. full says that it is open.
  full: boolean;
  onFull: () => void;
  backToForm: ReactNode;
  // Where to go once it is decided.
  leave: ReactNode;
  // Says that a link opened this, which ends with the decision: the server gives no more photos and files after it.
  ends?: boolean;
  children?: ReactNode;
};

// One audit that waits for a yes: the result, what failed and the decision. It knows nothing of who is signed in, so
// that the page of a link can have it too.
export function Approving({ opened, files, Logo, frame, send, full, onFull, backToForm, leave, ends = false, children }: Props) {
  const { report, own, may, recipients } = opened;
  const { checklistName, site, auditor, design = usualDesign } = report;
  const [decision, setDecision] = useState<Decision>('approved');
  const [comment, setComment] = useState('');
  const [signature, setSignature] = useState<Signature | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [mine, setMine] = useState<Approval | null>(null);
  const [other, setOther] = useState<Decided | null>(null);
  // How far it was scrolled, for when the person comes back from the whole report.
  const scrolled = useRef(0);
  const [back] = useState(() => (main: HTMLElement | null) => {
    if (main && scrolled.current) main.scrollTop = scrolled.current;
  });

  const { approval } = report;
  const decided = !!mine || !!other;
  const decides = report.status === 'waiting' && !decided && may;
  const ended = ends && decided;
  const decide = decisionOf(decision, comment, signed(signature) ? signature : null);
  const missing = missingText(decide, !!approval?.signs);

  async function go() {
    setBusy(true);
    setProblem('');
    try {
      setMine(await send(approval!.round, decide));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      if (error.detail.decided) setOther(error.detail.decided);
      else setProblem(error.detail.fields.comment ?? error.detail.fields.signature ?? error.message);
    } finally {
      setBusy(false);
    }
  }

  const detail = `${checklistName}, ${site.name}`;
  if (full && !ended) {
    return (
      <Page key="report" title="Report" detail={detail} start={backToForm} className="bg-surface">
        <ReportDocument report={report} Logo={Logo} Picture={fromServer(files).Picture} downloads={files} />
      </Page>
    );
  }

  const done = mine && doneText(mine, auditor.name, recipients);
  return (
    <Page
      key="form"
      ref={back}
      onScroll={(e) => {
        scrolled.current = e.currentTarget.scrollTop;
      }}
      title="Approve audit"
      detail={detail}
      {...frame}
      footer={
        decides ? (
          <>
            <Notice look="problem">{problem}</Notice>
            <Button disabled={busy || missing !== ''} onClick={go} className="min-w-0 break-words">
              {missing || decideText(decision, auditor.name, recipients)}
            </Button>
          </>
        ) : (
          <>
            <p role="status" className="font-semibold break-words">
              {done || standing(report, own, other)}
            </p>
            {leave}
          </>
        )
      }
    >
      <div className="flex flex-col gap-6 pb-6">
        <div>
          <div className="border-b border-hairline bg-surface px-4 [&_tbody>tr:last-child]:border-b-0">
            <div className="flex flex-col gap-2 border-b border-hairline py-4">
              <Result content={report.content} outcome={report.outcome} asked={askedOf(report.content, answersOf(report.answers)).length} names={design.failures || design.answers} />
              <p className="text-small break-words text-secondary">{`${auditor.name}, ${dayText(report.date, true)}`}</p>
            </div>
            {design.sections && <SectionTable content={report.content} outcome={report.outcome} />}
          </div>
        </div>
        <section aria-labelledby={design.failures ? 'failed' : undefined}>
          {design.failures && (
            <h2 id="failed" className="px-4 pb-2 text-section font-semibold">
              What failed
            </h2>
          )}
          <div className="border-y border-hairline bg-surface empty:hidden">
            {design.failures && <Failed report={report} files={files} withPhotos={!ended && design.photos} />}
            {!ended && (
              <button type="button" onClick={onFull} className="flex min-h-12 w-full items-center justify-between gap-3 border-t border-hairline px-4 text-left font-semibold text-link first:border-t-0">
                Open the full report
                <Icon name="forward" />
              </button>
            )}
          </div>
        </section>
        {decides && (
          <>
            <div className="flex flex-col gap-2 px-4">
              <h2 id="decision" className="text-section font-semibold">
                Your decision
              </h2>
              <div role="group" aria-labelledby="decision" className="grid grid-cols-2 gap-2">
                <Choice chosen={decision === 'approved'} onChoose={() => setDecision('approved')}>
                  Approve
                </Choice>
                <Choice chosen={decision === 'sent_back'} onChoose={() => setDecision('sent_back')}>
                  Send back
                </Choice>
              </div>
            </div>
            {decision === 'approved' ? (
              <SignatureBox signature={signature} signer={approval?.askedName ?? ''} required={!!approval?.signs} onSign={setSignature} />
            ) : (
              <div className="px-4">
                <TextArea
                  label="Comment"
                  required
                  rows={3}
                  placeholder="What needs to change?"
                  value={comment}
                  onChange={setComment}
                  error={characters(comment) > maxText ? 'The comment is too long. Use up to 10,000 characters.' : ''}
                />
                {!comment.trim() && <p className="mt-2 text-small text-secondary">Write a comment before you send it back.</p>}
              </div>
            )}
            <p className="px-4 text-small break-words text-secondary">{nextText(decision, auditor.name, recipients)}</p>
          </>
        )}
        {children}
      </div>
    </Page>
  );
}

// Why there is nothing to decide here.
function standing({ status, approval, site, archived }: AuditReport, own: boolean, other: Decided | null): string {
  if (other) return decidedText(other, site.timeZone);
  if (archived) return `This report was archived on ${onDay(archived.at, site.timeZone)} by ${archived.byName}, so there is nothing to decide.`;
  if (status === 'waiting') return own ? `This is your own audit, so somebody else decides about it. ${askedText(approval?.askedName)}.` : `You may not approve this audit. ${askedText(approval?.askedName)}.`;
  if (approval?.decision && status !== 'in_progress') return decidedText(approval, site.timeZone);
  return status === 'finished' ? 'This audit did not need approval.' : 'This audit is not finished, so there is nothing to approve yet.';
}

function Failed({ report: { content, answers, files, outcome }, files: address, withPhotos }: { report: AuditReport; files: string; withPhotos: boolean }) {
  const { Shot } = fromServer(address);
  const byQuestion = new Map(answers.map((answer) => [answer.questionId, answer]));
  const failed = askedOf(content, answersOf(answers)).filter(({ question }) => judge(question, byQuestion.get(question.id)?.value).how === 'failed');
  if (failed.length === 0) return <p className="px-4 py-3 text-secondary">Nothing failed.</p>;
  return (
    <ol>
      {failed.map(({ number, question }) => {
        const comment = byQuestion.get(question.id)?.comment.trim();
        const photos = files.filter((file) => file.questionId === question.id && file.kind === 'photo').map((file) => ({ ...file, eventId: '' }));
        return (
          <li key={question.id} className="flex gap-2 border-t border-hairline px-4 py-3 first:border-t-0">
            <span className="min-w-6 shrink-0 text-secondary">{number}</span>
            <div className="flex min-w-0 flex-col items-start gap-1 break-words">
              <p className="font-semibold">{question.text}</p>
              {outcome.critical.includes(question.id) && <Critical />}
              <p className="text-small whitespace-pre-line text-secondary">{comment || 'No comment'}</p>
              {withPhotos && <Shots photos={photos} label={`Photo of question ${number}`} Shot={Shot} />}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
