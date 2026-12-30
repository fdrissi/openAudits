import { StrictMode, useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { ApiError, request } from './api/client';
import type { ActionDetail, FixLink, FixOpened } from './api/types';
import { Button } from './parts/Button';
import { EmptyState } from './parts/EmptyState';
import { Page } from './parts/Page';
import { FixByLink } from './screens/FixByLink';
import './theme.css';

// The page of a link in an email, for somebody who fixes an action and has no login. It is a page of its own: it
// loads neither the store of the phone nor the rest of the app, and nothing of it is kept for another visit.

const wrongLink = 'This link does not work any more. Ask the person who gave you the action for a new one.';

// The token stands after the # so that no server and no other page ever sees it. It goes to the server once, for a
// cookie that opens this one action, and then leaves the address.
async function open(): Promise<ActionDetail> {
  const token = location.hash.slice(1);
  if (token) {
    try {
      const { actionId } = await request<FixOpened>('POST', '/api/fix', { token } satisfies FixLink);
      history.replaceState(null, '', `/fix/${actionId}`);
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) history.replaceState(null, '', '/fix');
      throw error;
    }
  }
  const id = /^\/fix\/([^/]+)$/.exec(location.pathname)?.[1];
  if (!id) throw new ApiError(404, { code: 'no_link', message: wrongLink, fields: {} });
  try {
    return await request<ActionDetail>('GET', `/api/fix/${id}`);
  } catch (error) {
    // The cookie ends before the link does.
    if (token || !(error instanceof ApiError) || error.status !== 404) throw error;
    throw new ApiError(404, { ...error.detail, message: 'Open the link in your email again. If that does not help, ask the person who gave you the action for a new one.' });
  }
}

// Another link opened in this window: only what follows the # changes then.
addEventListener('hashchange', () => location.reload());

let opening = open();
opening.catch(() => {});

function Fix() {
  const [action, setAction] = useState<ActionDetail | null>(null);
  const [problem, setProblem] = useState<ApiError | null>(null);
  const [tries, setTries] = useState(0);

  useEffect(() => {
    opening.then(setAction, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error);
    });
  }, [tries]);

  if (action) return <FixByLink first={action} />;
  if (!problem) return null;
  return (
    <Page title="Fix action">
      <EmptyState
        title={problem.status === 404 ? 'This link cannot be opened' : 'The action could not be opened'}
        action={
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
        {problem.message}
      </EmptyState>
    </Page>
  );
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <Fix />
  </StrictMode>,
);
