import { useId, type ComponentProps } from 'react';
import { controlLook, errorId, Field } from './Field';
import { Icon } from './Icon';

type Props = Omit<ComponentProps<'select'>, 'id' | 'className' | 'onChange' | 'children' | 'multiple'> & {
  label: string;
  labelHidden?: boolean;
  options: { value: string; label: string }[];
  error?: string | undefined;
  onChange: (value: string) => void;
};

export function SelectField({ label, labelHidden, options, error, required, onChange, ...select }: Props) {
  const id = useId();
  return (
    <Field id={id} label={label} labelHidden={labelHidden} required={required} error={error}>
      <div className="relative">
        <select
          {...select}
          id={id}
          className={`${controlLook} appearance-none pr-9 pl-3 text-ellipsis`}
          aria-required={required}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? errorId(id) : undefined}
          onChange={(e) => onChange(e.target.value)}
        >
          {options.map((option) => (
            <option key={option.value} value={option.value}>
              {option.label}
            </option>
          ))}
        </select>
        <Icon name="chevron" className="pointer-events-none absolute top-3.5 right-3 text-secondary" />
      </div>
    </Field>
  );
}
