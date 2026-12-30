import { useEffect, useState } from 'react';
import { useSearchParams } from 'react-router';
import type { FieldChoice, NamedChoice } from '../api/types';
import { counted } from '../setup';
import { Button } from './Button';
import { SearchField } from './SearchField';
import { SelectField } from './SelectField';
import { TextField } from './TextField';

// What a list is narrowed down to, kept in the address, so that the way back and a reload keep it.

export function useAddress() {
  const [search, setSearch] = useSearchParams();
  const changed = (next: Record<string, string>) => {
    // Not the one of this render: the search comes a moment after it was typed.
    const params = new URLSearchParams(location.search);
    for (const [name, value] of Object.entries(next)) {
      if (value) params.set(name, value);
      else params.delete(name);
    }
    return params;
  };
  return {
    search: String(search),
    at: (name: string) => search.get(name) ?? '',
    choose: (next: Record<string, string>) => setSearch(changed(next), { replace: true, preventScrollReset: true }),
    address: (next: Record<string, string>) => ({ search: String(changed(next)) }),
  };
}

const pause = 250;

// Goes into the address when the person stops typing.
export function Search({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  const [typed, setTyped] = useState(value);
  const [known, setKnown] = useState(value);
  const [sent, setSent] = useState(value);
  // The address was changed from somewhere else, such as the menu or the way back.
  if (known !== value) {
    setKnown(value);
    if (value !== sent) {
      setTyped(value);
      setSent(value);
    }
  }
  useEffect(() => {
    if (typed === sent) return;
    const timer = setTimeout(() => {
      setSent(typed);
      onChange(typed);
    }, pause);
    return () => clearTimeout(timer);
  }, [typed]);
  return <SearchField label={label} value={typed} onChange={setTyped} />;
}

type FilterProps = { label: string; all: string; options: NamedChoice[]; value: string; onChange: (value: string) => void };

export function Filter({ label, all, options, value, onChange }: FilterProps) {
  // The last row with it can be gone since it was chosen.
  const chosen = value && !options.some(({ id }) => id === value) ? [{ id: value, name: `Another ${label.toLowerCase()}` }] : [];
  return (
    <div className="max-w-[14rem] min-w-[9rem] flex-1">
      <SelectField label={label} labelHidden options={[{ id: '', name: all }, ...options, ...chosen].map(({ id, name }) => ({ value: id, label: name }))} value={value} onChange={onChange} />
    </div>
  );
}

const own = 'own';
const lastDays = [7, 30, 90];

type DatesProps = { narrow: { days: string; from: string; to: string }; choose: (next: Record<string, string>) => void };

// The last days, or from one day to another.
export function Dates({ narrow: { days, from, to }, choose }: DatesProps) {
  const [open, setOpen] = useState(false);
  const picking = !days && (open || Boolean(from || to));
  const options = [...new Set([...lastDays, ...(Number(days) > 0 ? [Number(days)] : [])])].map((n) => ({ id: String(n), name: `Last ${counted(n, 'day')}` }));
  return (
    <>
      <Filter
        label="Dates"
        all="Any date"
        options={[...options, { id: own, name: 'Choose dates' }]}
        value={picking ? own : days}
        onChange={(value) => {
          setOpen(value === own);
          choose({ days: value === own ? '' : value, from: '', to: '' });
        }}
      />
      {picking && (
        <div className="side-by-side basis-full gap-2 md:basis-[22rem]">
          <div>
            <TextField label="From" type="date" max={to || undefined} value={from} onChange={(from) => choose({ from })} />
          </div>
          <div>
            <TextField label="To" type="date" min={from || undefined} value={to} error={from && to && to < from ? 'Before the first day.' : undefined} onChange={(to) => choose({ to })} />
          </div>
        </div>
      )}
    </>
  );
}

type FieldFiltersProps = { fields: FieldChoice[]; value: (id: string) => string; onChange: (id: string, value: string) => void };

// The extra fields of audits, once somebody asks for them.
export function FieldFilters({ fields, value, onChange }: FieldFiltersProps) {
  const [open, setOpen] = useState(false);
  const set = fields.some(({ id }) => value(id));
  if (fields.length === 0) return null;
  if (!open && !set) {
    return (
      <Button look="text" onClick={() => setOpen(true)}>
        More filters
      </Button>
    );
  }
  return fields.map(({ id, label, type, choices }) =>
    type === 'list' ? (
      <Filter key={id} label={label} all={`${label}: any`} options={choices.map((choice) => ({ id: choice, name: choice }))} value={value(id)} onChange={(value) => onChange(id, value)} />
    ) : (
      <div key={id} className="max-w-56 min-w-52 flex-1">
        <Search label={label} value={value(id)} onChange={(value) => onChange(id, value)} />
      </div>
    ),
  );
}
