import { SelectField } from './SelectField';

type Props = { what: string; archived: boolean; onChange: (archived: boolean) => void };

// Archived ones are out of the way until somebody looks for them.
export function ShowField({ what, archived, onChange }: Props) {
  return (
    <div className="w-full md:w-50">
      <SelectField
        label={`Which ${what}`}
        labelHidden
        options={[
          { value: 'in use', label: 'In use' },
          { value: 'archived', label: 'Archived' },
        ]}
        value={archived ? 'archived' : 'in use'}
        onChange={(value) => onChange(value === 'archived')}
      />
    </div>
  );
}
