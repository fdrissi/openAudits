import { useState } from 'react';
import { accessGiven, accessText, ruleText, rulesOf } from '../access';
import { request } from '../api/client';
import type { ArchiveRev, PeopleSetUp, RoleRow, RoleType } from '../api/types';
import { CheckList } from '../parts/CheckList';
import { ConfirmChange } from '../parts/ConfirmChange';
import { Notice } from '../parts/Notice';
import { peoplePages, usePeopleSetUp } from '../parts/PeopleSetUp';
import { SelectField } from '../parts/SelectField';
import { AddButton, Archive, ClosedPanel, Editor, RowButton, SetUpPage, useOpened, useSaving, type Opened, type Opener } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { TextArea } from '../parts/TextArea';
import { TextField } from '../parts/TextField';
import { NeedsAccess } from '../parts/WebFrame';
import { picksChanged, roleDraft, saveRole, startingRules, type RoleDraft } from '../people';
import { counted } from '../setup';

const shown = ['name', 'type', 'description', 'ruleIds'];

const types: { value: RoleType; label: string }[] = [
  { value: 'auditor', label: 'Auditor' },
  { value: 'admin', label: 'Admin' },
];

export function Roles() {
  return (
    <NeedsAccess title="Roles" needs={['manage_people']}>
      <List />
    </NeedsAccess>
  );
}

function List() {
  const { known, problem, reload } = usePeopleSetUp();
  const [archived, setArchived] = useState(false);
  const opener = useOpened<RoleRow>();
  const { opened, note, open } = opener;
  const typeText = ({ type }: RoleRow) => types.find(({ value }) => value === type)?.label;

  const columns: Column<RoleRow>[] = [
    { name: 'Role', width: 60, cell: (row) => <RowButton id={row.id} name={row.name} detail={row.description} open={row.id === opened?.id} onOpen={() => open(row)} /> },
    { name: 'Type', width: 20, cell: typeText },
    { name: 'People', width: 20, number: true, cell: ({ people }) => people.toLocaleString('en-GB') },
  ];

  return (
    <SetUpPage
      title="Roles"
      pages={peoplePages}
      problem={problem}
      ready={known !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add role</AddButton>}
      filters={<ShowField what="roles" archived={archived} onChange={setArchived} />}
      panel={
        known &&
        opened &&
        (opened.row && !opened.row.yours ? (
          <ClosedPanel key={opened.id} title={opened.row.name} onClose={() => opener.close()}>
            <p>{given(known, opened.row.ruleIds)}</p>
            <p>You cannot change this role. It gives more than you may do yourself, or it is your own role, or somebody who has it may do more.</p>
          </ClosedPanel>
        ) : (
          <RoleEditor key={opened.id} opened={opened} opener={opener} known={known} onChanged={reload} />
        ))
      }
    >
      <p className="text-small text-secondary">A role says what somebody may do. Every person has one, and it is made of access rules.</p>
      <Table
        label="Roles"
        columns={columns}
        rows={known?.roles.filter((role) => role.archived === archived) ?? []}
        rowKey={(row) => row.id}
        open={opened?.id}
        empty={archived ? 'Nothing is archived.' : 'No roles yet.'}
        fits
      />
    </SetUpPage>
  );
}

// What somebody with these rules can do, in one sentence.
const given = (known: PeopleSetUp, ruleIds: string[]) => accessText('Somebody with this role', accessGiven(rulesOf(known.rules, { ruleIds })), known);

type Props = { opened: Opened<RoleRow>; opener: Opener<RoleRow>; known: PeopleSetUp; onChanged: () => void };

function RoleEditor({ opened: { id, row }, opener, known, onChanged }: Props) {
  const [before] = useState(() => roleDraft(row));
  const [draft, setDraft] = useState(before);
  // The rules follow the type until somebody picks them.
  const [picked, setPicked] = useState(row !== null);
  const [asking, setAsking] = useState(false);
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const changed = JSON.stringify(draft) !== JSON.stringify(before);
  const people = row?.people ?? 0;

  function change(part: Partial<RoleDraft>) {
    setDraft({ ...draft, ...part });
    saving.forget(...Object.keys(part));
  }

  const send = () =>
    saving.run(async () => {
      const saved = await request<RoleRow>('PUT', `/api/roles/${id}`, saveRole(draft, row));
      onChanged();
      opener.close(`${saved.name} saved.`);
    });

  const archive = (archived: boolean) =>
    saving.run(async () => {
      await request<RoleRow>('PUT', `/api/roles/${id}/archived`, { archived, rev: row!.rev + 1 } satisfies ArchiveRev);
      onChanged();
      opener.close(`${row!.name} ${archived ? 'archived' : 'is back'}.`);
    });

  function cancel() {
    if (saving.tried) onChanged();
    opener.close();
  }

  return (
    <Editor
      title={row?.name ?? 'New role'}
      saving={saving}
      changed={changed}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={() => (people > 0 && picksChanged(draft.ruleIds, before.ruleIds) ? setAsking(true) : void send())}
      onCancel={cancel}
      foot={
        row && (
          <Archive what="role" name={row.name} archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            Nobody can be given this role until you bring it back.
          </Archive>
        )
      }
    >
      <TextField label="Name" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
      <SelectField
        label="Type"
        required
        options={[...(draft.type ? [] : [{ value: '', label: 'Choose' }]), ...types]}
        value={draft.type}
        error={problems.type}
        onChange={(value) => {
          const type = value as RoleType;
          change(picked ? { type } : { type, ruleIds: startingRules(known.roles, type) });
        }}
      />
      <TextArea label="Description" value={draft.description} error={problems.description} onChange={(description) => change({ description })} />
      <CheckList
        label="Access rules in this role"
        options={known.rules.filter((rule) => !rule.archived || before.ruleIds.includes(rule.id)).map((rule) => ({ id: rule.id, name: rule.name, detail: ruleText(rule, known) }))}
        chosen={draft.ruleIds}
        error={problems.ruleIds}
        empty="There are no access rules yet."
        onChange={(ruleIds) => {
          setPicked(true);
          change({ ruleIds });
        }}
      />
      <Notice>{draft.ruleIds.length > 0 ? given(known, draft.ruleIds) : 'Choose a rule to see here what this role gives.'}</Notice>
      {asking && (
        <ConfirmChange title={`Change what ${counted(people, 'person', 'people')} may do?`} onClose={() => setAsking(false)} onSave={() => void send()}>
          <p>{`${counted(people, 'person has', 'people have')} this role. It counts for them from the next thing that they do.`}</p>
          <p>{given(known, draft.ruleIds)}</p>
        </ConfirmChange>
      )}
    </Editor>
  );
}
