import { useState, type ComponentProps } from 'react';
import { TextField } from './TextField';

type Props = Omit<ComponentProps<typeof TextField>, 'value' | 'onChange' | 'type'> & { value: number | null; whole?: boolean; onChange: (value: number | null) => void };

const read = (text: string) => (/\d/.test(text) ? Number(text.replace(',', '.')) : null);

// A number that may be left empty. Only what can be part of a number gets in, and a number that is half typed, such
// as "-" or "2.", stays as it is typed.
export function NumberField({ value, whole = false, onChange, ...rest }: Props) {
  const [typed, setTyped] = useState('');
  const text = read(typed) === value ? typed : String(value ?? '');
  return (
    <TextField
      {...rest}
      inputMode={whole ? 'numeric' : 'text'}
      autoComplete="off"
      value={text}
      onChange={(next) => {
        const kept = whole ? next.replace(/\D/g, '').slice(0, 3) : next.replace(/[^\d.,-]/g, '').replace(/(?!^)-/g, '').replace(/([.,].*)[.,]/g, '$1').slice(0, 12);
        setTyped(kept);
        onChange(read(kept));
      }}
    />
  );
}
