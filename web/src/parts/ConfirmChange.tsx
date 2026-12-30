import type { ReactNode } from 'react';
import { Button } from './Button';
import { Sheet } from './Sheet';

type Props = { title: string; onClose: () => void; onSave: () => void; children: ReactNode };

// Asked before a role or an access rule is saved that people have. children says what it does to them.
export function ConfirmChange({ title, onClose, onSave, children }: Props) {
  return (
    <Sheet labelledBy="confirm" onClose={onClose}>
      {(close) => (
        <>
          <h2 id="confirm" className="text-section font-semibold break-words">
            {title}
          </h2>
          {children}
          <Button autoFocus look="secondary" onClick={close}>
            Go back
          </Button>
          <Button
            onClick={() => {
              close();
              onSave();
            }}
          >
            Save it
          </Button>
        </>
      )}
    </Sheet>
  );
}
