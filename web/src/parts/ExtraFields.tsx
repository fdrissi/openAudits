import { useEffect, useRef, useState } from 'react';
import { fieldProblems, filledIn, type Asked, type Typed } from '../fields';
import type { Problems } from '../setup';
import type { LocalField } from '../store/db';
import { SelectField } from './SelectField';
import { TextField } from './TextField';

type Props = { asked: Asked[]; typed: Typed; problems: Problems; onChange: (typed: Typed) => void };

// The extra fields of an audit in a form.
export function ExtraFields({ asked, typed, problems, onChange }: Props) {
  return asked.map(({ id, label, type, choices = [], value, required, refused }) => {
    const field = {
      label,
      required,
      value: typed[id] ?? value,
      error: problems[id] ?? (typed[id] === undefined ? refused : undefined),
      onChange: (value: string) => onChange({ ...typed, [id]: value }),
    };
    if (type === 'list') return <SelectField key={id} {...field} options={[{ value: '', label: 'Not chosen' }, ...choices.map((choice) => ({ value: choice, label: choice }))]} />;
    return <TextField key={id} {...field} autoComplete="off" {...(type === 'number' && { inputMode: 'decimal' })} {...(type === 'email' && { type: 'email' })} />;
  });
}

// The same with what was typed in it. check says whether all of it is right, and otherwise shows what is not.
export function useExtraFields(asked: Asked[], onChange?: (fields: LocalField[]) => void) {
  const [typed, setTyped] = useState<Typed>({});
  const [tries, setTries] = useState(0);
  const box = useRef<HTMLDivElement>(null);
  const problems = fieldProblems(asked, typed);
  useEffect(() => {
    if (tries > 0) box.current?.querySelector<HTMLElement>('[aria-invalid=true]')?.focus();
  }, [tries]);
  const right = Object.keys(problems).length === 0;
  return {
    fields: asked.length > 0 && (
      <div ref={box} className="flex flex-col gap-4">
        <ExtraFields
          asked={asked}
          typed={typed}
          problems={tries > 0 ? problems : {}}
          onChange={(typed) => {
            setTyped(typed);
            onChange?.(filledIn(asked, typed));
          }}
        />
      </div>
    ),
    filled: filledIn(asked, typed),
    right,
    check() {
      if (!right) setTries(tries + 1);
      return right;
    },
  };
}
