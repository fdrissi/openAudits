import { useEffect, useId, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { OccurrenceView } from '../api/types';
import { Button } from './Button';
import { HandForm } from './HandForm';
import { Notice } from './Notice';
import { Sheet } from './Sheet';

type Props = { id: string; onMoved: (now: OccurrenceView) => void; onClose: () => void };

// Gives a planned audit to somebody else from the screen that starts it. Who can have it comes from the server.
export function HandSheet({ id, onMoved, onClose }: Props) {
  const heading = useId();
  const [one, setOne] = useState<OccurrenceView | null>(null);
  const [problem, setProblem] = useState('');

  async function load(why = '') {
    setOne(null);
    setProblem(why);
    try {
      const now = await request<OccurrenceView>('GET', `/api/occurrences/${id}`);
      if (now.may.some((may) => may === 'hand' || may === 'cover')) setOne(now);
      else setProblem(why || (now.state === 'planned' && !now.assignedTo && !now.problem ? 'There is nobody else in this schedule.' : 'This audit cannot be handed over any more.'));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    }
  }
  useEffect(() => void load(), []);

  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => (
        <>
          <h2 id={heading} tabIndex={-1} className="text-section font-semibold">
            Hand over
          </h2>
          <Notice look="problem">{problem}</Notice>
          {one ? (
            <HandForm
              key={one.rev}
              one={one}
              onMoved={(now) => {
                onMoved(now);
                close();
              }}
              onOutdated={(message) => void load(message)}
              onCancel={close}
            />
          ) : (
            <>
              {!problem && <p className="text-secondary">Looking up who can do it</p>}
              <Button look="secondary" onClick={close}>
                Close
              </Button>
            </>
          )}
        </>
      )}
    </Sheet>
  );
}
