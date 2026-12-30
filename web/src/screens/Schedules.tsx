import { useEffect, useRef, useState } from 'react';
import { Link, useLocation } from 'react-router';
import { ApiError, request } from '../api/client';
import type { ScheduleList, ScheduleRow } from '../api/types';
import { dayAt, dayText, useNow } from '../dates';
import { Button } from '../parts/Button';
import { EmptyState } from '../parts/EmptyState';
import { Icon } from '../parts/Icon';
import { ImportSchedules } from '../parts/ImportSchedules';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { PageTabs } from '../parts/PageTabs';
import { SearchField } from '../parts/SearchField';
import { SelectField } from '../parts/SelectField';
import { StatusText } from '../parts/StatusText';
import { Table, type Column } from '../parts/Table';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { problemWords, rowText } from '../scheduleForm';
import { useSession } from '../session';
import { counted } from '../setup';

export const schedulePages = [
  { to: '/schedule', label: 'Week' },
  { to: '/schedule/all', label: 'Schedules' },
];

export function Schedules() {
  return (
    <NeedsAccess title="Schedule" needs={['set_up']} also="The ones for you are under Today.">
      <List />
    </NeedsAccess>
  );
}

const pause = 250;

const named = (name: string, count: number) => (count > 1 ? `${name} and ${count - 1} more` : name);

// stopped is what the rows are, which can be older than what is chosen now.
type Loaded = { key: string; stopped: boolean; pages: number; list: ScheduleList };

function List() {
  const { me } = useSession();
  const cameWith = (useLocation().state as { note?: string } | null)?.note;
  const now = useNow();
  const today = dayAt(now, me.timeZone);
  const [search, setSearch] = useState('');
  const [stopped, setStopped] = useState(false);
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [problem, setProblem] = useState('');
  const [importing, setImporting] = useState(false);
  const [imported, setImported] = useState('');
  const importButton = useRef<HTMLButtonElement>(null);
  const key = `${stopped} ${search.trim()}`;
  // Goes up with every question and every other filter, so that the answer to an earlier question comes too late.
  const turn = useRef(0);

  async function load(page: number) {
    const own = ++turn.current;
    const late = () => turn.current !== own;
    try {
      const next = await request<ScheduleList>('GET', `/api/schedules?${new URLSearchParams({ search: search.trim(), stopped: String(stopped), page: String(page) })}`);
      if (late()) return;
      setProblem('');
      setLoaded((before) => {
        const rows = page > 0 && before?.key === key ? before.list.schedules : [];
        return { key, stopped, pages: page + 1, list: { ...next, schedules: [...rows, ...next.schedules] } };
      });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      if (!late()) setProblem(error.message);
    }
  }

  useEffect(() => {
    turn.current++;
    const timer = setTimeout(() => void load(0), search ? pause : 0);
    return () => clearTimeout(timer);
  }, [key]);

  function stopImport(text = '') {
    setImporting(false);
    setImported(text);
    importButton.current?.focus();
    // Also after a cancel: an import whose answer was lost added its schedules.
    void load(0);
  }

  const rows = loaded?.list.schedules ?? [];
  const where = (row: ScheduleRow) => named(row.siteName, row.sites);
  const who = (row: ScheduleRow) => named(row.personName, row.people);
  const next = (row: ScheduleRow) => (row.next ? dayText(row.next, row.next.slice(0, 4) !== today.slice(0, 4)) : '');
  const columns: Column<ScheduleRow>[] = [
    {
      name: 'Schedule',
      width: 32,
      cell: (row) => (
        <>
          <Link to={`/schedule/${row.id}`} className="block font-semibold text-link">
            {row.title}
          </Link>
          <span className="block text-small text-secondary">{[row.checklistName, row.category].filter(Boolean).join(', ')}</span>
          {row.problem && <StatusText status="warning">{problemWords[row.problem]}</StatusText>}
        </>
      ),
    },
    {
      name: 'When',
      width: 28,
      folded: (row) => rowText(row, today),
      cell: (row) => <span className="block whitespace-normal wrap-anywhere">{rowText(row, today)}</span>,
    },
    {
      name: 'Where and who',
      width: 24,
      folded: (row) => `${where(row)}, ${who(row)}`,
      cell: (row) => (
        <>
          <span className="block whitespace-normal wrap-anywhere">{where(row)}</span>
          <span className="block text-small whitespace-normal wrap-anywhere text-secondary">{who(row)}</span>
        </>
      ),
    },
    loaded?.stopped
      ? { name: 'Stopped from', width: 16, folded: (row) => `Stopped from ${dayText(row.stoppedFrom, true)}`, cell: (row) => dayText(row.stoppedFrom, true) }
      : { name: 'Next', width: 16, folded: (row) => (next(row) ? `Next: ${next(row)}` : 'No dates left'), cell: (row) => next(row) || 'No dates left' },
  ];

  return (
    <WebFrame
      title="Schedule"
      action={
        <div className="flex flex-wrap gap-3">
          <Button ref={importButton} look="secondary" aria-expanded={importing} onClick={() => setImporting(!importing)}>
            Import
          </Button>
          <LinkButton to="/schedule/new">
            <Icon name="plus" />
            New schedule
          </LinkButton>
        </div>
      }
    >
      <PageTabs label="Schedule" pages={schedulePages} />
      <Notice>{importing ? '' : imported || cameWith}</Notice>
      {importing ? (
        <ImportSchedules onDone={stopImport} onClose={() => stopImport()} />
      ) : problem ? (
        <EmptyState title="This page did not load" action={<Button onClick={() => void load(0)}>Try again</Button>}>
          {problem}
        </EmptyState>
      ) : (
        loaded && (
          <div className="flex flex-col gap-4">
            <div className="flex flex-wrap gap-3">
              <div className="min-w-64 flex-1">
                <SearchField label="Search title, checklist or site" value={search} onChange={setSearch} />
              </div>
              <div className="w-full md:w-50">
                <SelectField
                  label="Which schedules"
                  labelHidden
                  options={[
                    { value: 'running', label: 'Running' },
                    { value: 'stopped', label: 'Stopped' },
                  ]}
                  value={stopped ? 'stopped' : 'running'}
                  onChange={(value) => setStopped(value === 'stopped')}
                />
              </div>
            </div>
            <p aria-live="polite" className="text-small text-secondary">
              {counted(loaded.list.total, 'schedule')}
            </p>
            <Table
              label="Schedules"
              columns={columns}
              rows={rows}
              rowKey={(row) => row.id}
              empty={search ? 'No schedules match that search.' : stopped ? 'Nothing was stopped.' : 'No schedules yet. A new one says which checklist, where, who and how often.'}
            />
            {loaded.key === key && rows.length < loaded.list.total && (
              <Button look="secondary" className="min-w-50 self-center" onClick={() => void load(loaded.pages)}>
                Show more
              </Button>
            )}
          </div>
        )
      )}
    </WebFrame>
  );
}
