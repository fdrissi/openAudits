import { useId } from 'react';
import { useConnection } from '../connection';
import { download } from '../share';
import { Button } from './Button';
import { Sheet } from './Sheet';

const most = 20_000;

// total is how many actions the list has, and shown the search part of an address that says which ones.
type Props = { total: number; shown: string; onClose: () => void };

export function ExportSheet({ total, shown, onClose }: Props) {
  const heading = useId();
  const { offline } = useConnection();
  const all = total.toLocaleString('en-GB');
  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => {
        const save = (type: string) => () => {
          download(`/api/actions/export?${shown}&type=${type}`);
          close();
        };
        return (
          <>
            <h2 id={heading} tabIndex={-1} className="text-section font-semibold">
              Export actions
            </h2>
            {total === 0 ? (
              <p>There are no actions in this list.</p>
            ) : offline ? (
              <p>You are offline. The file comes from the server, so try again when you have a connection.</p>
            ) : (
              <>
                <p>
                  {total > most
                    ? `The file gets the first ${most.toLocaleString('en-GB')} of the ${all} actions in this list. For the rest, filter by site or person and export again.`
                    : total === 1
                      ? 'The file gets the 1 action that this list shows.'
                      : `The file gets all ${all} actions of this list, with the filters as they are now.`}
                </p>
                <Button onClick={save('xlsx')}>Excel file</Button>
                <Button look="secondary" onClick={save('csv')}>
                  CSV file
                </Button>
              </>
            )}
            <Button look="secondary" onClick={close}>
              {total === 0 || offline ? 'Close' : 'Cancel'}
            </Button>
          </>
        );
      }}
    </Sheet>
  );
}
