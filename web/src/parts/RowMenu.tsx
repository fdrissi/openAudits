import { useId, useState } from 'react';
import { Icon, type IconName } from './Icon';

export type MenuItem = { name: string; icon: IconName; onChoose: () => void };

const width = 264;
const itemHeight = 48;

// What can be done with one row, behind a button at its end. It opens above everything, so that the box of the table
// does not cut it off.
export function RowMenu({ label, items }: { label: string; items: MenuItem[] }) {
  const id = useId();
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);
  return (
    <>
      <button
        type="button"
        id={`${id}-button`}
        popoverTarget={id}
        aria-expanded={place !== null}
        aria-label={label}
        className="grid size-12 place-items-center rounded-control text-secondary"
      >
        <Icon name="more" />
      </button>
      <div
        id={id}
        popover="auto"
        role="group"
        aria-label={label}
        style={{ ...place, width }}
        className="fixed inset-auto m-0 rounded-panel border border-control bg-surface text-ink"
        onBeforeToggle={({ newState }) => {
          if (newState === 'closed') return setPlace(null);
          const button = document.getElementById(`${id}-button`)!.getBoundingClientRect();
          const height = items.length * itemHeight + 2;
          const under = button.bottom + height <= innerHeight;
          setPlace({ left: Math.max(8, button.right - width), top: under ? button.bottom : Math.max(8, button.top - height) });
        }}
      >
        {items.map(({ name, icon, onChoose }) => (
          <button
            key={name}
            type="button"
            popoverTarget={id}
            popoverTargetAction="hide"
            onClick={onChoose}
            className="flex min-h-12 w-full items-center gap-3 border-t border-hairline px-4 text-left font-medium first:border-t-0"
          >
            <Icon name={icon} className="text-secondary" />
            {name}
          </button>
        ))}
      </div>
    </>
  );
}
