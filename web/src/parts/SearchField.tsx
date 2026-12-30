import { Icon } from './Icon';

// onEnter chooses the only one that is found.
type Props = { id?: string; label: string; value: string; onChange: (value: string) => void; onEnter?: () => void };

export function SearchField({ id, label, value, onChange, onEnter }: Props) {
  return (
    <label className="flex h-12 items-center gap-2 rounded-control border border-control bg-surface px-4 text-secondary has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-link">
      <Icon name="search" />
      <input
        id={id}
        type="search"
        aria-label={label}
        placeholder={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== 'Enter' || e.nativeEvent.isComposing) return;
          // It would save the form around it.
          if (e.currentTarget.form) e.preventDefault();
          onEnter?.();
        }}
        className="h-11 min-w-0 flex-1 text-ink outline-none"
      />
    </label>
  );
}
