import { useId, type ComponentProps } from 'react';
import { errorId, Field } from './Field';

type Props = Omit<ComponentProps<'textarea'>, 'id' | 'className' | 'onChange'> & {
  label: string;
  error?: string | undefined;
  onChange: (value: string) => void;
};

export function TextArea({ label, error, required, onChange, rows = 2, ...textarea }: Props) {
  const id = useId();
  return (
    <Field id={id} label={label} required={required} error={error}>
      <textarea
        {...textarea}
        id={id}
        rows={rows}
        className="w-full rounded-control border border-control bg-surface px-3 py-2 text-ink aria-invalid:border-fail"
        aria-required={required}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? errorId(id) : undefined}
        onChange={(e) => onChange(e.target.value)}
      />
    </Field>
  );
}
