import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { noDraft } from '../actions';
import type { ActionDetail } from '../api/types';
import type { Store } from './db';

// The tables that are used here, in memory.
function table<T extends { id: string }>() {
  const rows = new Map<string, T>();
  const where = (key: Partial<T>) => {
    const found = () => [...rows.values()].filter((row) => Object.entries(key).every(([name, value]) => row[name as keyof T] === value));
    return { count: async () => found().length, delete: async () => found().forEach(({ id }) => rows.delete(id)) };
  };
  return {
    rows,
    where,
    get: async (id: string) => rows.get(id),
    put: async (row: T) => void rows.set(row.id, row),
    delete: async (id: string) => void rows.delete(id),
    bulkGet: async (ids: string[]) => ids.map((id) => rows.get(id)),
    bulkPut: async (all: T[]) => all.forEach((row) => rows.set(row.id, row)),
    filter: () => ({ modify: async () => {} }),
    toCollection: () => ({ primaryKeys: async () => [...rows.keys()] }),
  };
}

const tables = () => ({ given: table(), changes: table(), drafts: table(), files: table(), blobs: table(), thumbs: table(), outbox: table() });
let db: ReturnType<typeof tables> & { name: string; transaction: (mode: string, tables: unknown, work: () => Promise<unknown>) => Promise<unknown> };

vi.mock('./db', async (original) => ({
  ...(await original<typeof import('./db')>()),
  store: () => db,
  change: async (_: unknown, work: () => Promise<void>) => {
    await work();
    return true;
  },
}));

const { fetchAction, saveDraft } = await import('./given');
const { keepMine } = await import('./keepGiven');

beforeEach(() => {
  db = { ...tables(), name: `audit-${expect.getState().currentTestName}`, transaction: (_mode, _tables, work) => work() };
});
afterEach(() => vi.unstubAllGlobals());

it('takes an action that is gone off the phone when its form was emptied again', async () => {
  await db.given.put({ id: 'a' });
  vi.stubGlobal('fetch', async () => Response.json({ error: { code: 'not_found', message: 'Gone.', fields: {} } }, { status: 404 }));
  for (const draft of [{ ...noDraft, text: 'New' }, { ...noDraft, status: 'closed' as const }, { ...noDraft, date: '2027-01-11' }]) {
    await saveDraft('a', draft);
    expect(await fetchAction('a')).toBe('gone');
    expect(db.given.rows.has('a')).toBe(true);
  }
  await saveDraft('a', noDraft);
  expect(db.drafts.rows.size).toBe(0);
  expect(await fetchAction('a')).toBe('gone');
  expect(db.given.rows.has('a')).toBe(false);
});

// A server that has two actions with two photos each, and answers for a photo as the test says.
function serve(photo: (id: string) => Response) {
  const asked: string[] = [];
  const photos = (...ids: string[]) => ids.map((id) => ({ id }));
  const mine = [
    { id: 'a', rev: 1, problem: photos('a1'), fix: photos('a2') },
    { id: 'b', rev: 1, problem: photos('b1', 'b2'), fix: [] },
  ] as unknown as ActionDetail[];
  vi.stubGlobal('fetch', async (path: string) => {
    const id = /files\/(\w+)\/thumb/.exec(path)?.[1];
    if (!id) return Response.json(mine);
    asked.push(id);
    return photo(id);
  });
  return asked;
}

const thumbs = () => [...db.thumbs.rows.keys()];

it.each([404, 410, 500])('keeps the other photos when one is answered with %d', async (status) => {
  serve((id) => (id === 'a1' ? new Response(null, { status }) : new Response('jpeg')));
  await keepMine(db as unknown as Store);
  expect(thumbs()).toEqual(['a2', 'b1', 'b2']);
});

it('stops when the server is not reached or the person is signed out, and goes on from there the next time', async () => {
  const lost = () => {
    throw new TypeError('Failed to fetch');
  };
  for (const stop of [lost, () => new Response(null, { status: 401 })]) {
    db.thumbs.rows.clear();
    const asked = serve((id) => (id === 'a2' ? stop() : new Response('jpeg')));
    await keepMine(db as unknown as Store);
    expect(asked).toEqual(['a1', 'a2']);
    expect(thumbs()).toEqual(['a1']);
  }
  const asked = serve(() => new Response('jpeg'));
  await keepMine(db as unknown as Store);
  expect(asked).toEqual(['a2', 'b1', 'b2']);
});
