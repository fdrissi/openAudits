import { useId, useState } from 'react';
import { matches } from '../search';
import { Choice } from './Choice';
import { SearchField } from './SearchField';

// words are what else it can be found by.
export type Option = { id: string; name: string; words: string };

type Props = { label: string; many: string; options: Option[]; chosen: string[]; required?: boolean; error?: string | undefined; empty: string; onChange: (ids: string[]) => void };

// How many show that are not chosen.
const most = 12;

// Buttons where any number can be on. The ones that are on always show, whatever the search says.
export function Picker({ label, many, options, chosen, required = false, error, empty, onChange }: Props) {
  const [search, setSearch] = useState('');
  const id = useId();
  const on = new Set(chosen);
  const found = options.filter((option) => !on.has(option.id) && matches(search, option.name, option.words));
  const only = () => {
    const [one, ...others] = search.trim() ? options.filter((option) => matches(search, option.name, option.words)) : [];
    if (one && others.length === 0 && !on.has(one.id)) onChange([...chosen, one.id]);
  };
  const offered = new Set(found.slice(0, most).map((option) => option.id));
  return (
    <div role="group" aria-labelledby={id} aria-describedby={error ? `${id}-error` : undefined} data-wrong={error ? true : undefined} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4">
        <p id={id} className="font-medium">
          {label}
          {required && (
            <span aria-hidden="true" className="text-fail">
              {' *'}
            </span>
          )}
        </p>
        <span aria-live="polite" className="text-small text-secondary">
          {chosen.length > 0 && `${chosen.length} chosen`}
        </span>
      </div>
      {options.length > 0 && <SearchField label={`Search ${many}`} value={search} onChange={setSearch} onEnter={only} />}
      <div className="flex flex-wrap gap-2">
        {options
          .filter((option) => on.has(option.id) || offered.has(option.id))
          .map((option) => (
            <Choice key={option.id} chosen={on.has(option.id)} onChoose={() => onChange(on.has(option.id) ? chosen.filter((one) => one !== option.id) : [...chosen, option.id])}>
              <span className="min-w-0 py-1 text-left wrap-anywhere">{option.name}</span>
            </Choice>
          ))}
      </div>
      <p aria-live="polite" className="text-small text-secondary empty:hidden">
        {options.length === 0
          ? empty
          : found.length > most
            ? `${most} of ${found.length.toLocaleString('en-GB')} ${many} show. Search to find the others.`
            : search && found.length === 0
              ? `No other ${many} match that search.`
              : ''}
      </p>
      <div id={`${id}-error`} aria-live="polite" className="contents">
        {error && <p className="text-small font-semibold text-fail">{error}</p>}
      </div>
    </div>
  );
}
