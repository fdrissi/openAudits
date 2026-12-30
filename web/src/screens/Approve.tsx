import { useEffect, useState } from 'react';
import { useParams, useSearchParams } from 'react-router';
import { ApiError, request } from '../api/client';
import type { Approval, Approving as Opened, AuditReport, Version } from '../api/types';
import { onDay } from '../deciding';
import { Approving } from '../parts/Approving';
import { Button } from '../parts/Button';
import { ReportLogo } from '../parts/CompanyMark';
import { EmptyState } from '../parts/EmptyState';
import { fromServer } from '../parts/FromServer';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { ReportDocument } from '../parts/ReportDocument';
import { BackLink, Screen } from '../parts/Screen';

// What comes from the server when a page opens. tryAgain is for when it did not come.
function useAsked<T>(path: string) {
  const [answer, setAnswer] = useState<{ path: string; came?: T; problem?: ApiError } | null>(null);
  const [tries, setTries] = useState(0);
  useEffect(() => {
    let left = false;
    request<T>('GET', path).then(
      (came) => !left && setAnswer({ path, came }),
      (problem: unknown) => {
        if (!(problem instanceof ApiError)) throw problem;
        if (!left) setAnswer({ path, problem });
      },
    );
    return () => {
      left = true;
    };
  }, [path, tries]);
  const tryAgain = () => {
    setAnswer(null);
    setTries(tries + 1);
  };
  return { ...(answer?.path === path ? answer : {}), tryAgain };
}

// The page to approve an audit or to send it back, for somebody who is signed in. It needs a connection.
export function Approve() {
  const id = useParams().id!;
  const [search] = useSearchParams();
  const version = search.get('version');
  return version ? <EarlierVersion key={version} id={id} round={version} /> : <Current key={id} id={id} />;
}

function Current({ id }: { id: string }) {
  const [search, setSearch] = useSearchParams();
  const { came, problem, tryAgain } = useAsked<Opened>(`/api/audits/${id}/approval`);
  if (problem) return <NotThere problem={problem} back={{ to: '/audits', label: 'Back to audits' }} onAgain={tryAgain} />;
  if (!came) return null;
  const { company } = came.report;
  return (
    <Approving
      opened={came}
      files="/api/files"
      Logo={ReportLogo}
      frame={{ windowTitle: `Approve audit, ${company.name}`, start: <BackLink to={`/audits/${id}/report`} label="Back to the report" /> }}
      send={(round, decide) => request<Approval>('PUT', `/api/audits/${id}/approvals/${round}`, decide)}
      full={search.has('report')}
      onFull={() => setSearch({ report: '' })}
      backToForm={<BackLink to={`/audits/${id}/approve`} label="Back to the decision" />}
      leave={
        <LinkButton look="secondary" to="/audits">
          See all audits
        </LinkButton>
      }
    >
      {came.versions.length > 0 && <Versions id={id} versions={came.versions} timeZone={came.report.site.timeZone} />}
    </Approving>
  );
}

function Versions({ id, versions, timeZone }: { id: string; versions: Version[]; timeZone: string }) {
  return (
    <section aria-labelledby="versions" ref={showAsked}>
      <h2 id="versions" className="px-4 pb-2 text-section font-semibold">
        Earlier versions
      </h2>
      <ul className="border-y border-hairline bg-surface">
        {versions.map(({ round, byName, at, auditorName, finishedAt, comment }) => (
          <li key={round} className="flex flex-col items-start border-t border-hairline px-4 pt-3 first:border-t-0">
            <p className="font-semibold break-words">{`Sent back by ${byName}, ${onDay(at, timeZone)}`}</p>
            <p className="max-w-full break-words whitespace-pre-line">{comment}</p>
            <p className="text-small break-words text-secondary">{`${auditorName} finished it ${onDay(finishedAt, timeZone)}`}</p>
            <LinkButton look="text" to={`/audits/${id}/approve?version=${round}`} className="-ml-2">
              Open this version
              <Icon name="forward" />
            </LinkButton>
          </li>
        ))}
      </ul>
    </section>
  );
}

// The link from the report goes to this part of the page.
function showAsked(versions: HTMLElement | null) {
  if (location.hash === '#versions') versions?.scrollIntoView();
}

function EarlierVersion({ id, round }: { id: string; round: string }) {
  const path = `/api/audits/${id}/versions/${round}`;
  const { came, problem, tryAgain } = useAsked<AuditReport>(path);
  const back = { to: `/audits/${id}/approve#versions`, label: 'Back to the versions' };
  if (problem) return <NotThere problem={problem} back={back} onAgain={tryAgain} />;
  if (!came) return null;
  const { checklistName, site } = came;
  return (
    <Screen title="Earlier version" detail={`${checklistName}, ${site.name}`} back={back} className="bg-surface">
      <ReportDocument
        report={came}
        Logo={ReportLogo}
        Picture={fromServer(`${path}/files`).Picture}
        downloads={`${path}/files`}
      />
    </Screen>
  );
}

function NotThere({ problem, back, onAgain }: { problem: ApiError; back: { to: string; label: string }; onAgain: () => void }) {
  const gone = problem.status === 404;
  return (
    <Screen title="Approve audit" back={back}>
      <EmptyState
        title={gone ? 'This audit is not here' : 'This audit did not load'}
        action={
          !gone && (
            <Button look="secondary" onClick={onAgain}>
              Try again
            </Button>
          )
        }
      >
        {gone ? 'It was removed, or you may not see it any more.' : problem.message}
      </EmptyState>
    </Screen>
  );
}
