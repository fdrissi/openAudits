import { useEffect, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { ApprovalCheck, ApprovalKind, ApprovalPerson, ApprovalRow, ApprovalRule, ApprovalSetUp, ArchiveRev } from '../api/types';
import { aboutText, approvalDraft, approvalText, checklistsText, othersText, saveApprovalRule, whereText } from '../approvals';
import { CheckRow } from '../parts/CheckRow';
import { Notice } from '../parts/Notice';
import { placeOptions } from '../parts/PeopleSetUp';
import { Picker } from '../parts/Picker';
import { SelectField } from '../parts/SelectField';
import { AddButton, Archive, Editor, RowButton, SetUpPage, useOpened, useSaving, type Opened, type Opener } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { NeedsAccess, wholeCompany } from '../parts/WebFrame';
import { rulePages } from './Priorities';

const shown = ['checklistIds', 'departmentIds', 'siteIds', 'approverId', 'standInId'];

const intros: Record<ApprovalKind, string> = {
  audits: 'These audits wait for a yes before the report goes out. Any other audit is finished when it is signed off.',
  actions: 'These actions wait for a yes before they close. Any other closes when it is fixed, unless its fixer always needs a check.',
};

export const AuditApprovals = () => <Page kind="audits" />;

export const FixApprovals = () => <Page kind="actions" />;

// The key keeps what is open on one tab from showing on the other.
function Page({ kind }: { kind: ApprovalKind }) {
  return (
    <NeedsAccess title="Rules" needs={wholeCompany}>
      <List key={kind} kind={kind} />
    </NeedsAccess>
  );
}

function List({ kind }: { kind: ApprovalKind }) {
  const [known, setKnown] = useState<ApprovalSetUp | null>(null);
  const [problem, setProblem] = useState('');
  const [archived, setArchived] = useState(false);
  const opener = useOpened<ApprovalRow>();
  const { opened, note, open } = opener;

  async function load(): Promise<void> {
    try {
      setKnown(await request<ApprovalSetUp>('GET', '/api/setup/approvals'));
      setProblem('');
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    }
  }
  useEffect(() => void load(), []);

  const columns: Column<ApprovalRow>[] = [
    {
      name: kind === 'audits' ? 'Audits' : 'Actions from',
      width: 36,
      cell: (row) => (
        <RowButton
          id={row.id}
          name={checklistsText(row, known!)}
          detail={kind === 'audits' && (row.signature ? 'Signature required' : 'No signature')}
          open={row.id === opened?.id}
          onOpen={() => open(row)}
        />
      ),
    },
    { name: 'Where', width: 32, cell: (row) => <span className="line-clamp-8 whitespace-normal wrap-anywhere">{whereText(row, known!)}</span> },
    {
      name: 'Approver',
      width: 32,
      cell: (row) => (
        <>
          <span className="block whitespace-normal wrap-anywhere">{row.standInName ? `${row.approverName}, or ${row.standInName}` : row.approverName}</span>
          {!row.fits && !row.archived && <span className="block text-small whitespace-normal text-fail">May not approve there any more</span>}
        </>
      ),
    },
  ];

  return (
    <SetUpPage
      title="Rules"
      pages={rulePages}
      problem={known ? '' : problem}
      ready={known !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add approval rule</AddButton>}
      filters={<ShowField what="approval rules" archived={archived} onChange={setArchived} />}
      panel={known && opened && <RuleEditor key={opened.id} kind={kind} opened={opened} opener={opener} known={known} onChanged={() => void load()} />}
    >
      <p className="max-w-[620px] text-secondary">{intros[kind]}</p>
      <Table
        label="Approval rules"
        columns={columns}
        rows={known?.rules.filter((row) => row.kind === kind && row.archived === archived) ?? []}
        rowKey={(row) => row.id}
        open={opened?.id}
        empty={archived ? 'Nothing is archived.' : 'No approval rules yet.'}
        fits
      />
    </SetUpPage>
  );
}

type Props = { kind: ApprovalKind; opened: Opened<ApprovalRow>; opener: Opener<ApprovalRow>; known: ApprovalSetUp; onChanged: () => void };

function RuleEditor({ kind, opened: { id, row }, opener, known, onChanged }: Props) {
  const [before] = useState(() => approvalDraft(kind, row));
  const [draft, setDraft] = useState(before);
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const { check, problem } = useCheck(id, draft);
  const name = `The rule for ${aboutText(draft, known)}`;
  const people = check?.people ?? [];

  function change(part: Partial<ApprovalRule>) {
    setDraft({ ...draft, ...part });
    // Who may approve hangs on what the rule is for.
    saving.forget(...Object.keys(part), 'approverId', 'standInId');
  }

  function save() {
    if (!draft.approverId) return saving.refuse('', { approverId: 'Choose who approves.' });
    return void saving.run(async () => {
      await request<ApprovalRow>('PUT', `/api/setup/approvals/${id}`, saveApprovalRule(draft, row));
      onChanged();
      opener.close(`${name} is saved.`);
    });
  }

  const archive = (archived: boolean) =>
    saving.run(async () => {
      await request<ApprovalRow>('PUT', `/api/setup/approvals/${id}/archived`, { archived, rev: row!.rev + 1 } satisfies ArchiveRev);
      onChanged();
      opener.close(`${name} is ${archived ? 'archived' : 'back'}.`);
    });

  function cancel() {
    if (saving.tried) onChanged();
    opener.close();
  }

  // Whoever was picked before stays in the list, with the reason why the rule cannot be saved like this.
  const options = (offered: ApprovalPerson[], picked: string) => [
    ...offered.map(({ id, name, owner }) => ({ value: id, label: owner ? `${name}, the owner` : name })),
    ...(picked && !offered.some(({ id }) => id === picked) ? [{ value: picked, label: check ? `${nameOf(picked)} (may not approve there)` : nameOf(picked) }] : []),
  ];
  const [names, setNames] = useState<Record<string, string>>({ [before.approverId]: row?.approverName ?? '', [before.standInId]: row?.standInName ?? '' });
  const nameOf = (id: string) => names[id] ?? '';
  function pick(field: 'approverId' | 'standInId', id: string) {
    setNames({ ...names, [id]: people.find((one) => one.id === id)?.name ?? nameOf(id) });
    change({ [field]: id, ...(field === 'approverId' && id === draft.standInId ? { standInId: '' } : {}) });
  }
  const isOwner = people.some(({ id, owner }) => owner && id === draft.approverId);
  // Without a stand-in it is the owner.
  const standIns = people.filter(({ id, owner }) => id !== draft.approverId && (!owner || id === draft.standInId));
  const others = known.rules.filter(({ id }) => check?.others.includes(id)).map((rule) => aboutText(rule, known));

  return (
    <Editor
      title={row ? aboutText(before, known) : 'New approval rule'}
      saving={saving}
      changed={JSON.stringify(draft) !== JSON.stringify(before)}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={save}
      onCancel={cancel}
      foot={
        row && (
          <Archive what="rule" name="this rule" archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            {kind === 'audits' ? 'Audits that wait already still need the approval. New ones no longer do because of this rule.' : 'Fixes that wait already still need the check. New ones no longer do because of this rule.'}
          </Archive>
        )
      }
    >
      <Picker
        label="Checklists"
        many="checklists"
        options={placeOptions(known.checklists, before.checklistIds)}
        chosen={draft.checklistIds}
        error={problems.checklistIds}
        empty="There are no checklists yet."
        onChange={(checklistIds) => change({ checklistIds })}
      />
      <p className="-mt-3 text-small text-secondary">Pick none for every checklist.</p>
      {known.departments.length > 0 && (
        <Picker
          label="Departments"
          many="departments"
          options={placeOptions(known.departments, before.departmentIds)}
          chosen={draft.departmentIds}
          error={problems.departmentIds}
          empty="There are no departments yet."
          onChange={(departmentIds) => change({ departmentIds })}
        />
      )}
      <Picker label="Sites" many="sites" options={placeOptions(known.sites, before.siteIds)} chosen={draft.siteIds} error={problems.siteIds} empty="There are no sites yet." onChange={(siteIds) => change({ siteIds })} />
      <p className="-mt-3 text-small text-secondary">{known.departments.length > 0 ? 'Pick no department and no site for every site.' : 'Pick none for every site.'}</p>
      <SelectField
        label="Approver"
        required
        options={[...(draft.approverId ? [] : [{ value: '', label: 'Choose somebody' }]), ...options(people, draft.approverId)]}
        value={draft.approverId}
        error={problems.approverId}
        onChange={(id) => pick('approverId', id)}
      />
      {kind === 'audits' && (
        <SelectField
          label="If the approver did the audit"
          options={[{ value: '', label: isOwner ? 'Anybody else who may approve' : `${known.ownerName}, the owner` }, ...options(standIns, draft.standInId)]}
          value={draft.standInId}
          error={problems.standInId}
          onChange={(id) => pick('standInId', id)}
        />
      )}
      <p className="-mt-3 text-small text-secondary">{`Only people who may approve ${kind === 'audits' ? 'audits' : 'fixes'} everywhere that this rule is for. Their role says so.`}</p>
      {kind === 'audits' && (
        <div className="-mx-4 border-t border-hairline">
          <CheckRow name="Signature required" detail="The approver signs before the report is sent" checked={draft.signature} onChange={(signature) => change({ signature })} />
        </div>
      )}
      <Notice look={problem ? 'problem' : 'plain'}>{problem || (check && approvalText(draft, known, people, known.ownerName))}</Notice>
      <Notice>{check && othersText(others, check.counts)}</Notice>
    </Editor>
  );
}

// What the server says about a rule as it is so far. The last question asked is the one that counts.
function useCheck(id: string, { kind, departmentIds, siteIds, checklistIds }: ApprovalRule) {
  const [check, setCheck] = useState<ApprovalCheck | null>(null);
  const [problem, setProblem] = useState('');
  const asked = JSON.stringify({ kind, departmentIds, siteIds, checklistIds, approverId: '', standInId: '', signature: false } satisfies ApprovalRule);
  useEffect(() => {
    let late = false;
    request<ApprovalCheck>('POST', `/api/setup/approvals/${id}/check`, JSON.parse(asked)).then(
      (answer) => {
        if (late) return;
        setCheck(answer);
        setProblem('');
      },
      (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        if (!late) setProblem(error.message);
      },
    );
    return () => {
      late = true;
    };
  }, [id, asked]);
  return { check, problem };
}
