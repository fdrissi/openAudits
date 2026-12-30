import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router';
import { countIn, isOpen, onlyOwnText, siteDay, tabs } from '../actions';
import { ApiError, request } from '../api/client';
import type { ActionChoices, ActionRow, ActionTab } from '../api/types';
import { may } from '../companies';
import { useConnection } from '../connection';
import { Standing } from '../parts/ActionParts';
import { Button } from '../parts/Button';
import { Choice } from '../parts/Choice';
import { ExportSheet } from '../parts/ExportSheet';
import { Filter, Search, useAddress } from '../parts/Filters';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { OpenedAction, type FrameProps } from '../parts/OpenedAction';
import { Notice } from '../parts/Notice';
import { Footer } from '../parts/Page';
import { Panel } from '../parts/Panel';
import { Tick, usePicked } from '../parts/Picked';
import { PriorityMark } from '../parts/PriorityMark';
import { ReminderSheet } from '../parts/ReminderSheet';
import { StatusText } from '../parts/StatusText';
import { Table, type Column } from '../parts/Table';
import { WebFrame } from '../parts/WebFrame';
import { useSession } from '../session';
import { useActions } from '../useActions';
import { useBeside } from '../useWide';

const allTabs: { tab: ActionTab; name: string }[] = [{ tab: 'all', name: 'All' }, ...tabs];

// Every action that this person may see, in a table. The choices and what is open are in the address, so that the
// way back and a reload keep them.
export function WebActions() {
  const { me } = useSession();
  const beside = useBeside();
  const { search, at, choose, address } = useAddress();
  const tab = allTabs.find(({ tab }) => tab === at('show'))?.tab ?? 'all';
  // The phone has a choice of its own for the actions of this person.
  const narrow = { search: at('search'), site: at('site'), fixer: at('fixer') || (at('of') === 'me' ? me.id : ''), priority: at('priority') };
  const { ready, rows, counts, more, onlyOwn, now } = useActions(tab, false, narrow);
  const choices = useChoices();
  const open = beside ? at('open') : '';
  useFocus(open);
  const shown = String(new URLSearchParams({ tab, ...narrow }));
  // Every open one of the list, for a reminder.
  const picked = usePicked(shown, rows.filter(isOpen).map(({ id }) => id), more !== null, () => request<string[]>('GET', `/api/actions/open-ones?${shown}`));
  const [exporting, setExporting] = useState(false);

  const total = countIn(counts, tab);
  // Only an open one can be reminded of.
  const canPick = tab === 'all' ? counts.open > 0 : tab !== 'waiting' && tab !== 'done' && total > 0;
  const columns: Column<ActionRow>[] = [
    {
      name: 'Action',
      width: open ? 40 : 38,
      cell: (row) => (
        <Link
          id={linkId(row.id)}
          aria-current={row.id === open || undefined}
          className="block"
          {...(beside ? { to: address({ open: row.id }), replace: true, preventScrollReset: true } : { to: `/actions/${row.id}`, state: { search: search && `?${search}` } })}
        >
          <span className="block font-semibold text-link">{row.question}</span>
          <span className="block text-small text-secondary">{open ? `${row.siteName}, ${row.fixerName}` : row.siteName}</span>
        </Link>
      ),
    },
    // It stands under the action where there is less room.
    ...(open ? [] : [{ name: 'Who fixes it', width: 22, cell: (row: ActionRow) => <span className={wraps}>{row.fixerName}</span> }]),
    {
      name: 'When',
      width: open ? 32 : 24,
      cell: (row) => (
        <span className={wraps}>
          <span className={hangs}>
            <Standing action={row} now={now} />
          </span>
          {row.askedDate && (
            <span className={hangs}>
              <StatusText status="open">{`Asks for more time, until ${siteDay(row.askedDate, row.timeZone, now)}`}</StatusText>
            </span>
          )}
        </span>
      ),
    },
    {
      name: 'Priority',
      width: 16,
      cell: (row) => (
        <span className={`relative pl-6 ${wraps}`}>
          <span className="absolute top-1 left-0 flex">
            <PriorityMark colour={row.priorityColour} />
          </span>
          {row.priorityName}
        </span>
      ),
    },
  ];

  return (
    <WebFrame
      title="Actions"
      action={
        <Button look="secondary" disabled={!ready} onClick={() => setExporting(true)}>
          <Icon name="download" />
          Export
        </Button>
      }
    >
      {exporting && <ExportSheet total={total} shown={shown} onClose={() => setExporting(false)} />}
      <div role="group" aria-label="Show" className="flex flex-wrap gap-2">
        {allTabs.map(({ tab: value, name }) => (
          <Choice key={value} chosen={tab === value} onChoose={() => choose({ show: value })}>
            {name}
            <span className="font-semibold">{countIn(counts, value).toLocaleString('en-GB')}</span>
          </Choice>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <div className="min-w-50 flex-1">
          <Search label="Search actions" value={narrow.search} onChange={(search) => choose({ search })} />
        </div>
        <Filter label="Site" all="All sites" options={choices.sites} value={narrow.site} onChange={(site) => choose({ site })} />
        <Filter label="Person" all="Everyone" options={choices.fixers} value={narrow.fixer} onChange={(fixer) => choose({ fixer, of: '' })} />
        <Filter label="Priority" all="Any priority" options={choices.priorities.map((name) => ({ id: name, name }))} value={narrow.priority} onChange={(priority) => choose({ priority })} />
      </div>
      <div className="flex items-start gap-6">
        <div className="flex min-w-0 flex-1 flex-col gap-4">
          <div className={`flex min-h-12 flex-wrap items-center gap-x-4 ${picked.ids.size > 0 ? 'sticky top-0 z-10 -my-2 bg-ground py-2' : ''}`}>
            {may(me, 'approve_actions') && <PickBar picked={picked} every={canPick} />}
            <p aria-live="polite" className="ml-auto text-small text-secondary first:ml-0">
              {ready && `${total.toLocaleString('en-GB')} ${total === 1 ? 'action' : 'actions'}`}
              {onlyOwn && `. ${onlyOwnText}`}
            </p>
          </div>
          <Notice look="problem">{picked.problem}</Notice>
          <Table
            label="Actions"
            columns={columns}
            rows={rows}
            rowKey={({ id }) => id}
            open={open}
            pick={
              may(me, 'approve_actions')
                ? {
                    name: 'Select',
                    // One that was closed after it was chosen can still be left out again.
                    cell: (row) => (isOpen(row) || picked.ids.has(row.id)) && <Tick label={`Select ${row.question}`} checked={picked.ids.has(row.id)} onChange={(on) => picked.set([row.id], on)} />,
                  }
                : undefined
            }
            empty={!ready ? 'Loading' : Object.values(narrow).some(Boolean) ? 'No actions match.' : 'Nothing here right now.'}
          />
          {more && (
            <Button look="secondary" className="min-w-50 self-center" onClick={more}>
              Show more
            </Button>
          )}
        </div>
        {open && (
          <div id="opened" tabIndex={-1} className="sticky top-6 w-98 shrink-0">
            <OpenedAction key={open} id={open} Frame={Beside} leave={<Close />} />
          </div>
        )}
      </div>
    </WebFrame>
  );
}

const wraps = 'block min-w-24 whitespace-normal wrap-anywhere';
// The next lines of a status start under its words, not under its icon.
const hangs = 'block pl-5.5 -indent-5.5';
const linkId = (id: string) => `action-${id}`;

// every says whether there is anything to choose where the person is. The answer to a reminder stays when there is not.
function PickBar({ picked: { ids, all, setAll, clear }, every }: { picked: ReturnType<typeof usePicked>; every: boolean }) {
  const [asking, setAsking] = useState<string[] | null>(null);
  return (
    <>
      {(every || ids.size > 0) && (
        <div className="flex items-center gap-1 pl-2">
          {every && <Tick label="Select every open action" checked={all} some={ids.size > 0} onChange={setAll} />}
          <span aria-live="polite">{ids.size === 0 ? 'Select to remind' : `${ids.size.toLocaleString('en-GB')} selected`}</span>
        </div>
      )}
      {ids.size > 0 && (
        <>
          <Button look="text" onClick={clear}>
            Clear
          </Button>
          <Button look="secondary" onClick={() => setAsking([...ids])}>
            <Icon name="bell" />
            Send reminder
          </Button>
        </>
      )}
      {asking && <ReminderSheet actions={asking} onSent={clear} onClose={() => setAsking(null)} />}
    </>
  );
}

// Whoever opens an action goes on in it, and back to its row after closing it.
function useFocus(open: string) {
  const before = useRef(open);
  useEffect(() => {
    if (open === before.current) return;
    document.getElementById(open ? 'opened' : linkId(before.current))?.focus({ preventScroll: true });
    before.current = open;
  }, [open]);
}

function Close() {
  return (
    <LinkButton look="text" to={useAddress().address({ open: '' })} replace preventScrollReset>
      Close
    </LinkButton>
  );
}

// Not as high as the window, so that what there is to decide stands on the page before anybody scrolls.
function Beside({ title, detail, footer, children }: FrameProps) {
  return (
    <Panel aria-label={title} className="flex max-h-[max(420px,calc(100dvh-264px))] flex-col overflow-hidden">
      <div className="flex min-h-12 shrink-0 items-center justify-between gap-2 border-b border-hairline pl-4">
        <p className="min-w-0 text-small break-words text-secondary">{detail}</p>
        <Close />
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">{children}</div>
      {footer && <Footer>{footer}</Footer>}
    </Panel>
  );
}

// What the actions can be narrowed down to. Until the server has said it, everything that the company has.
function useChoices(): ActionChoices {
  const { sites, people, fixers, priorities } = useSession();
  const { offline } = useConnection();
  const [choices, setChoices] = useState<ActionChoices | null>(null);
  useEffect(() => {
    request<ActionChoices>('GET', '/api/actions/choices').then(setChoices, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
    });
  }, [offline]);
  return (
    choices ?? {
      sites,
      fixers: [...people, ...fixers.filter(({ userId }) => !userId).map(({ email, name }) => ({ id: email, name }))],
      priorities: [...new Set(priorities.map(({ name }) => name))],
    }
  );
}
