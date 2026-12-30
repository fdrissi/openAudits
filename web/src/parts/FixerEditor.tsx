import { useState } from 'react';
import { request } from '../api/client';
import type { Archive as ArchiveBody, FixerRow, SetUp } from '../api/types';
import { may } from '../companies';
import { useSession } from '../session';
import { choices, counted, fixerDetails, fixerDraft, type FixerDraft } from '../setup';
import { CheckRow } from './CheckRow';
import { SelectField } from './SelectField';
import { Archive, Editor, useSaving, type Opened, type Opener } from './SetUp';
import { TextField } from './TextField';

const shown = ['userId', 'name', 'email', 'cc', 'departmentId'];

type Props = { opened: Opened<FixerRow>; opener: Opener<FixerRow>; setUp: SetUp; contact?: boolean; onSaved: (setUp: SetUp) => void };

// contact is for the page of people without a login: then there is no person to choose.
export function FixerEditor({ opened: { id, row }, opener, setUp, contact = false, onSaved }: Props) {
  const { people, me } = useSession();
  const what = contact ? 'contact' : 'fixer';
  const [draft, setDraft] = useState(() => fixerDraft(row));
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const changed = JSON.stringify(draft) !== JSON.stringify(fixerDraft(row));
  const outside = draft.userId === '';
  const name = outside ? draft.name.trim() : (people.find((person) => person.id === draft.userId)?.name ?? row?.shownName ?? '');
  // Each department has one default fixer at most, and so have all of them together.
  const other = setUp.fixers.find((f) => f.id !== id && f.isDefault && !f.archived && f.departmentId === draft.departmentId);

  function change(part: Partial<FixerDraft>) {
    setDraft({ ...draft, ...part });
    saving.forget(...Object.keys(part));
  }

  const save = () =>
    saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/fixers/${id}`, fixerDetails(draft)));
      opener.close(`${name} saved.`);
    });

  const archive = (archived: boolean) =>
    saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/fixers/${id}/archived`, { archived } satisfies ArchiveBody));
      opener.close(`${name} ${archived ? 'archived' : 'is back'}.`);
    });

  return (
    <Editor
      title={row?.shownName ?? `New ${what}`}
      saving={saving}
      changed={changed}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={() => void save()}
      onCancel={() => opener.close()}
      foot={
        row && (
          <Archive what={what} name={row.shownName} archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            {row.openActions > 0 && `${counted(row.openActions, 'open action')} ${row.openActions === 1 ? 'stays' : 'stay'} with this ${what}. `}
            {`Nobody can choose this ${what} for a site until you bring them back.`}
          </Archive>
        )
      }
    >
      {!contact && (
        <SelectField
          label="Person"
          options={[{ value: '', label: 'Someone outside the team' }, ...people.map((person) => ({ value: person.id, label: person.name }))]}
          value={draft.userId}
          error={problems.userId}
          onChange={(userId) => change({ userId, name: '', email: '' })}
        />
      )}
      {outside && (
        <>
          <TextField label="Full name" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
          <TextField label="Email" required type="email" autoCapitalize="none" autoComplete="off" value={draft.email} error={problems.email} onChange={(email) => change({ email })} />
        </>
      )}
      <TextField
        label="Cc emails"
        autoCapitalize="none"
        autoComplete="off"
        spellCheck={false}
        placeholder="Emails, with commas between"
        value={draft.cc}
        error={problems.cc}
        onChange={(cc) => change({ cc })}
      />
      <SelectField
        label="Department"
        options={[
          { value: '', label: may(me, 'add_sites') || row?.departmentId === '' ? 'All departments' : 'Pick a department' },
          ...choices(setUp.departments.filter(({ id, yours }) => yours || id === row?.departmentId), draft.departmentId),
        ]}
        value={draft.departmentId}
        error={problems.departmentId}
        onChange={(departmentId) => change({ departmentId })}
      />
      <div className="-mx-4 border-t border-hairline">
        <CheckRow
          name="Approval required"
          detail="A manager checks each action before it closes"
          checked={draft.approvalRequired}
          onChange={(approvalRequired) => change({ approvalRequired })}
        />
        <CheckRow
          name="Default fixer"
          detail={
            draft.isDefault && other
              ? `Takes over from ${other.shownName}`
              : `Filled in on every new action ${draft.departmentId ? 'in this department ' : ''}without a usual fixer`
          }
          checked={draft.isDefault}
          onChange={(isDefault) => change({ isDefault })}
        />
      </div>
    </Editor>
  );
}
