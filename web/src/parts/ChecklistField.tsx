import type { SetUp } from '../api/types';
import { may } from '../companies';
import { useSession } from '../session';
import { choices, every } from '../setup';
import { SelectField } from './SelectField';

type Props = { setUp: SetUp; value: string; error: string | undefined; onChange: (checklistId: string) => void };

// The checklist that something of the rules is for, or every one, which only somebody with access to everything sets.
export function ChecklistField({ setUp, value, error, onChange }: Props) {
  const { me } = useSession();
  return (
    <SelectField
      label="Checklist"
      required
      options={[...(value ? [] : [{ value: '', label: 'Pick a checklist' }]), ...(may(me, 'everywhere') || value === every ? [{ value: every, label: 'Every checklist' }] : []), ...choices(setUp.checklists, value)]}
      value={value}
      error={error}
      onChange={onChange}
    />
  );
}
