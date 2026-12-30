import { Button } from './Button';
import { Icon } from './Icon';

export type Note = { text: string; undo?: () => void };

// What happened just now. It stays in view, whatever part of the page the person is at.
export function Said({ note, onClose }: { note: Note | null; onClose: () => void }) {
  return (
    <div aria-live="polite" className="sticky bottom-4 z-10 empty:hidden">
      {note && (
        <div className="mx-auto flex w-full max-w-[620px] items-center gap-2 rounded-control border border-control bg-surface py-1 pr-1 pl-4">
          <p className="min-w-0 flex-1 py-2 text-small">{note.text}</p>
          {note.undo && (
            <Button
              id="undo"
              look="text"
              onClick={() => {
                onClose();
                note.undo!();
              }}
            >
              <Icon name="undo" />
              Undo
            </Button>
          )}
          <button type="button" aria-label="Close this message" onClick={onClose} className="grid size-12 shrink-0 place-items-center rounded-control text-secondary">
            <Icon name="fail" />
          </button>
        </div>
      )}
    </div>
  );
}
