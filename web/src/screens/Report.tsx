import { Link, useParams } from 'react-router';
import { may } from '../companies';
import { useConnection } from '../connection';
import { Button } from '../parts/Button';
import { ReportLogo } from '../parts/CompanyMark';
import { ArchivedNote } from '../parts/ArchivedNote';
import { EmptyState } from '../parts/EmptyState';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Footer } from '../parts/Page';
import { StoredPhoto, StoredShot } from '../parts/Photo';
import { ReportDocument } from '../parts/ReportDocument';
import { PlanNote } from '../parts/PlanNote';
import { Rebuild } from '../parts/Rebuild';
import { BackLink } from '../parts/Screen';
import { Sends } from '../parts/Sends';
import { SharePdf } from '../parts/SharePdf';
import { Shots } from '../parts/Shots';
import { StatusText } from '../parts/StatusText';
import { SignedOut, Unsent } from '../parts/Unsent';
import type { FixedAction } from '../api/types';
import { dayText } from '../dates';
import { usualDesign } from '../design';
import { useSession } from '../session';
import { isOpen } from '../store/approval';
import { useReport } from '../useReport';

export function Report() {
  const id = useParams().id!;
  const { offline } = useConnection();
  const { me, approvals } = useSession();
  const found = useReport(id);
  if (!found) return null;
  const { report, own, gone, problem, take } = found;
  const open = !!report && isOpen(report);
  const mine = approvals.find((audit) => audit.id === id);
  const approval = report?.approval;
  // About their own audit only the owner decides, when nobody else can. The page to do it says so when this phone does
  // not know yet that it is their own.
  const decides = !own && (mine ? !!mine.may : may(me, 'approve_audits'));
  const archived = report?.archived;
  const toApprove = `/audits/${id}/approve`;
  const back = own && open ? { to: `/audits/${id}/review`, label: 'Back to review' } : { to: '/audits', label: 'Back to audits' };
  return (
    <div className="flex h-dvh flex-col">
      <title>{report ? `${report.checklistName}, ${report.site.name}` : 'Report'}</title>
      <header className="flex min-h-14 shrink-0 items-center gap-1 border-b border-hairline bg-surface pr-4 pl-1">
        <BackLink {...back} />
        <span className="font-semibold">Report</span>
        {decides && approval && (approval.round > 1 || report.status === 'sent_back') && (
          <Link to={`${toApprove}#versions`} className="ml-auto flex min-h-12 items-center font-semibold text-link">
            Earlier versions
          </Link>
        )}
      </header>
      <main className="min-h-0 flex-1 overflow-y-auto bg-surface">
        <SignedOut />
        <Unsent auditId={id} />
        {archived && <ArchivedNote report={report} archived={archived} onReport={take} />}
        {report && <PlanNote auditId={id} plan={report.plan} open={own && open} />}
        {offline && !own && report?.files?.some(({ kind }) => kind === 'photo') && (
          <p className="border-b border-hairline bg-tint px-4 py-3 text-small">Offline. The full photos need a signal. Until then you see the small copies kept here.</p>
        )}
        {report?.fields?.map(
          ({ id, label, refused }) =>
            refused && (
              <p key={id} className="border-b border-hairline bg-warning-tint px-4 py-3 text-small break-words">
                {`${label} could not be kept as it was typed. ${refused} Somebody who manages reports can correct it with Edit details.`}
              </p>
            ),
        )}
        {report?.finishedAt && <Sends report={report} />}
        {report && !own && !open && !archived && may(me, 'set_up') && <Rebuild report={report} />}
        {report?.fixed && (report.design ?? usualDesign).actions && (
          <p className="border-b border-hairline bg-tint px-4 py-3 text-small">
            {`${report.fixed.length === 1 ? 'One action was' : `${report.fixed.length} actions were`} fixed after this audit was signed. That shows only here: the PDF stays as it was signed.`}
          </p>
        )}
        {report ? (
          <ReportDocument
            report={report}
            Logo={ReportLogo}
            Picture={StoredPhoto}
            downloads={own || offline ? '' : '/api/files'}
            since={({ id }) => <Fixed action={report.fixed?.find(({ actionId }) => actionId === id)} />}
          />
        ) : gone ? (
          <EmptyState title={<h1>This audit is no longer there</h1>} action={<LinkButton to="/audits">Go to audits</LinkButton>}>
            It was removed on another device or deleted, or the address is not right.
          </EmptyState>
        ) : (
          problem && (
            <EmptyState title={<h1>This report did not load</h1>} action={<Button onClick={() => location.reload()}>Try again</Button>}>
              {problem}
            </EmptyState>
          )
        )}
      </main>
      {report && (
        <Footer>
          <div className="mx-auto flex w-full max-w-[728px] flex-col gap-2">
            {decides && !archived && report.status === 'waiting' && (
              <LinkButton to={toApprove} className="w-full max-w-[360px]">
                Approve or send back
              </LinkButton>
            )}
            {mine?.status === 'sent_back' && report.status === 'sent_back' && (
              <LinkButton to={`/audits/${id}`} className="w-full max-w-[360px]">
                Correct this audit
              </LinkButton>
            )}
            {own || open ? (
              <p className="text-small text-secondary">
                {open ? `The PDF can be made when the audit is finished${approval ? ' again' : ''}.` : 'Waiting to send. The PDF can be made once the server has the audit.'}
              </p>
            ) : (
              // A PDF from before the approval, or from before a change, is not the one to share after it.
              <SharePdf auditId={id} version={`${report.status} ${report.changes?.length ?? 0}`} look={decides && !archived && report.status === 'waiting' ? 'secondary' : 'primary'} />
            )}
            {!open && !archived && (
              <LinkButton look="secondary" to={`/audits/${id}/send`} className="w-full max-w-[360px]">
                <Icon name="mail" />
                Send by email
              </LinkButton>
            )}
          </div>
        </Footer>
      )}
    </div>
  );
}

function Fixed({ action }: { action: FixedAction | undefined }) {
  if (!action) return null;
  const { on, waiting, photos } = action;
  return (
    <div className="flex flex-col gap-2 py-1">
      <StatusText status={waiting ? 'open' : 'pass'}>{`Fixed ${dayText(on, true)}${waiting ? ', waiting for approval' : ''}`}</StatusText>
      <Shots photos={photos} label="Photo of the fix" Shot={StoredShot} />
    </div>
  );
}
