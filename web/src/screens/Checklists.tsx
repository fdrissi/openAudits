import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Link, useNavigate } from 'react-router';
import { ApiError, request } from '../api/client';
import type { ArchiveChecklist, ChecklistRow, Draft } from '../api/types';
import { may } from '../companies';
import { dayInWords } from '../dates';
import { useFocus } from '../focus';
import { newId } from '../ids';
import { Button } from '../parts/Button';
import { Choice } from '../parts/Choice';
import { EmptyState } from '../parts/EmptyState';
import { Icon } from '../parts/Icon';
import { NamePanel } from '../parts/NameForm';
import { NewChecklist } from '../parts/NewChecklist';
import { Notice } from '../parts/Notice';
import { Said, type Note } from '../parts/Said';
import { SearchField } from '../parts/SearchField';
import { StatusText } from '../parts/StatusText';
import { Table } from '../parts/Table';
import { WebFrame } from '../parts/WebFrame';
import { matches } from '../search';
import { refreshSoon, useSession } from '../session';
import { counted } from '../setup';
import { unsavedNames } from '../unsaved';
import { numbered } from '../wording';

export function Checklists() {
  return may(useSession().me, 'set_up') ? <Own /> : <Published />;
}

// For who may change checklists. Those that no phone has are here too.
function Own() {
  const { me } = useSession();
  const navigate = useNavigate();
  const [list, setList] = useState<ChecklistRow[] | null>(null);
  const [notLoaded, setNotLoaded] = useState('');
  const [query, setQuery] = useState('');
  const [archived, setArchived] = useState(false);
  const canAdd = may(me, 'add_checklists');
  const [adding, setAdding] = useState(false);
  const [note, setNote] = useState<Note | null>(null);
  const [problem, setProblem] = useState('');
  // The one that cannot come back with the name it has.
  const [naming, setNaming] = useState<{ row: ChecklistRow; problem: string } | null>(null);
  const [focusSoon, focusNow] = useFocus();
  useLayoutEffect(focusNow);
  const unsaved = unsavedNames(me.id);
  // The id of the copy of each one, the same when it is asked for again, so that it is made once.
  const copies = useRef(new Map<string, string>());
  const busy = useRef(false);

  useEffect(() => {
    request<ChecklistRow[]>('GET', '/api/setup/checklists').then(setList, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
      setNotLoaded(error.message);
    });
  }, []);

  // One change at a time. What goes wrong is said above the list.
  async function change(work: () => Promise<void>) {
    if (busy.current) return;
    busy.current = true;
    setProblem('');
    try {
      await work();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    } finally {
      busy.current = false;
    }
  }

  async function put(row: ChecklistRow, body: ArchiveChecklist) {
    const saved = await request<ChecklistRow>('PUT', `/api/setup/checklists/${row.id}/archived`, body);
    setList((before) => before && before.map((one) => (one.id === row.id ? saved : one)));
    void refreshSoon();
    return saved;
  }

  const copy = ({ id }: ChecklistRow) =>
    change(async () => {
      if (!copies.current.has(id)) copies.current.set(id, newId());
      const made = copies.current.get(id)!;
      await request<Draft>('PUT', `/api/setup/checklists/${made}`, { copyOf: id });
      await navigate(`/checklists/${made}`);
    });

  const archive = (row: ChecklistRow) =>
    change(async () => {
      await put(row, { archived: true });
      setNote({ text: `${row.name} is archived. New audits cannot use it, and audits under way still finish.`, undo: () => bringBack(row) });
      focusSoon('undo');
    });

  const bringBack = (row: ChecklistRow) =>
    void change(async () => {
      try {
        await put(row, { archived: false });
        said(row.name);
      } catch (error) {
        if (!(error instanceof ApiError) || !error.detail.fields.name) throw error;
        setNote(null);
        setNaming({ row, problem: error.detail.fields.name });
      }
    });

  function said(name: string) {
    setNaming(null);
    setNote({ text: `${name} is back in the list.` });
    focusSoon('search-checklists');
  }

  const rows = list?.filter((row) => row.archived === archived && matches(query, row.name)) ?? [];
  return (
    <WebFrame
      title="Checklists"
      action={
        canAdd && (
          <Button
            id="new"
            look={adding ? 'secondary' : 'primary'}
            aria-expanded={adding}
            onClick={() => {
              setAdding(!adding);
              setNaming(null);
            }}
          >
            {!adding && <Icon name="plus" />}
            {adding ? 'Close' : 'New checklist'}
          </Button>
        )
      }
    >
      <Notice look="problem">{unsaved.length > 0 && `Changes to ${unsaved.join(' and ')} are not saved yet. Keep this window open.`}</Notice>
      <Notice look="problem">{problem}</Notice>
      {naming && (
        <NamePanel
          key={naming.row.id}
          title={`Bring back ${naming.row.name}`}
          name={naming.row.name}
          problem={naming.problem}
          submit="Bring back"
          onClose={() => {
            setNaming(null);
            focusSoon('search-checklists');
          }}
          onSubmit={async (name) => said((await put(naming.row, { archived: false, name })).name)}
        />
      )}
      {adding ? (
        <NewChecklist />
      ) : notLoaded ? (
        <EmptyState title="This page did not load" action={<Button onClick={() => location.reload()}>Try again</Button>}>
          {notLoaded}
        </EmptyState>
      ) : (
        list && (
          <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center gap-3">
              <div className="min-w-0 flex-[1_1_260px]">
                <SearchField id="search-checklists" label="Search checklists" value={query} onChange={setQuery} />
              </div>
              <div role="group" aria-label="Which checklists" className="flex flex-wrap gap-2">
                <Choice chosen={!archived} onChoose={() => setArchived(false)}>
                  In use and drafts
                </Choice>
                <Choice chosen={archived} onChoose={() => setArchived(true)}>
                  Archived
                </Choice>
              </div>
            </div>
            <p aria-live="polite" className="text-small text-secondary">
              {counted(rows.length, 'checklist')}
            </p>
            <Table
              label="Checklists"
              columns={[
                {
                  name: 'Name',
                  width: 34,
                  cell: ({ id, name }) =>
                    archived ? (
                      <span className="font-semibold">{name}</span>
                    ) : (
                      <Link to={`/checklists/${id}`} className="-my-3 flex min-h-12 items-center font-semibold text-link">
                        {name}
                      </Link>
                    ),
                },
                { name: 'Questions', width: 11, number: true, cell: ({ questions }) => questions, folded: (row) => `${counted(row.questions, 'question')}, ${sitesText(row)}` },
                { name: 'Sites', width: 13, number: true, cell: ({ sites }) => sites || 'Not used yet', folded: () => null },
                {
                  name: 'Last edited',
                  width: 18,
                  cell: ({ changedAt, changedBy }) => (
                    <>
                      <span className="block">{dayInWords(new Date(changedAt), me.timeZone, true)}</span>
                      {changedBy && <span className="block max-w-40 truncate text-small text-secondary">{changedBy}</span>}
                    </>
                  ),
                  folded: ({ changedAt, changedBy }) => `Edited ${dayInWords(new Date(changedAt), me.timeZone, true)}${changedBy && ` by ${changedBy}`}`,
                },
                { name: 'Status', width: 14, cell: statusOf, folded: statusOf },
                {
                  name: 'Change',
                  width: 10,
                  cell: (row) => (
                    <div className="-my-3 -ml-2 flex flex-col md:flex-row">
                      {canAdd && <RowAction verb="Copy" name={row.name} onClick={() => void copy(row)} />}
                      <RowAction verb={archived ? 'Bring back' : 'Archive'} name={row.name} onClick={() => (archived ? bringBack(row) : void archive(row))} />
                    </div>
                  ),
                },
              ]}
              rows={rows}
              rowKey={({ id }) => id}
              empty={query ? 'No checklists match.' : archived ? 'Nothing is archived.' : 'No checklists yet.'}
            />
          </div>
        )
      )}
      <Said note={note} onClose={() => setNote(null)} />
    </WebFrame>
  );
}

const sitesText = ({ sites }: ChecklistRow) => (sites ? `used at ${counted(sites, 'site')}` : 'not used yet');

function statusOf({ published, changed, archived }: ChecklistRow): ReactNode {
  if (archived) return 'Archived';
  if (!published) return 'Draft';
  return changed ? <StatusText status="open">Changes not published</StatusText> : <StatusText status="pass">Published</StatusText>;
}

function RowAction({ verb, name, onClick }: { verb: string; name: string; onClick: () => void }) {
  return (
    <Button look="text" aria-label={`${verb} ${name}`} onClick={onClick}>
      {verb}
    </Button>
  );
}

function Published() {
  const { checklists, me } = useSession();
  const [query, setQuery] = useState('');
  return (
    <WebFrame title="Checklists">
      <div className="flex flex-col gap-4">
        <SearchField label="Search checklists" value={query} onChange={setQuery} />
        <Table
          label="Checklists"
          columns={[
            { name: 'Name', width: 38, cell: ({ name }) => <span className="font-semibold">{name}</span> },
            { name: 'Questions', width: 16, number: true, cell: ({ content }) => numbered(content).length, folded: ({ content }) => counted(numbered(content).length, 'question') },
            { name: 'Last published', width: 28, cell: ({ publishedAt }) => dayInWords(new Date(publishedAt), me.timeZone, true), folded: ({ publishedAt }) => `Published ${dayInWords(new Date(publishedAt), me.timeZone, true)}` },
            { name: 'Status', width: 18, cell: () => <StatusText status="pass">Published</StatusText>, folded: () => null },
          ]}
          rows={checklists.filter(({ name }) => matches(query, name))}
          rowKey={({ id }) => id}
          empty={checklists.length === 0 ? 'No checklists yet.' : 'No checklists match.'}
        />
      </div>
    </WebFrame>
  );
}
