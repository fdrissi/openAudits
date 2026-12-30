import { removalText } from '../wording';
import { Button } from './Button';
import { Sheet } from './Sheet';

type Props = { answers: number; actions: number; photos: number; files: number; onRemove: () => void; onClose: () => void };

// Asks before an audit is removed. The way back comes first and has the focus.
export function RemoveSheet({ answers, actions, photos, files, onRemove, onClose }: Props) {
  return (
    <Sheet labelledBy="remove-audit" onClose={onClose}>
      {(close) => (
        <>
          <h2 id="remove-audit" className="text-section font-semibold">
            Remove this audit?
          </h2>
          <p>{removalText(answers, actions, photos, files)}</p>
          <Button onClick={close}>Keep it</Button>
          <Button look="secondary" onClick={onRemove}>
            Remove audit
          </Button>
        </>
      )}
    </Sheet>
  );
}
