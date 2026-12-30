import { useEffect, useId, useState, type ReactNode } from 'react';
import { Button } from './Button';
import { Sheet } from './Sheet';

type Props<Part> = { load: () => Promise<Part>; onClose: () => void; children: (part: Part) => ReactNode };

// Around what can do nothing with no connection. It is fetched when it is opened, so that the first load is without it.
export function WithConnection<Part>({ load, onClose, children }: Props<Part>) {
  const heading = useId();
  const [part, setPart] = useState<{ part: Part } | null>(null);
  const [failed, setFailed] = useState(false);

  async function open() {
    setFailed(false);
    try {
      setPart({ part: await load() });
    } catch {
      setFailed(true);
    }
  }
  useEffect(() => void open(), []);

  if (part) return children(part.part);
  if (!failed) return null;
  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => (
        <>
          <h2 id={heading} tabIndex={-1} className="text-section font-semibold">
            This did not load
          </h2>
          <p>It needs a connection. Try again when you have one.</p>
          <Button onClick={open}>Try again</Button>
          <Button look="secondary" onClick={close}>
            Close
          </Button>
        </>
      )}
    </Sheet>
  );
}
