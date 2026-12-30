import type { ReactNode } from 'react';

// labelHidden is for a field that says what it is by itself, such as a filter. Screen readers still get the label.
type Props = { id: string; label: string; labelHidden?: boolean | undefined; required?: boolean | undefined; error?: string | undefined; children: ReactNode };

export const errorId = (id: string) => `${id}-error`;

// What every form field has: its label above and its error below, read out when it appears.
export function Field({ id, label, labelHidden = false, required = false, error, children }: Props) {
  return (
    <div className="flex flex-col gap-2">
      <label htmlFor={id} className={labelHidden ? 'sr-only' : 'font-medium'}>
        {label}
        {required && (
          <span aria-hidden="true" className="text-fail">
            {' *'}
          </span>
        )}
      </label>
      {children}
      <div id={errorId(id)} aria-live="polite" className="contents">
        {error && <p className="text-small font-semibold text-fail">{error}</p>}
      </div>
    </div>
  );
}

// The box shared by text fields and lists.
export const controlLook = 'h-12 w-full rounded-control border border-control bg-surface text-ink aria-invalid:border-fail';
