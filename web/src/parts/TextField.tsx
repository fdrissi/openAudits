import { useId, type ComponentProps } from 'react';
import { controlLook, errorId, Field } from './Field';

type Props = Omit<ComponentProps<'input'>, 'id' | 'className' | 'onChange'> & {
  label: string;
  labelHidden?: boolean;
  error?: string | undefined;
  onChange: (value: string) => void;
};

export function TextField({ label, labelHidden, error, required, onChange, ...input }: Props) {
  const id = useId();
  return (
    <Field id={id} label={label} labelHidden={labelHidden} required={required} error={error}>
      <input
        {...input}
        id={id}
        className={`${controlLook} px-3`}
        aria-required={required}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? errorId(id) : undefined}
        onChange={(e) => onChange(e.target.value)}
      />
    </Field>
  );
}
