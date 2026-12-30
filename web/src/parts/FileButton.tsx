import { useId, type ReactNode } from 'react';
import { errorId } from './Field';

type Props = { name: string; accept: string; error?: string | undefined; onFile: (file: File) => void; children: ReactNode };

// Looks like a button and chooses one file. name says which file it is for, children is what stands on the button.
export function FileButton({ name, accept, error, onFile, children }: Props) {
  const id = useId();
  return (
    <div className="flex flex-col gap-2">
      <label className="relative flex min-h-12 cursor-pointer items-center justify-center gap-2 self-start rounded-control border border-control bg-surface px-4 font-semibold has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-link has-aria-invalid:border-fail">
        {children}
        <input
          type="file"
          accept={accept}
          aria-label={name}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? errorId(id) : undefined}
          onChange={(e) => {
            const file = e.target.files?.[0];
            // So that the same one can be chosen again.
            e.target.value = '';
            if (file) onFile(file);
          }}
          className="sr-only"
        />
      </label>
      <div id={errorId(id)} aria-live="polite" className="contents">
        {error && <p className="text-small font-semibold text-fail">{error}</p>}
      </div>
    </div>
  );
}
