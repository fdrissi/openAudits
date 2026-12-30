import { useEffect, useRef, useState } from 'react';
import { request } from '../api/client';
import type { SetUp, Tag, TagCategoryDetails, TagCategoryRow, TagUse } from '../api/types';
import { newId } from '../ids';
import { Button } from '../parts/Button';
import { CheckRow } from '../parts/CheckRow';
import { AddButton, Editor, RowButton, SetUpPage, useOpened, useSaving, useSetUp, type Opened, type Opener } from '../parts/SetUp';
import { SelectField } from '../parts/SelectField';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { TextField } from '../parts/TextField';
import { NeedsAccess, wholeCompany } from '../parts/WebFrame';
import { categoryDraft } from '../setup';

export function Tags() {
  return (
    <NeedsAccess title="Tags" needs={wholeCompany}>
      <List />
    </NeedsAccess>
  );
}

const uses: { value: TagUse; label: string }[] = [
  { value: 'sites', label: 'Sites' },
  { value: 'people', label: 'People' },
];

// Those for reports are from before a question got its tags under Rules.
const usesWith = (use: TagUse) => (use === 'reports' ? [...uses, { value: use, label: 'Reports' }] : uses);

const tagsText = ({ tags }: TagCategoryRow) =>
  tags
    .filter(({ archived }) => !archived)
    .map(({ name }) => name)
    .join(', ');

function List() {
  const { setUp, problem, setSetUp } = useSetUp();
  const [archived, setArchived] = useState(false);
  const opener = useOpened<TagCategoryRow>();
  const { opened, note, open } = opener;
  const rows = setUp?.tagCategories.filter(({ active }) => active !== archived) ?? [];

  const columns: Column<TagCategoryRow>[] = [
    {
      name: 'Category',
      width: 40,
      cell: (row) => <RowButton id={row.id} name={row.name} detail={row.description} open={row.id === opened?.id} onOpen={() => open(row)} />,
    },
    { name: 'For', width: 15, cell: ({ shownOn }) => usesWith(shownOn).find(({ value }) => value === shownOn)?.label },
    { name: 'Tags', width: 45, cell: (row) => <span className="line-clamp-2 min-w-24 whitespace-normal">{tagsText(row) || 'None'}</span> },
  ];

  return (
    <SetUpPage
      title="Tags"
      problem={problem}
      ready={setUp !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add category</AddButton>}
      filters={<ShowField what="categories" archived={archived} onChange={setArchived} />}
      panel={setUp && opened && <CategoryEditor key={opened.id} opened={opened} opener={opener} onSaved={setSetUp} />}
    >
      <Table label="Tags" columns={columns} rows={rows} rowKey={(row) => row.id} open={opened?.id} empty={archived ? 'Nothing is archived.' : 'No tags yet.'} fits />
    </SetUpPage>
  );
}

const shown = ['name', 'description', 'shownOn', 'tags'];

type Props = { opened: Opened<TagCategoryRow>; opener: Opener<TagCategoryRow>; onSaved: (setUp: SetUp) => void };

function CategoryEditor({ opened: { id, row }, opener, onSaved }: Props) {
  const [draft, setDraft] = useState(() => categoryDraft(row));
  const { tags } = draft;
  // A tag with something wrong is marked under its own id.
  const saving = useSaving([...shown, ...tags.map((tag) => tag.id)]);
  const { problems } = saving;
  const changed = JSON.stringify(draft) !== JSON.stringify(categoryDraft(row));

  function change(part: Partial<TagCategoryDetails>) {
    setDraft({ ...draft, ...part });
    saving.forget(...Object.keys(part));
  }

  const save = () =>
    saving.run(async () => {
      onSaved(await request<SetUp>('PUT', `/api/setup/tags/${id}`, draft));
      opener.close(`${draft.name.trim()} saved.`);
    });

  return (
    <Editor
      title={row?.name ?? 'New category'}
      saving={saving}
      changed={changed}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={() => void save()}
      onCancel={() => opener.close()}
    >
      <TextField label="Name" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
      <TextField label="Description" autoComplete="off" value={draft.description} error={problems.description} onChange={(description) => change({ description })} />
      <SelectField label="Show on" options={usesWith(row?.shownOn ?? 'sites')} value={draft.shownOn} error={problems.shownOn} onChange={(shownOn) => change({ shownOn: shownOn as TagUse })} />
      {draft.shownOn === 'reports' && <p className="-mt-2 text-small text-secondary">These are on nothing. The tags of a report are under Rules, Report tags.</p>}
      <TagFields
        tags={tags}
        saved={row?.tags.map((tag) => tag.id) ?? []}
        problems={problems}
        onChange={(tags, changedId) => {
          setDraft({ ...draft, tags });
          saving.forget('tags', changedId);
        }}
      />
      <div className="-mx-4 border-t border-hairline">
        <CheckRow name="Active" detail="Off archives the category. Its tags stay on what has them." checked={draft.active} onChange={(active) => change({ active })} />
      </div>
    </Editor>
  );
}

// saved are the ids of the tags that the server has. The others can go without a trace.
type TagFieldsProps = { tags: Tag[]; saved: string[]; problems: Partial<Record<string, string>>; onChange: (tags: Tag[], changedId: string) => void };

function TagFields({ tags, saved, problems, onChange }: TagFieldsProps) {
  const group = useRef<HTMLDivElement>(null);
  const [added, setAdded] = useState(0);
  // The person goes on typing in the tag that was added.
  useEffect(() => {
    if (added > 0) [...group.current!.querySelectorAll('input')].at(-1)!.focus();
  }, [added]);
  const change = (tag: Tag) =>
    onChange(
      tags.map((other) => (other.id === tag.id ? tag : other)),
      tag.id,
    );

  return (
    <div ref={group} role="group" aria-label="Tags" className="flex flex-col gap-3 border-t border-hairline pt-3">
      <span className="font-medium">Tags</span>
      {tags.map((tag, i) => (
        <div key={tag.id} className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <TextField label={`Tag ${i + 1}`} labelHidden autoComplete="off" value={tag.name} error={problems[tag.id]} onChange={(name) => change({ ...tag, name })} />
            {tag.archived && <p className="pt-1 text-small text-secondary">Archived. It stays on what has it.</p>}
          </div>
          {saved.includes(tag.id) ? (
            <Button look="text" aria-label={`${tag.archived ? 'Bring back' : 'Archive'} tag ${i + 1}`} onClick={() => change({ ...tag, archived: !tag.archived })}>
              {tag.archived ? 'Bring back' : 'Archive'}
            </Button>
          ) : (
            <Button
              look="text"
              aria-label={`Remove tag ${i + 1}`}
              onClick={() =>
                onChange(
                  tags.filter((other) => other.id !== tag.id),
                  tag.id,
                )
              }
            >
              Remove
            </Button>
          )}
        </div>
      ))}
      <Button
        look="secondary"
        className="self-start"
        onClick={() => {
          onChange([...tags, { id: newId(), name: '', archived: false }], '');
          setAdded(added + 1);
        }}
      >
        Add a tag
      </Button>
      {problems.tags && <p className="text-small font-semibold text-fail">{problems.tags}</p>}
    </div>
  );
}
