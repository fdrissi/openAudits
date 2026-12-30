import { useState } from 'react';
import { request } from '../api/client';
import type { Archive as ArchiveBody, PriorityColour, PriorityRow, SetUp } from '../api/types';
import { CheckRow } from '../parts/CheckRow';
import { ChecklistField } from '../parts/ChecklistField';
import { Choice } from '../parts/Choice';
import { NumberField } from '../parts/NumberField';
import { PriorityMark } from '../parts/PriorityMark';
import { SelectField } from '../parts/SelectField';
import { AddButton, Archive, Editor, RowButton, SetUpPage, useOpened, useSaving, useSetUp, type Opened, type Opener } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { TextField } from '../parts/TextField';
import { NeedsAccess, wholeCompany } from '../parts/WebFrame';
import { choices, priorityDetails, priorityDraft, priorityProblems, type PriorityDraft } from '../setup';
import { useWide } from '../useWide';

export const rulePages = [
  { to: '/rules', label: 'Priorities' },
  { to: '/rules/audits', label: 'Audits', needs: wholeCompany },
  { to: '/rules/fixes', label: 'Fixes', needs: wholeCompany },
  { to: '/rules/reminders', label: 'Reminders', needs: wholeCompany },
  { to: '/rules/fields', label: 'Extra fields' },
  { to: '/rules/tags', label: 'Report tags' },
];

const colours: { value: PriorityColour; name: string }[] = [
  { value: 'red', name: 'Red' },
  { value: 'amber', name: 'Amber' },
  { value: 'blue', name: 'Blue' },
  { value: 'green', name: 'Green' },
  { value: 'grey', name: 'Grey' },
];

export function Priorities() {
  return (
    <NeedsAccess title="Rules" needs={['set_up']}>
      <List />
    </NeedsAccess>
  );
}

// Keeps the line where another row says Default, so that the names stand level in all of them.
const noDefault = '\u00a0';

const daysText = (days: number) => (days === 0 ? 'Same day' : `${days} ${days === 1 ? 'day' : 'days'}`);

function List() {
  const { setUp, problem, setSetUp } = useSetUp();
  const [archived, setArchived] = useState(false);
  const opener = useOpened<PriorityRow>();
  const { opened, note, open } = opener;
  const wide = useWide();
  const rows = setUp?.priorities.filter((row) => row.archived === archived) ?? [];
  const nameOf = (list: { id: string; name: string }[] = [], id: string) => list.find((one) => one.id === id)?.name;

  const checklistOf = (row: PriorityRow) => nameOf(setUp?.checklists, row.checklistId) ?? 'Every checklist';
  const departmentOf = (row: PriorityRow) => nameOf(setUp?.departments, row.departmentId);

  const columns: Column<PriorityRow>[] = [
    {
      name: 'Priority',
      width: 36,
      cell: (row) => (
        <RowButton
          id={row.id}
          name={row.name}
          mark={
            <span className="mr-2 inline-flex align-[-2px]">
              <PriorityMark colour={row.colour} />
            </span>
          }
          detail={
            wide ? (
              row.isDefault ? 'Default' : noDefault
            ) : (
              <>
                {row.isDefault && <span className="block">Default</span>}
                {[checklistOf(row), departmentOf(row)].filter(Boolean).join(', ')}
              </>
            )
          }
          open={row.id === opened?.id}
          onOpen={() => open(row)}
        />
      ),
    },
    {
      name: 'Checklist',
      width: 40,
      // On a phone it stands in the button, right under the name.
      folded: () => null,
      cell: (row) => (
        <>
          <span className="block whitespace-normal wrap-anywhere">{checklistOf(row)}</span>
          <span className="block text-small whitespace-normal wrap-anywhere text-secondary">{departmentOf(row) ?? 'All departments'}</span>
        </>
      ),
    },
    { name: 'Due in', width: 24, number: true, cell: ({ dueInDays }) => daysText(dueInDays) },
  ];

  return (
    <SetUpPage
      title="Rules"
      pages={rulePages}
      problem={problem}
      ready={setUp !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add priority</AddButton>}
      filters={<ShowField what="priorities" archived={archived} onChange={setArchived} />}
      panel={setUp && opened && <PriorityEditor key={opened.id} opened={opened} opener={opener} setUp={setUp} onSaved={setSetUp} />}
    >
      <p className="max-w-[620px] text-secondary">A new action gets its due date from its priority. Anyone can change the date. A checklist with priorities of its own uses only those.</p>
      <Table label="Priorities" columns={columns} rows={rows} rowKey={(row) => row.id} open={opened?.id} empty={archived ? 'Nothing is archived.' : 'No priorities yet.'} />
    </SetUpPage>
  );
}

const shown = ['checklistId', 'name', 'departmentId', 'dueInDays'];

type Props = { opened: Opened<PriorityRow>; opener: Opener<PriorityRow>; setUp: SetUp; onSaved: (setUp: SetUp) => void };

function PriorityEditor({ opened: { id, row }, opener, setUp, onSaved }: Props) {
  const [draft, setDraft] = useState(() => priorityDraft(row));
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const changed = JSON.stringify(draft) !== JSON.stringify(priorityDraft(row));
  const name = draft.name.trim();
  // Each checklist has one default at most, and so have those for every checklist.
  const { checklistId } = priorityDetails(draft);
  const other = setUp.priorities.find((p) => p.id !== id && p.isDefault && !p.archived && p.checklistId === checklistId);

  function change(part: Partial<PriorityDraft>) {
    setDraft({ ...draft, ...part });
    // The same name can be right for another checklist.
    saving.forget(...Object.keys(part), ...(part.checklistId === undefined ? [] : ['name']));
  }

  function save() {
    const found = priorityProblems(draft);
    if (Object.keys(found).length > 0) return saving.refuse('', found);
    return void saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/priorities/${id}`, priorityDetails(draft)));
      opener.close(`${name} saved.`);
    });
  }

  const archive = (archived: boolean) =>
    saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/priorities/${id}/archived`, { archived } satisfies ArchiveBody));
      opener.close(`${name} ${archived ? 'archived' : 'is back'}.`);
    });

  return (
    <Editor
      title={row?.name ?? 'New priority'}
      saving={saving}
      changed={changed}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={save}
      onCancel={() => opener.close()}
      foot={
        row && (
          <Archive what="priority" name={row.name} archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            {row.isDefault && 'New actions have no default priority after this, until you choose another one. '}
            The actions that have this priority keep it. Nobody can choose it for a new one until you bring it back.
          </Archive>
        )
      }
    >
      <ChecklistField setUp={setUp} value={draft.checklistId} error={problems.checklistId} onChange={(checklistId) => change({ checklistId })} />
      <TextField label="Priority" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
      <SelectField
        label="Department"
        options={[{ value: '', label: 'All departments' }, ...choices(setUp.departments, draft.departmentId)]}
        value={draft.departmentId}
        error={problems.departmentId}
        onChange={(departmentId) => change({ departmentId })}
      />
      <NumberField label="Due in days" required whole value={draft.dueInDays} error={problems.dueInDays} onChange={(dueInDays) => change({ dueInDays })} />
      <div role="group" aria-label="Colour" className="flex flex-col gap-2">
        <p aria-hidden="true" className="font-medium">
          Colour
        </p>
        <div className="flex flex-wrap gap-2">
          {colours.map(({ value, name }) => (
            <Choice key={value} chosen={draft.colour === value} onChoose={() => change({ colour: value })}>
              <PriorityMark colour={value} />
              {name}
            </Choice>
          ))}
        </div>
      </div>
      <div className="-mx-4 border-t border-hairline">
        <CheckRow
          name="Default priority"
          detail={draft.isDefault && other ? `Takes over from ${other.name}` : 'Set on every new action until someone changes it'}
          checked={draft.isDefault}
          onChange={(isDefault) => change({ isDefault })}
        />
      </div>
    </Editor>
  );
}
