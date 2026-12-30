import { StrictMode, useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { ApiError, request } from './api/client';
import type { Approval, ApproveOpened, Approving as Opened, FixLink } from './api/types';
import { decidedText } from './deciding';
import { Approving } from './parts/Approving';
import { Button } from './parts/Button';
import { EmptyState } from './parts/EmptyState';
import { Icon } from './parts/Icon';
import { Mark } from './parts/Mark';
import { Page } from './parts/Page';
import type { Logo } from './parts/ReportDocument';
import { applyBrand } from './theme';
import './theme.css';

// The page of a link in an email, for the person who is asked to approve one audit. It is a page of its own: it loads
// neither the store of the phone nor the rest of the app, and nothing of it is kept for another visit.

// The token stands after the # so that no server and no other page ever sees it. It goes to the server once, for a
// cookie that opens this one audit, and then leaves the address.
async function open(): Promise<Opened> {
  const token = location.hash.slice(1);
  if (token) {
    try {
      const { auditId, decided } = await request<ApproveOpened>('POST', '/api/approve', { token } satisfies FixLink);
      history.replaceState(null, '', `/approve/${auditId}`);
      if (decided) throw new ApiError(409, { code: 'decided', message: '', fields: {}, decided });
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) history.replaceState(null, '', '/approve');
      throw error;
    }
  }
  const id = /^\/approve\/([^/]+)$/.exec(location.pathname)?.[1];
  if (!id) throw new ApiError(404, { code: 'no_link', message: 'This link does not work any more. Sign in to see which audits wait for you.', fields: {} });
  try {
    return await request<Opened>('GET', `/api/approve/${id}`);
  } catch (error) {
    // The cookie ends before the link does.
    if (token || !(error instanceof ApiError) || error.status !== 404) throw error;
    throw new ApiError(404, { ...error.detail, message: 'Open the link in your email again. If that does not help, sign in to see which audits wait for you.' });
  }
}

// Another link opened in this window: only what follows the # changes then.
addEventListener('hashchange', () => location.reload());

let opening = open();
opening.catch(() => {});

// The address of a logo of the audit that is open here.
const logoAt = (id = '') => (id ? `/api${location.pathname}/logos/${id}` : null);
const ReportLogo: Logo = ({ id, ...rest }) => <Mark src={logoAt(id)} {...rest} large />;

const isFull = () => location.search === '?report';

function Approve() {
  const [opened, setOpened] = useState<Opened | null>(null);
  const [problem, setProblem] = useState<ApiError | null>(null);
  const [tries, setTries] = useState(0);
  const [full, setFull] = useState(isFull);

  useEffect(() => {
    opening.then(
      (opened) => {
        applyBrand(opened.report.company.brandColour);
        setOpened(opened);
      },
      (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        setProblem(error);
      },
    );
  }, [tries]);

  useEffect(() => {
    const moved = () => setFull(isFull());
    addEventListener('popstate', moved);
    return () => removeEventListener('popstate', moved);
  }, []);

  function show(full: boolean) {
    history.pushState(null, '', full ? '?report' : location.pathname);
    setFull(full);
  }

  if (opened) {
    const { id, company } = opened.report;
    const path = `/api/approve/${id}`;
    return (
      <Approving
        opened={opened}
        files={`${path}/files`}
        Logo={ReportLogo}
        frame={{
          start: (
            <span className="pr-2 pl-3">
              <Mark name={company.name} src={logoAt(company.logoId)} />
            </span>
          ),
          aside: (
            <span className="flex shrink-0 items-center gap-2 text-small text-secondary">
              <Icon name="mail" small />
              From email
            </span>
          ),
        }}
        send={(round, decide) => request<Approval>('PUT', `${path}/approvals/${round}`, decide)}
        full={full}
        onFull={() => show(true)}
        backToForm={
          <button type="button" aria-label="Back to the decision" onClick={() => show(false)} className="grid size-12 shrink-0 place-items-center rounded-control">
            <Icon name="back" />
          </button>
        }
        leave={<p className="text-small text-secondary">You can close this page.</p>}
        ends
      />
    );
  }
  if (!problem) return null;
  const { decided } = problem.detail;
  return (
    <Page title="Approve audit">
      <EmptyState
        title={decided ? 'This audit is decided' : problem.status === 404 ? 'This link cannot be opened' : 'The audit could not be opened'}
        action={
          !decided &&
          problem.status !== 404 && (
            <Button
              look="secondary"
              onClick={() => {
                opening = open();
                setProblem(null);
                setTries(tries + 1);
              }}
            >
              Try again
            </Button>
          )
        }
      >
        {decided ? `${decidedText(decided, decided.timeZone!)} The link has ended.` : problem.message}
      </EmptyState>
    </Page>
  );
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <Approve />
  </StrictMode>,
);
