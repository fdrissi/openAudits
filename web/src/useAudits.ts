import { useEffect, useRef, useState } from 'react';
import { ApiError, request } from './api/client';
import type { Approval, AuditList, AuditPlan, AuditRow, AuditStatus } from './api/types';
import { answersOf, shown } from './scoring';
import { matches } from './search';
import { isOpen } from './store/approval';
import { fullAudit, rowOf } from './store/audits';
import { store } from './store/db';
import { useLive } from './store/live';
import { answeredText } from './wording';

// How an audit on this phone stands with the server: refused, waiting to be sent, or there.
type Sending = 'refused' | 'waiting' | null;
// progress is in words, for an audit on this phone that is not finished. The planned audit that one was started from
// is known only here too, and what somebody said about approving it.
export type Row = AuditRow & { sending: Sending; onPhone: boolean; progress: string; occurrenceId?: string; plan?: AuditPlan; approval?: Approval };

const pause = 250;

// The audits on this phone, worked out from their answers.
export async function auditsHere(): Promise<Row[]> {
  const db = store();
  // One transaction, so that no audit is removed half way.
  return db.transaction('r', [db.audits, db.answers, db.actions, db.files, db.outbox], async () => {
    const [audits, items] = await Promise.all([db.audits.toArray(), db.outbox.toArray()]);
    return Promise.all(
      audits.map(async (audit) => {
        const own = items.filter((item) => item.auditId === audit.id);
        const sending = own.some((item) => item.problem) ? 'refused' : own.length > 0 ? 'waiting' : null;
        const full = (await fullAudit(audit.id))!;
        const row = rowOf(full);
        const progress = isOpen(row) ? answeredText(shown(audit.content, answersOf(full.answers)).size, row) : '';
        return { ...row, sending, onPhone: true, progress, occurrenceId: audit.occurrenceId, plan: audit.plan, approval: audit.approval };
      }),
    );
  });
}

// An answer of the server, page by page. known is what this phone had then with nothing waiting to be sent, so that the
// server knew all of it, and how it stood.
type Loaded = { key: string; list: AuditList; known: Map<string, AuditStatus> };

type Here = { here: Row[]; there: AuditRow[]; gone: Set<string> };

const all = () => true;

// The list of audits. filter is what the server is asked. fits says the same of a row on this phone, but for the
// search and the status. The server's answer is shown together with what is ahead of it on this phone. Without an
// answer the list has everything that the phone knows.
export function useAudits(filter: Record<string, string>, fits: (row: AuditRow) => boolean = all) {
  const search = (filter.search ?? '').trim();
  const status = (filter.status ?? '') as AuditStatus | '';
  const key = String(new URLSearchParams(Object.entries({ ...filter, search }).filter(([, value]) => value)));
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [loading, setLoading] = useState(false);
  // The list whose first page has come, or could not.
  const [settled, setSettled] = useState('-');
  const [problem, setProblem] = useState('');
  const current = loaded?.key === key ? loaded : null;
  // Goes up with every question and every other filter, so that the answer to an earlier question comes too late.
  const turn = useRef(0);

  // atLeast is how many rows there should be then, for a list that somebody has gone down in.
  async function load(after: Loaded | null, atLeast = 0): Promise<void> {
    const own = ++turn.current;
    const late = () => turn.current !== own;
    setLoading(true);
    try {
      const known = after?.known ?? (await knownHere());
      let audits = after?.list.audits ?? [];
      let from = after?.list.next ?? '';
      let list: AuditList;
      do {
        list = await request<AuditList>('GET', `/api/audits?${key}${from && `&after=${encodeURIComponent(from)}`}`);
        if (!filter.archived) await keepRows(list, from, !key);
        const there = new Set(audits.map(({ id }) => id));
        audits = [...audits, ...list.audits.filter(({ id }) => !there.has(id))];
        from = list.next ?? '';
      } while (from && audits.length < atLeast && !late());
      if (!late()) {
        setLoaded({ key, known, list: { ...list, audits } });
        setProblem('');
      }
    } catch (error) {
      // With no signal the list is what the phone has. The connection line says so.
      if (!(error instanceof ApiError)) throw error;
      if (!late() && error.status !== 0) setProblem(error.message);
    } finally {
      if (!late()) {
        setLoading(false);
        setSettled(key);
      }
    }
  }

  useEffect(() => {
    turn.current++;
    const timer = setTimeout(() => void load(null), search ? pause : 0);
    return () => clearTimeout(timer);
  }, [key]);

  const rows = useLive('rows', async (): Promise<Here> => {
    const [here, there, removed] = await Promise.all([auditsHere(), store().rows.toArray(), store().removed.toCollection().primaryKeys()]);
    return { here, there, gone: new Set(removed) };
  });
  const fitting = (row: AuditRow) => fits(row) && matches(search, row.checklistName, row.siteName, row.auditorName);
  const { found, extra } = rows ? together(rows, current, filter.archived ? () => false : fitting) : { found: [], extra: 0 };
  const listed = status ? found.filter((row) => row.status === status) : found;
  const more = !!current?.list.next;
  const counts = current && (status || more) ? { ...current.list } : countsOf(found);
  const total = more ? totalOf(counts, status) + extra : listed.length;
  counts[status ? countOf[status] : 'all'] = total;
  return {
    ready: rows !== undefined && (listed.length > 0 || settled === key),
    rows: listed,
    counts,
    more: more && !loading ? () => void load(current) : null,
    total,
    // Why the server did not say. With no signal the connection line says so.
    problem,
    reload: () => load(null, current?.list.audits.length),
  };
}

// extra is how many rows only this phone has.
export function together({ here, there, gone }: Here, loaded: Loaded | null, fits: (row: AuditRow) => boolean): { found: Row[]; extra: number } {
  const mine = new Map(here.map((row) => [row.id, row]));
  const ahead = (row: Row) => row.sending !== null || loaded?.known.get(row.id) !== row.status;
  const theirs = (loaded?.list.audits ?? there).filter(({ id }) => !gone.has(id));
  const rows = theirs.flatMap((row): Row[] => {
    const own = mine.get(row.id);
    mine.delete(row.id);
    if (own && (ahead(own) || isOpen(own))) return fits(own) ? [own] : [];
    return loaded || fits(row) ? [{ ...row, sending: null, onPhone: false, progress: '' }] : [];
  });
  const others = [...mine.values()].filter((row) => ahead(row) && fits(row));
  return { found: [...rows, ...others].sort(newestFirst), extra: others.length };
}

// The audits on this phone that the server has as they are here.
async function knownHere(): Promise<Map<string, AuditStatus>> {
  const db = store();
  const [audits, items] = await Promise.all([db.audits.toArray(), db.outbox.toArray()]);
  const busy = new Set(items.map(({ auditId }) => auditId));
  return new Map(audits.filter(({ id }) => !busy.has(id)).map(({ id, status }) => [id, status]));
}

// Keeps a page for when there is no signal. What it should have and does not have any more goes, when no filter left it out.
async function keepRows({ audits, next }: AuditList, from: string, whole: boolean): Promise<void> {
  const { rows } = store();
  const have = new Set(audits.map(({ id }) => id));
  if (whole) await rows.filter((row) => !have.has(row.id) && (!from || markOf(row) < from) && (!next || markOf(row) > next)).delete();
  await rows.bulkPut(audits);
}

type Counts = Omit<AuditList, 'audits' | 'next'>;

function totalOf(counts: Counts, status: AuditStatus | ''): number {
  return counts[status ? countOf[status] : 'all'];
}

// The filters of a list, and which count is theirs.
const countOf = { in_progress: 'inProgress', waiting: 'waiting', sent_back: 'sentBack', finished: 'finished' } as const;

export const statusNames: Record<AuditStatus, string> = { in_progress: 'In progress', waiting: 'Waiting for approval', sent_back: 'Sent back', finished: 'Finished' };

export function filtersOf(counts: Counts): { value: AuditStatus | ''; name: string; count: number }[] {
  return [{ value: '', name: 'All', count: counts.all }, ...(Object.keys(countOf) as AuditStatus[]).map((value) => ({ value, name: statusNames[value], count: totalOf(counts, value) }))];
}

export function foundText(counts: Counts, status: AuditStatus | ''): string {
  const total = totalOf(counts, status);
  return `${total.toLocaleString('en-GB')} ${total === 1 ? 'audit' : 'audits'}`;
}

function countsOf(rows: Row[]): Counts {
  const count = (status: AuditStatus) => rows.filter((row) => row.status === status).length;
  return { all: rows.length, inProgress: count('in_progress'), waiting: count('waiting'), sentBack: count('sent_back'), finished: count('finished') };
}

// The place of an audit in the list, as the server writes it too.
const markOf = ({ date, startedAt, id }: AuditRow) => `${date}|${startedAt}|${id}`;

// The same order as the server's.
export const newestFirst = (a: AuditRow, b: AuditRow) => (markOf(a) < markOf(b) ? 1 : -1);
