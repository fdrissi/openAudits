import type { ReactNode } from 'react';
import { Icon } from './Icon';

type Props = { chosen: boolean; onChoose: () => void; children: ReactNode };

// One of a few choices side by side.
export function Choice({ chosen, onChoose, children }: Props) {
  return (
    <button
      type="button"
      aria-pressed={chosen}
      onClick={onChoose}
      className="flex min-h-12 items-center justify-center gap-2 rounded-control border border-control bg-surface px-3 font-medium aria-pressed:border-link aria-pressed:bg-tint aria-pressed:text-link"
    >
      {children}
    </button>
  );
}

// One of a list of things to choose from, over the full width.
export function ChoiceRow({ chosen, onChoose, name, children }: Props & { name: string }) {
  return (
    <button
      type="button"
      aria-pressed={chosen}
      onClick={onChoose}
      className="flex min-h-12 w-full items-center justify-between gap-3 border-t border-hairline bg-surface px-4 py-2 text-left first:border-t-0 aria-pressed:bg-tint"
    >
      <span className="min-w-0">
        <span className="block font-semibold break-words">{name}</span>
        <span className="block text-small text-secondary">{children}</span>
      </span>
      {chosen && <Icon name="pass" className="text-link" />}
    </button>
  );
}
