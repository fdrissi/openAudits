import { useState } from 'react';
import type { OccurrenceView } from '../api/types';
import { dayText } from '../dates';
import { useMoving, type Moved } from '../moving';
import { choicesOf } from '../occurrence';
import { useSession } from '../session';
import { Button } from './Button';
import { Notice } from './Notice';
import { SelectField } from './SelectField';

type Props = Moved & { one: OccurrenceView; onCancel: () => void };

// Gives one planned audit to another person.
export function HandForm({ one, onCancel, ...moved }: Props) {
  const { me, people } = useSession();
  const moving = useMoving(one, moved);
  const [person, setPerson] = useState('');
  return (
    <form
      noValidate
      className="flex flex-col gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (person) void moving.move('person', { personId: person });
        else moving.setWrong('Pick a person.');
      }}
    >
      <SelectField
        label="Who does it"
        required
        autoFocus
        options={[{ value: '', label: 'Pick a person' }, ...choicesOf(one, people, me.id)]}
        value={person}
        error={moving.wrong}
        onChange={(person) => {
          moving.setWrong('');
          setPerson(person);
        }}
      />
      <p className="text-small text-secondary">{`Only ${dayText(one.day)} at ${one.siteName} changes. The schedule stays as it is.`}</p>
      <Notice look="problem">{moving.note}</Notice>
      <Button type="submit" aria-disabled={moving.busy}>
        {one.may.includes('cover') ? 'Cover this day' : 'Hand over'}
      </Button>
      <Button look="secondary" onClick={onCancel}>
        Back
      </Button>
    </form>
  );
}
