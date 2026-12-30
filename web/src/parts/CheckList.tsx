import { useId } from 'react';
import { CheckRow } from './CheckRow';

type Props<Id extends string> = {
  label: string;
  hint?: string;
  options: { id: Id; name: string; detail?: string }[];
  chosen: Id[];
  error?: string | undefined;
  empty?: string;
  onChange: (ids: Id[]) => void;
};

// A few things of which at least one has to be on.
export function CheckList<Id extends string>({ label, hint, options, chosen, error, empty, onChange }: Props<Id>) {
  const id = useId();
  return (
    <div role="group" aria-labelledby={id} aria-describedby={error ? `${id}-error` : undefined} className="flex flex-col gap-2">
      <p id={id} className="font-medium">
        {label}
        <span aria-hidden="true" className="text-fail">
          {' *'}
        </span>
      </p>
      {hint && <p className="text-small text-secondary">{hint}</p>}
      {options.length === 0 && <p className="text-small text-secondary">{empty}</p>}
      <div data-wrong={error ? true : undefined} className="-mx-4 border-t border-hairline">
        {options.map(({ id, name, detail }) => (
          <CheckRow key={id} name={name} detail={detail} checked={chosen.includes(id)} onChange={(on) => onChange(on ? [...chosen, id] : chosen.filter((one) => one !== id))} />
        ))}
      </div>
      <div id={`${id}-error`} aria-live="polite" className="contents">
        {error && <p className="text-small font-semibold text-fail">{error}</p>}
      </div>
    </div>
  );
}
