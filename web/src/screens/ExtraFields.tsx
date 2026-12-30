import { useState } from 'react';
import { request } from '../api/client';
import type { Archive as ArchiveBody, ExtraFieldRow, FieldType, SetUp } from '../api/types';
import { may } from '../companies';
import { CheckRow } from '../parts/CheckRow';
import { ChecklistField } from '../parts/ChecklistField';
import { SelectField } from '../parts/SelectField';
import { AddButton, Archive, Editor, RowButton, SetUpPage, useOpened, useSaving, useSetUp, type Opened, type Opener } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { TextField } from '../parts/TextField';
import { NeedsAccess } from '../parts/WebFrame';
import { fieldDetails, fieldDraft, fieldFormProblems, typeNames, type FieldDraft } from '../ruleForms';
import { useSession } from '../session';
import { choices, departmentName } from '../setup';
import { rulePages } from './Priorities';

export function ExtraFields() {
  return (
    <NeedsAccess title="Rules" needs={['set_up']}>
      <List />
    </NeedsAccess>
  );
}

const checklistOf = (setUp: SetUp | null, { checklistId }: { checklistId: string }) => setUp?.checklists.find(({ id }) => id === checklistId)?.name ?? 'Every checklist';

function List() {
  const { setUp, problem, setSetUp } = useSetUp();
  const [archived, setArchived] = useState(false);
  const opener = useOpened<ExtraFieldRow>();
  const { opened, note, open } = opener;
  const rows = setUp?.extraFields.filter((row) => row.archived === archived) ?? [];
  const placeOf = (row: ExtraFieldRow) => departmentName(setUp?.departments ?? [], row.departmentId);
  const typeOf = ({ type, choices }: ExtraFieldRow) => (type === 'list' ? choices.join(', ') : typeNames[type]);

  const columns: Column<ExtraFieldRow>[] = [
    {
      name: 'Field',
      width: 38,
      cell: (row) => (
        <RowButton
          id={row.id}
          name={row.label}
          detail={[row.required ? 'Required' : 'Not required', row.inList && 'shown in the audit list'].filter(Boolean).join(', ')}
          open={row.id === opened?.id}
          onOpen={() => open(row)}
        />
      ),
    },
    {
      name: 'Checklist',
      width: 34,
      folded: (row) => `${checklistOf(setUp, row)}, ${placeOf(row)}`,
      cell: (row) => (
        <>
          <span className="block whitespace-normal wrap-anywhere">{checklistOf(setUp, row)}</span>
          <span className="block text-small whitespace-normal wrap-anywhere text-secondary">{placeOf(row)}</span>
        </>
      ),
    },
    { name: 'Type', width: 28, cell: (row) => <span className="line-clamp-3 whitespace-normal wrap-anywhere">{typeOf(row)}</span>, folded: (row) => <span className="line-clamp-3">{typeOf(row)}</span> },
  ];

  return (
    <SetUpPage
      title="Rules"
      pages={rulePages}
      problem={problem}
      ready={setUp !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add extra field</AddButton>}
      filters={<ShowField what="extra fields" archived={archived} onChange={setArchived} />}
      panel={setUp && opened && <FieldEditor key={opened.id} opened={opened} opener={opener} setUp={setUp} onSaved={setSetUp} />}
    >
      <p className="max-w-[620px] text-secondary">Extra questions about the audit itself, filled in when it starts. An audit keeps the ones it started with.</p>
      <Table label="Extra fields" columns={columns} rows={rows} rowKey={(row) => row.id} open={opened?.id} empty={archived ? 'Nothing is archived.' : 'No extra fields yet.'} />
    </SetUpPage>
  );
}

const shown = ['checklistId', 'departmentId', 'name', 'label', 'type', 'choices'];

type Props = { opened: Opened<ExtraFieldRow>; opener: Opener<ExtraFieldRow>; setUp: SetUp; onSaved: (setUp: SetUp) => void };

function FieldEditor({ opened: { id, row }, opener, setUp, onSaved }: Props) {
  const { me } = useSession();
  const everywhere = may(me, 'everywhere');
  const [draft, setDraft] = useState(() => fieldDraft(row));
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const label = draft.label.trim();

  function change(part: Partial<FieldDraft>) {
    setDraft({ ...draft, ...part });
    saving.forget(...Object.keys(part));
  }

  function save() {
    const found = fieldFormProblems(draft);
    if (Object.keys(found).length > 0) return saving.refuse('', found);
    return void saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/fields/${id}`, fieldDetails(draft)));
      opener.close(`${label} saved.`);
    });
  }

  const archive = (archived: boolean) =>
    saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/fields/${id}/archived`, { archived } satisfies ArchiveBody));
      opener.close(`${label} ${archived ? 'archived' : 'is back'}.`);
    });

  return (
    <Editor
      title={row?.label ?? 'New extra field'}
      saving={saving}
      changed={JSON.stringify(draft) !== JSON.stringify(fieldDraft(row))}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={save}
      onCancel={() => opener.close()}
      foot={
        row && (
          <Archive what="extra field" name={row.label} archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            New audits do not ask for it any more. The audits that have it keep it, and you can bring it back.
          </Archive>
        )
      }
    >
      <ChecklistField setUp={setUp} value={draft.checklistId} error={problems.checklistId} onChange={(checklistId) => change({ checklistId })} />
      <TextField label="Field name" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
      <div className="flex flex-col gap-2">
        <TextField label="Label" required autoComplete="off" value={draft.label} error={problems.label} onChange={(label) => change({ label })} />
        <p className="text-small text-secondary">The label is what people see when they start an audit.</p>
      </div>
      <SelectField
        label="Type"
        required
        options={[...(draft.type ? [] : [{ value: '', label: 'Pick a type' }]), ...Object.entries(typeNames).map(([value, label]) => ({ value, label }))]}
        value={draft.type}
        error={problems.type}
        onChange={(type) => change({ type: type as FieldType | '' })}
      />
      {draft.type === 'list' && (
        <div className="flex flex-col gap-2">
          <TextField label="Choices" required autoComplete="off" value={draft.choices} error={problems.choices} onChange={(choices) => change({ choices })} />
          <p className="text-small text-secondary">Put a comma between choices.</p>
        </div>
      )}
      <SelectField
        label="Department"
        options={[...(everywhere || row?.departmentId === '' ? [{ value: '', label: 'All departments' }] : draft.departmentId ? [] : [{ value: '', label: 'Pick a department' }]), ...choices(setUp.departments, draft.departmentId)]}
        value={draft.departmentId}
        error={problems.departmentId}
        onChange={(departmentId) => change({ departmentId })}
      />
      <div className="-mx-4 border-t border-hairline *:last:border-b-0">
        <CheckRow name="Show in the audit list" detail="And as a filter on Reports" checked={draft.inList} onChange={(inList) => change({ inList })} />
        <CheckRow name="Required" detail="An audit cannot start without it" checked={draft.required} onChange={(required) => change({ required })} />
      </div>
    </Editor>
  );
}
