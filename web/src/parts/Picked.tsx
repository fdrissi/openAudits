import { useRef, useState } from 'react';
import { ApiError } from '../api/client';

// The rows of a list that are chosen for something. They stay chosen on every page of the list and with other filters,
// until they are left out. shown is what the list is narrowed down to, loaded are the ones that can be chosen on the
// pages so far, and more says that there are others. ask gets all of them from the server.
export function usePicked(shown: string, loaded: string[], more: boolean, ask: () => Promise<string[]>) {
  const [ids, setIds] = useState<ReadonlySet<string>>(new Set());
  // All of a list, also those that are not loaded yet.
  const [every, setEvery] = useState<{ shown: string; ids: string[] } | null>(null);
  // The loaded ones are ticked at once, while the server still says which others there are. What somebody leaves out
  // meanwhile stays out.
  const [coming, setComing] = useState(false);
  const leftOut = useRef<{ every: boolean; ids: Set<string> }>({ every: false, ids: new Set() });
  const [problem, setProblem] = useState('');
  const known = every?.shown === shown ? [...new Set([...every.ids, ...loaded])] : more ? null : loaded;
  const set = (some: string[], on: boolean) => {
    setProblem('');
    for (const id of some) {
      if (on) leftOut.current.ids.delete(id);
      else leftOut.current.ids.add(id);
    }
    setIds((ids) => (on ? new Set([...ids, ...some]) : new Set([...ids].filter((id) => !some.includes(id)))));
  };
  return {
    ids,
    problem,
    set,
    clear: () => {
      setProblem('');
      leftOut.current.every = true;
      setIds(new Set());
    },
    all: (coming && loaded.every((id) => ids.has(id))) || (known !== null && known.length > 0 && known.every((id) => ids.has(id))),
    async setAll(on: boolean) {
      if (coming) return;
      if (known && !on) return set(known, false);
      setComing(true);
      leftOut.current = { every: false, ids: new Set() };
      set(loaded, true);
      try {
        const found = await ask();
        setEvery({ shown, ids: found });
        const { every, ids } = leftOut.current;
        if (!every) set(found.filter((id) => !ids.has(id)), true);
      } catch (error) {
        if (!(error instanceof ApiError)) throw error;
        setProblem(error.message);
      }
      setComing(false);
    },
  };
}

type TickProps = { label: string; checked: boolean; some?: boolean; onChange: (on: boolean) => void };

export function Tick({ label, checked, some = false, onChange }: TickProps) {
  return (
    <label className="grid size-12 cursor-pointer place-items-center">
      <input
        type="checkbox"
        aria-label={label}
        checked={checked}
        ref={(box) => {
          if (box) box.indeterminate = some && !checked;
        }}
        onChange={(e) => onChange(e.target.checked)}
        className="size-6 accent-edge"
      />
    </label>
  );
}
