import { lazy, Suspense } from 'react';
import { Link, useLocation } from 'react-router';
import { useConnection } from '../connection';
import { signInAddress } from '../session';
import { store } from '../store/db';
import { useLive } from '../store/live';

const Refused = lazy(() =>
  import('./Refused').then(
    ({ Refused }) => ({ default: Refused }),
    () => ({ default: () => <p className="p-4 font-semibold text-fail">Something could not be sent. Close the app and open it again to see what.</p> }),
  ),
);

// What the server refused, for one audit or for all. It stays on the phone until it goes through.
export function Unsent({ auditId }: { auditId?: string }) {
  const some = useLive('refused', () => store().outbox.filter(({ problem }) => problem !== null).count());
  return (
    <div aria-live="polite">
      {!!some && (
        <Suspense>
          <Refused auditId={auditId} />
        </Suspense>
      )}
    </div>
  );
}

// Above an audit when the person has been signed out. The work goes on, and is sent after signing in.
export function SignedOut() {
  const location = useLocation();
  if (!useConnection().signedOut) return null;
  return (
    <p className="border-b border-hairline bg-tint px-4 py-3 text-small">
      You are signed out. Everything is saved on this phone.{' '}
      <Link to={signInAddress(location)} className="font-semibold text-link underline">
        Sign in to send it
      </Link>
    </p>
  );
}
