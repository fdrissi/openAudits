import { useEffect, useRef, type ReactNode } from 'react';

// A dialog from the foot of the screen. children gets what closes it.
type Props = { labelledBy: string; onClose: () => void; children: (close: () => void) => ReactNode };

export function Sheet({ labelledBy, onClose, children }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => dialog.current!.showModal(), []);
  return (
    <dialog
      ref={dialog}
      aria-labelledby={labelledBy}
      onClose={onClose}
      className="mx-auto mt-auto mb-0 w-full max-w-[620px] rounded-t-panel bg-surface px-4 pt-6 pb-[max(16px,env(safe-area-inset-bottom))] text-ink backdrop:bg-ink/45"
    >
      <div className="flex flex-col gap-3">{children(() => dialog.current!.close())}</div>
    </dialog>
  );
}
