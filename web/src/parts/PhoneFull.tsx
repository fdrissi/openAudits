import { useConnection } from '../connection';
import { useWide } from '../useWide';

// Says that the last change could not be saved. It goes when the next one is.
export function PhoneFull() {
  const { full } = useConnection();
  const device = useWide() ? 'computer' : 'phone';
  return (
    <div role="alert" className="shrink-0">
      {full && (
        <p className="border-t border-fail bg-fail-tint px-4 py-3 text-small text-fail">
          <span className="font-semibold">{`This ${device} is full, so the last change was not saved.`}</span>
          {` Everything before it is. Make room on the ${device}, then try again.`}
        </p>
      )}
    </div>
  );
}
