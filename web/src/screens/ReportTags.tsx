import { useState } from 'react';
import { request } from '../api/client';
import type { Archive as ArchiveBody, ReportTagDetails, ReportTagRow, SetUp } from '../api/types';
import { ChecklistField } from '../parts/ChecklistField';
import { AddButton, Archive, Editor, RowButton, SetUpPage, useOpened, useSaving, useSetUp, type Opened, type Opener } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { TextField } from '../parts/TextField';
import { NeedsAccess } from '../parts/WebFrame';
import { maxTagCode, tagDetails, tagDraft, tagProblems } from '../ruleForms';
import { rulePages } from './Priorities';

export function ReportTags() {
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
  const opener = useOpened<ReportTagRow>();
  const { opened, note, open } = opener;
  const rows = setUp?.reportTags.filter((row) => row.archived === archived) ?? [];

  const columns: Column<ReportTagRow>[] = [
    { name: 'Tag', width: 50, cell: (row) => <RowButton id={row.id} name={row.description} detail={row.code} open={row.id === opened?.id} onOpen={() => open(row)} /> },
    { name: 'Checklist', width: 50, cell: (row) => <span className="whitespace-normal wrap-anywhere">{checklistOf(setUp, row)}</span>, folded: (row) => checklistOf(setUp, row) },
  ];

  return (
    <SetUpPage
      title="Rules"
      pages={rulePages}
      problem={problem}
      ready={setUp !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add report tag</AddButton>}
      filters={<ShowField what="report tags" archived={archived} onChange={setArchived} />}
      panel={setUp && opened && <TagEditor key={opened.id} opened={opened} opener={opener} setUp={setUp} onSaved={setSetUp} />}
    >
      <p className="max-w-[620px] text-secondary">Tags mark questions, so a report can group them. Put them on questions in the checklist builder.</p>
      <Table label="Report tags" columns={columns} rows={rows} rowKey={(row) => row.id} open={opened?.id} empty={archived ? 'Nothing is archived.' : 'No report tags yet.'} />
    </SetUpPage>
  );
}

const shown = ['checklistId', 'code', 'description'];

type Props = { opened: Opened<ReportTagRow>; opener: Opener<ReportTagRow>; setUp: SetUp; onSaved: (setUp: SetUp) => void };

function TagEditor({ opened: { id, row }, opener, setUp, onSaved }: Props) {
  const [draft, setDraft] = useState(() => tagDraft(row));
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const code = draft.code.trim();

  function change(part: Partial<ReportTagDetails>) {
    setDraft({ ...draft, ...part });
    // The same code can be right for another checklist.
    saving.forget(...Object.keys(part), ...(part.checklistId === undefined ? [] : ['code']));
  }

  function save() {
    const found = tagProblems(draft);
    if (Object.keys(found).length > 0) return saving.refuse('', found);
    return void saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/report-tags/${id}`, tagDetails(draft)));
      opener.close(`${code} saved.`);
    });
  }

  const archive = (archived: boolean) =>
    saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/report-tags/${id}/archived`, { archived } satisfies ArchiveBody));
      opener.close(`${code} ${archived ? 'archived' : 'is back'}.`);
    });

  return (
    <Editor
      title={row?.description ?? 'New report tag'}
      saving={saving}
      changed={JSON.stringify(draft) !== JSON.stringify(tagDraft(row))}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={save}
      onCancel={() => opener.close()}
      foot={
        row && (
          <Archive what="report tag" name={row.description} archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            Nobody can put it on another question until you bring it back. The questions that have it keep it.
          </Archive>
        )
      }
    >
      {row ? (
        <p className="break-words">
          {`${row.code}, ${checklistOf(setUp, row)}`}
          <span className="block text-small text-secondary">Questions have the code already, so it stays as it is. For another one, add another tag.</span>
        </p>
      ) : (
        <>
          <ChecklistField setUp={setUp} value={draft.checklistId} error={problems.checklistId} onChange={(checklistId) => change({ checklistId })} />
          <TextField label="Code" required autoComplete="off" maxLength={maxTagCode} value={draft.code} error={problems.code} onChange={(code) => change({ code })} />
        </>
      )}
      <TextField label="Description" required autoComplete="off" value={draft.description} error={problems.description} onChange={(description) => change({ description })} />
    </Editor>
  );
}
