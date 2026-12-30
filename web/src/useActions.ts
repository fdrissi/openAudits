import { useEffect, useRef, useState } from 'react';
import { countIn, countsOf, dueFirst, everything, fits, isIn, withPending, type Narrow } from './actions';
import { ApiError, request } from './api/client';
import type { ActionCounts, ActionList, ActionRow, ActionTab } from './api/types';
import { useConnection } from './connection';
import { useNow } from './dates';
import { useSession } from './session';
import { actionsHere } from './store/given';
import { useLive } from './store/live';

const pageSize = 50;

type Loaded = { key: string; of: string; counts: ActionCounts; rows: ActionRow[] };

// One list of actions, a page at a time from the server, with what waits on this device worked in. With no signal it
// is the open actions of this person.
export function useActions(tab: ActionTab, mine: boolean, narrow: Narrow = everything) {
  // What the counts are of. They are the same for every tab.
  const of = String(new URLSearchParams({ mine: mine ? '1' : '0', ...narrow }));
  const key = `${of}&tab=${tab}`;
  const siteName = useSession().sites.find(({ id }) => id === narrow.site)?.name;
  const now = useNow();
  const { offline } = useConnection();
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [loading, setLoading] = useState(false);
  // The list whose answer has come, or could not.
  const [settled, setSettled] = useState('');
  // Goes up with every question, so that the answer to an earlier one comes too late.
  const turn = useRef(0);
  const here = useLive('actions', actionsHere);
  const waiting = here?.some(({ pending }) => pending) ?? false;
  const current = loaded?.key === key ? loaded : null;

  async function load(from: number, until: number): Promise<void> {
    const own = ++turn.current;
    setLoading(true);
    let rows = from > 0 ? (current?.rows ?? []) : [];
    try {
      for (let next = from; next < until; next += pageSize) {
        const list = await request<ActionList>('GET', `/api/actions?${key}&from=${next}`);
        if (turn.current !== own) return;
        const known = new Set(rows.map(({ id }) => id));
        rows = [...rows, ...list.actions.filter(({ id }) => !known.has(id))];
        setLoaded({ key, of, counts: list.counts, rows });
        if (list.actions.length < pageSize) break;
      }
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
    }
    if (turn.current !== own) return;
    setLoading(false);
    setSettled(key);
  }

  // Asked again when the signal is back, and when the last thing that waited here has gone.
  useEffect(() => {
    if (!waiting || !current) void load(0, Math.max(pageSize, current?.rows.length ?? 0));
  }, [key, offline, waiting]);
  useEffect(() => () => void turn.current++, []);

  const local = (here ?? []).filter(({ own, now }) => own && fits(narrow, siteName, now)).map(({ now }) => now);
  const all = current ? { counts: current.counts, rows: current.rows } : null;
  // What was sent from here is newer than the list for as long as that was not asked again.
  const pending = (here ?? []).flatMap((action) => {
    const listed = current?.rows.find(({ id }) => id === action.now.id);
    if (listed && listed.rev < action.now.rev) return [{ before: listed, now: action.now }];
    return action.pending && !listed && (!mine || action.own) && fits(narrow, siteName, action.now) ? [action] : [];
  });
  const list = all
    ? withPending(all, pending, tab, now)
    : { counts: loaded?.of === of ? loaded.counts : countsOf(local, now), rows: local.filter((row) => isIn(tab, row, now)).sort(dueFirst) };
  // The person's own are enough to begin with. Those of everyone come from the server.
  const ready = here !== undefined && (all !== null || settled === key || (mine && local.length > 0));
  const more = current !== null && countIn(current.counts, tab) > current.rows.length;
  return {
    now,
    ready,
    rows: ready ? list.rows : [],
    counts: list.counts,
    // Whether these are only the ones on this device.
    onlyOwn: ready && !all && settled === key,
    more: more && !loading ? () => void load(current.rows.length, current.rows.length + pageSize) : null,
  };
}
