import { useNavigate, useRouteError } from 'react-router';
import { ApiError } from '../api/client';
import { useConnection } from '../connection';
import { Button } from '../parts/Button';
import { EmptyState } from '../parts/EmptyState';

// Shown when a screen could not be loaded.
export function Problem() {
  const error = useRouteError();
  const navigate = useNavigate();
  const { offline } = useConnection();
  // Some screens are only loaded when they are first opened.
  const notLoaded = offline && !(error instanceof ApiError);
  return (
    <main className="mx-auto max-w-[620px] pt-12">
      <title>Problem</title>
      <EmptyState
        title={<h1>This did not load</h1>}
        action={notLoaded ? <Button onClick={() => navigate('/')}>Go to Today</Button> : <Button onClick={() => location.reload()}>Try again</Button>}
      >
        {error instanceof ApiError
          ? error.message
          : notLoaded
            ? 'You are offline, and this screen has not been opened before. Your audits are under Today.'
            : 'Something went wrong in the app. Try again.'}
      </EmptyState>
    </main>
  );
}

export function NotFound() {
  const navigate = useNavigate();
  return (
    <main className="mx-auto max-w-[620px] pt-12">
      <title>Not found</title>
      <EmptyState title={<h1>There is nothing at this address</h1>} action={<Button onClick={() => navigate('/')}>Go to Today</Button>}>
        The link may be old, or the address may have a mistake in it.
      </EmptyState>
    </main>
  );
}
