import { useEffect, useRef, useState } from 'react';
import { ApiError, request } from './api/client';

type Loaded<Row, List> = { key: string; pages: number; rows: Row[]; total: number; last: List };

const typingPause = 250;

// The rows that match a filter, page by page from the server. rowsOf takes them out of an answer.
export function useRows<Row extends { id: string }, List extends { total: number }>(path: string, filter: { search: string } & Record<string, string>, rowsOf: (list: List) => Row[]) {
  const search = filter.search.trim();
  const key = String(new URLSearchParams({ ...filter, search }));
  const [loaded, setLoaded] = useState<Loaded<Row, List> | null>(null);
  const [problem, setProblem] = useState('');
  const [loading, setLoading] = useState(false);
  // What is asked for now, also for a reload that began before the filter changed. The turn goes up with every
  // question, so that the answer to an earlier one comes too late.
  const asked = useRef({ key, turn: 0 });

  async function load(page: number): Promise<void> {
    const own = ++asked.current.turn;
    const { key } = asked.current;
    const late = () => asked.current.turn !== own;
    setLoading(true);
    try {
      const next = await request<List>('GET', `${path}?${key}&page=${page}`);
      if (late()) return;
      setProblem('');
      setLoaded((before) => {
        const rows = page > 0 && before?.key === key ? before.rows : [];
        const there = new Set(rows.map(({ id }) => id));
        // A row that was added in between moves the others on, so one can come twice.
        return { key, pages: page + 1, total: next.total, last: next, rows: [...rows, ...rowsOf(next).filter(({ id }) => !there.has(id))] };
      });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      if (!late()) setProblem(error.message);
    } finally {
      if (!late()) setLoading(false);
    }
  }

  useEffect(() => {
    asked.current = { key, turn: asked.current.turn + 1 };
    const timer = setTimeout(() => void load(0), search ? typingPause : 0);
    return () => clearTimeout(timer);
  }, [key]);

  return {
    rows: loaded?.rows ?? null,
    total: loaded?.total ?? 0,
    // The newest answer, for what else it says.
    last: loaded?.last ?? null,
    // The rows of before stay until the next ones are there.
    current: loaded?.key === key,
    problem,
    reload: () => void load(0),
    replace: (row: Row) => setLoaded((before) => before && { ...before, rows: before.rows.map((one) => (one.id === row.id ? row : one)) }),
    more: loaded && !loading && loaded.rows.length < loaded.total ? () => void load(loaded.pages) : null,
  };
}
