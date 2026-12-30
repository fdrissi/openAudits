import { beforeEach, expect, it, vi } from 'vitest';
import type { Item } from './outbox';

// The tables that are used here, in memory.
function table<T>(keyOf: (row: T) => string) {
  const rows = new Map<string, T>();
  return {
    rows,
    get: async (key: string) => rows.get(key),
    put: async (row: T) => void rows.set(keyOf(row), row),
    toArray: async () => [...rows.values()],
    filter: (match: (row: T) => boolean) => ({ toArray: async () => [...rows.values()].filter(match) }),
    bulkDelete: async (keys: string[]) => keys.forEach((key) => rows.delete(key)),
  };
}

type Row = { id: string; readAt?: string; confirmedAt?: string | null };
const tables = () => ({ sites: table<Row>(({ id }) => id), seen: table<Row>(({ id }) => id), outbox: table<Item>(({ key }) => key) });
let db: ReturnType<typeof tables> & { transaction: (mode: string, tables: unknown[], work: () => Promise<unknown>) => Promise<unknown> };

vi.mock('./db', async (original) => ({
  ...(await original<typeof import('./db')>()),
  store: () => db,
  change: async (_: unknown, work: () => Promise<void>) => {
    await work();
    return true;
  },
}));

const { dropOnes, sentOnes } = await import('./audits');
const { see } = await import('./seeing');
const { siteItem } = await import('./sending');

beforeEach(() => {
  db = { ...tables(), transaction: vi.fn((_mode, _tables, work) => work()) };
});

const read = (id: string) => ({ id: `${id}/2027-01-18`, readAt: '2027-01-18T09:00:00Z', confirmedAt: null });
const confirm = (id: string) => see({ id, day: '2027-01-18' } as Parameters<typeof see>[0], true);

it.each([
  ['still waits', false],
  ['was sent already', true],
])('keeps a message that was confirmed after it was noted, when that %s', async (_, sent) => {
  await db.seen.put(read('a'));
  await db.seen.put(read('b'));
  const noted = await sentOnes('seen');
  await confirm('a');
  const waiting = [...db.outbox.rows.keys()];
  expect(waiting).toHaveLength(1);
  if (sent) db.outbox.rows.clear();
  await dropOnes('seen', noted);
  expect([...db.seen.rows.values()]).toEqual([{ ...read('a'), confirmedAt: expect.any(String) }]);
  expect([...db.outbox.rows.keys()]).toEqual(sent ? [] : waiting);
  // Looking and deleting are one thing, so that nothing comes between them.
  expect(db.transaction).toHaveBeenLastCalledWith('rw', [db.seen, db.outbox], expect.any(Function));
  // The next time it goes.
  db.outbox.rows.clear();
  await dropOnes('seen', await sentOnes('seen'));
  expect(db.seen.rows.size).toBe(0);
});

it('keeps what waited before it was noted, and what came after', async () => {
  await db.sites.put({ id: 'sent' });
  await db.sites.put({ id: 'waits' });
  await db.outbox.put(siteItem('waits'));
  const noted = await sentOnes('site');
  expect(noted).toEqual([{ id: 'sent' }]);
  await db.sites.put({ id: 'new' });
  db.outbox.rows.clear();
  await dropOnes('site', noted);
  expect([...db.sites.rows.keys()]).toEqual(['waits', 'new']);
});
