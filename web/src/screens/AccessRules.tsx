import { useState } from 'react';
import { parts, permissions, ruleText } from '../access';
import { request } from '../api/client';
import type { ArchiveRev, PeopleSetUp, RuleDetails, RuleKind, RuleRow } from '../api/types';
import { CheckList } from '../parts/CheckList';
import { ConfirmChange } from '../parts/ConfirmChange';
import { peoplePages, placeOptions, usePeopleSetUp } from '../parts/PeopleSetUp';
import { Picker } from '../parts/Picker';
import { SelectField } from '../parts/SelectField';
import { AddButton, Archive, ClosedPanel, Editor, RowButton, SetUpPage, useOpened, useSaving, type Opened, type Opener } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { TextField } from '../parts/TextField';
import { NeedsAccess } from '../parts/WebFrame';
import { picksChanged, ruleDraft, saveRule } from '../people';
import { counted } from '../setup';

const shown = ['name', 'kind', 'parts', 'permissions', 'departmentIds', 'siteIds', 'checklistIds'];

const kinds: { value: RuleKind; label: string }[] = [
  { value: 'places', label: 'Departments, sites and checklists' },
  { value: 'parts', label: 'App, set up and results' },
  { value: 'permissions', label: 'Group of permissions' },
];

export function AccessRules() {
  return (
    <NeedsAccess title="Access rules" needs={['manage_people']}>
      <List />
    </NeedsAccess>
  );
}

function List() {
  const { known, problem, reload } = usePeopleSetUp();
  const [archived, setArchived] = useState(false);
  const opener = useOpened<RuleRow>();
  const { opened, note, open } = opener;

  const columns: Column<RuleRow>[] = [
    { name: 'Access rule', width: 40, cell: (row) => <RowButton id={row.id} name={row.name} open={row.id === opened?.id} onOpen={() => open(row)} /> },
    { name: 'Covers', width: 60, cell: (row) => <span className="line-clamp-3 whitespace-normal">{ruleText(row, known!)}</span> },
  ];

  return (
    <SetUpPage
      title="Access rules"
      pages={peoplePages}
      problem={problem}
      ready={known !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add access rule</AddButton>}
      filters={<ShowField what="access rules" archived={archived} onChange={setArchived} />}
      panel={
        known &&
        opened &&
        (opened.row && !opened.row.yours ? (
          <ClosedPanel key={opened.id} title={opened.row.name} onClose={() => opener.close()}>
            <p>{`${ruleText(opened.row, known)}.`}</p>
            <p>You cannot change this rule. It gives more than you may do yourself, or it is in your own role or in the role of somebody who may do more.</p>
          </ClosedPanel>
        ) : (
          <RuleEditor key={opened.id} opened={opened} opener={opener} known={known} onChanged={reload} />
        ))
      }
    >
      <p className="text-small text-secondary">An access rule is one piece of what somebody may do, or where. It can be in several roles, and the rules of a role add up.</p>
      <Table
        label="Access rules"
        columns={columns}
        rows={known?.rules.filter((rule) => rule.archived === archived) ?? []}
        rowKey={(row) => row.id}
        open={opened?.id}
        empty={archived ? 'Nothing is archived.' : 'No access rules yet.'}
        fits
      />
    </SetUpPage>
  );
}

type Props = { opened: Opened<RuleRow>; opener: Opener<RuleRow>; known: PeopleSetUp; onChanged: () => void };

function RuleEditor({ opened: { id, row }, opener, known, onChanged }: Props) {
  const [before] = useState(() => ruleDraft(row));
  const [draft, setDraft] = useState(before);
  const [asking, setAsking] = useState(false);
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const changed = JSON.stringify(draft) !== JSON.stringify(before);
  const people = row?.people ?? 0;
  const covers = (rule: RuleDetails) => [rule.kind, ...rule.parts, ...rule.permissions, ...rule.departmentIds, ...rule.siteIds, ...rule.checklistIds];

  function change(part: Partial<RuleDetails>) {
    setDraft({ ...draft, ...part });
    saving.forget(...Object.keys(part));
  }

  const send = () =>
    saving.run(async () => {
      const saved = await request<RuleRow>('PUT', `/api/access-rules/${id}`, saveRule(draft, row));
      onChanged();
      opener.close(`${saved.name} saved.`);
    });

  const archive = (archived: boolean) =>
    saving.run(async () => {
      await request<RuleRow>('PUT', `/api/access-rules/${id}/archived`, { archived, rev: row!.rev + 1 } satisfies ArchiveRev);
      onChanged();
      opener.close(`${row!.name} ${archived ? 'archived' : 'is back'}.`);
    });

  function cancel() {
    if (saving.tried) onChanged();
    opener.close();
  }

  return (
    <Editor
      title={row?.name ?? 'New access rule'}
      saving={saving}
      changed={changed}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={() => (people > 0 && picksChanged(covers(draft), covers(before)) ? setAsking(true) : void send())}
      onCancel={cancel}
      foot={
        row && (
          <Archive what="rule" name={row.name} archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            It can no longer be put in a role until you bring it back.
          </Archive>
        )
      }
    >
      <TextField label="Name" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
      <SelectField
        label="Type"
        options={kinds}
        value={draft.kind}
        error={problems.kind}
        // What was picked for another type would not show any more.
        onChange={(kind) => change({ kind: kind as RuleKind, parts: [], permissions: [], departmentIds: [], siteIds: [], checklistIds: [] })}
      />
      {draft.kind === 'places' && (
        <>
          <p className="text-small text-secondary">A site counts when it is picked, or its department is. With only checklists picked, all sites count, and the other way round.</p>
          <Picker
            label="Departments"
            many="departments"
            options={placeOptions(known.departments, before.departmentIds)}
            chosen={draft.departmentIds}
            error={problems.departmentIds}
            empty="There are no departments yet."
            onChange={(departmentIds) => change({ departmentIds })}
          />
          <Picker label="Sites" many="sites" options={placeOptions(known.sites, before.siteIds)} chosen={draft.siteIds} error={problems.siteIds} empty="There are no sites yet." onChange={(siteIds) => change({ siteIds })} />
          <Picker
            label="Checklists"
            many="checklists"
            options={placeOptions(known.checklists, before.checklistIds)}
            chosen={draft.checklistIds}
            error={problems.checklistIds}
            empty="There are no checklists yet."
            onChange={(checklistIds) => change({ checklistIds })}
          />
        </>
      )}
      {draft.kind === 'parts' && (
        <CheckList
          label="What it covers"
          hint="A part gives everything in it, except deleting audits, managing people and approving. Those need a group of permissions."
          options={parts.map(({ value, label, detail }) => ({ id: value, name: label, detail }))}
          chosen={draft.parts}
          error={problems.parts}
          onChange={(chosen) => change({ parts: parts.map(({ value }) => value).filter((value) => chosen.includes(value)) })}
        />
      )}
      {draft.kind === 'permissions' && (
        <CheckList
          label="What it covers"
          options={permissions.map(({ value, label }) => ({ id: value, name: label }))}
          chosen={draft.permissions}
          error={problems.permissions}
          onChange={(chosen) => change({ permissions: permissions.map(({ value }) => value).filter((value) => chosen.includes(value)) })}
        />
      )}
      {asking && (
        <ConfirmChange title={`Change what ${counted(people, 'person', 'people')} may do?`} onClose={() => setAsking(false)} onSave={() => void send()}>
          <p>{`${counted(people, 'person has', 'people have')} this rule through a role. It counts for them from the next thing that they do.`}</p>
          <p>{`Before: ${ruleText(before, known)}.`}</p>
          <p>{`Now: ${ruleText(draft, known)}.`}</p>
        </ConfirmChange>
      )}
    </Editor>
  );
}
