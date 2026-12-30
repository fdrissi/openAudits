import { useLocation } from 'react-router';
import { update, useUpdate } from '../updates';
import { Button } from './Button';

// Says that a newer version can start. Not in an audit, and not in the settings: starting again there would lose
// what is not saved yet.
export function NewVersion() {
  const { pathname } = useLocation();
  const shown = useUpdate() && pathname !== '/settings';
  return (
    <div role="status" className="shrink-0">
      {shown && (
        <div className="flex items-center justify-between gap-4 border-t border-hairline bg-tint py-1 pr-2 pl-4 md:rounded-control md:border">
          <p className="text-small font-medium">A new version is ready</p>
          <Button look="text" onClick={update}>
            Update
          </Button>
        </div>
      )}
    </div>
  );
}
