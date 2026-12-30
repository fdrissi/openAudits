import { useState } from 'react';
import { request } from '../api/client';
import type { Archive as ArchiveBody, DepartmentDetails, DepartmentRow, ExtraTimeBy, FixerRow, SetUp } from '../api/types';
import { Choice } from '../parts/Choice';
import { LogoField, sendLogo } from '../parts/LogoField';
import { AddButton, Archive, Editor, RowButton, SetUpPage, useOpened, useSaving, useSetUp, type Opened, type Opener } from '../parts/SetUp';
import { SelectField } from '../parts/SelectField';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { TextField } from '../parts/TextField';
import { NeedsAccess, wholeCompany } from '../parts/WebFrame';
import { counted, hoursText } from '../setup';

export function Departments() {
  return (
    <NeedsAccess title="Departments" needs={wholeCompany}>
      <List />
    </NeedsAccess>
  );
}

function List() {
  const { setUp, problem, setSetUp } = useSetUp();
  const [archived, setArchived] = useState(false);
  const opener = useOpened<DepartmentRow>();
  const { opened, note, open } = opener;
  const rows = setUp?.departments.filter((row) => row.archived === archived) ?? [];

  const columns: Column<DepartmentRow>[] = [
    {
      name: 'Department',
      width: 50,
      cell: (row) => <RowButton id={row.id} name={row.name} detail={row.shortName} open={row.id === opened?.id} onOpen={() => open(row)} />,
    },
    { name: 'Sites', width: 20, number: true, cell: (row) => row.sites.toLocaleString('en-GB') },
    { name: 'Usual hours', width: 30, number: true, cell: hoursText },
  ];

  return (
    <SetUpPage
      title="Departments"
      problem={problem}
      ready={setUp !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add department</AddButton>}
      filters={<ShowField what="departments" archived={archived} onChange={setArchived} />}
      panel={setUp && opened && <DepartmentEditor key={opened.id} opened={opened} opener={opener} fixers={setUp.fixers} onSaved={setSetUp} />}
    >
      <Table label="Departments" columns={columns} rows={rows} rowKey={(row) => row.id} open={opened?.id} empty={archived ? 'Nothing is archived.' : 'No departments yet.'} fits />
    </SetUpPage>
  );
}

const shown = ['name', 'shortName', 'logoId', 'usualStart', 'usualFinish', 'extraTimeBy'];

const extraTime: { value: ExtraTimeBy; label: string }[] = [
  { value: 'admin', label: 'An admin' },
  { value: 'auditor', label: 'The auditor' },
];

const details = (row: DepartmentRow | null): DepartmentDetails => {
  if (!row) return { name: '', shortName: '', usualStart: '', usualFinish: '', extraTimeBy: 'admin', logoId: '', fixerIds: [] };
  const { name, shortName, usualStart, usualFinish, extraTimeBy, logoId, fixerIds } = row;
  return { name, shortName, usualStart, usualFinish, extraTimeBy, logoId, fixerIds };
};

type Props = { opened: Opened<DepartmentRow>; opener: Opener<DepartmentRow>; fixers: FixerRow[]; onSaved: (setUp: SetUp) => void };

function DepartmentEditor({ opened: { id, row }, opener, fixers, onSaved }: Props) {
  const [draft, setDraft] = useState(() => details(row));
  const [logoBytes, setLogoBytes] = useState<ArrayBuffer | null>(null);
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const changed = JSON.stringify(draft) !== JSON.stringify(details(row));
  const logo = { id: draft.logoId, bytes: logoBytes };

  function change(part: Partial<DepartmentDetails>) {
    setDraft({ ...draft, ...part });
    saving.forget(...Object.keys(part));
  }

  const save = () =>
    saving.run(async () => {
      await sendLogo(logo);
      onSaved(await request<SetUp>('PUT', `/api/setup/departments/${id}`, draft));
      opener.close(`${draft.name.trim()} saved.`);
    });

  const archive = (archived: boolean) =>
    saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/departments/${id}/archived`, { archived } satisfies ArchiveBody));
      opener.close(`${draft.name} ${archived ? 'archived' : 'is back'}.`);
    });

  return (
    <Editor
      title={row?.name ?? 'New department'}
      saving={saving}
      changed={changed}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={() => void save()}
      onCancel={() => opener.close()}
      foot={
        row && (
          <Archive what="department" name={row.name} archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            {row.sites === 0 ? 'No site is in it.' : `${counted(row.sites, 'site')} ${row.sites === 1 ? 'stays' : 'stay'} in it, and reports there keep its name and logo.`} It
            cannot be chosen for other sites until you bring it back.
          </Archive>
        )
      }
    >
      <TextField label="Name" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
      <TextField label="Short name" autoComplete="off" value={draft.shortName} error={problems.shortName} onChange={(shortName) => change({ shortName })} />
      <LogoField
        name={draft.name}
        logo={logo}
        hint="Without one, reports show the first letter of the name."
        error={problems.logoId}
        onChange={({ id: logoId, bytes }) => {
          setLogoBytes(bytes);
          change({ logoId });
        }}
      />
      <div className="side-by-side gap-3">
        <TextField label="Usual start time" type="time" value={draft.usualStart} error={problems.usualStart} onChange={(usualStart) => change({ usualStart })} />
        <TextField label="Usual finish time" type="time" value={draft.usualFinish} error={problems.usualFinish} onChange={(usualFinish) => change({ usualFinish })} />
      </div>
      <SelectField
        label="Who approves more time on actions"
        options={extraTime}
        value={draft.extraTimeBy}
        error={problems.extraTimeBy}
        onChange={(extraTimeBy) => change({ extraTimeBy: extraTimeBy as ExtraTimeBy })}
      />
      <Fixers fixers={fixers} chosen={draft.fixerIds} own={id} onChange={(fixerIds) => change({ fixerIds })} />
    </Editor>
  );
}

type FixersProps = { fixers: FixerRow[]; chosen: string[]; own: string; onChange: (fixerIds: string[]) => void };

function Fixers({ fixers, chosen, own, onChange }: FixersProps) {
  const offered = fixers.filter(({ id, archived }) => !archived || chosen.includes(id));
  // A default fixer who moves is no longer the default of where they were.
  const moved = offered.filter((f) => f.isDefault && chosen.includes(f.id) !== (f.departmentId === own));
  return (
    <div role="group" aria-label="Fixers" className="flex flex-col gap-2">
      <span className="font-medium">Fixers</span>
      <p className="text-small text-secondary">{offered.length === 0 ? 'Add people under Fixers first.' : 'Those who are chosen work for this department only.'}</p>
      <div className="flex flex-wrap gap-2 empty:hidden">
        {offered.map(({ id, shownName }) => {
          const here = chosen.includes(id);
          return (
            <Choice key={id} chosen={here} onChoose={() => onChange(here ? chosen.filter((other) => other !== id) : [...chosen, id])}>
              {shownName}
            </Choice>
          );
        })}
      </div>
      <div aria-live="polite">
        {moved.length > 0 && <p className="text-small">{`${moved.map(({ shownName }) => shownName).join(', ')} will no longer be a default fixer. You can set that again under Fixers.`}</p>}
      </div>
    </div>
  );
}
