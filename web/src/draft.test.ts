import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { setPerson } from './api/client';
import type { Content, Draft } from './api/types';
import * as build from './building';
import { setConnection } from './connection';
import { DraftKeeper } from './draft';

const empty: Content = { sections: [{ id: 's1', name: 'Kitchen', groups: [{ id: 'g1', name: '', questions: [] }] }] };
const named = (name: string): Content => ({ sections: empty.sections.map((section) => ({ ...section, name })) });
const rename = (name: string) => () => named(name);

// A server with one draft. What happens to the next request can be set: it is refused, or its answer gets lost.
let stored: Draft;
let puts: string[];
let next: ('lost' | 'down' | number)[];
let hold: Promise<void> | null;
// The answer to a load is what the server had when it was asked, however late it comes.
let holdLoad: Promise<void> | null;
let most: number;

beforeEach(() => {
  vi.useFakeTimers();
  setPerson('ann');
  stored = { id: 'c1', name: 'Food', content: empty, rev: 0, changedBy: '', changedAt: '', published: null };
  puts = [];
  next = [];
  hold = null;
  holdLoad = null;
  most = 0;
  let open = 0;
  vi.stubGlobal('fetch', async (path: string, { method, body }: { method: string; body?: string }) => {
    const refuse = (status: number, code = '') => Response.json({ error: { code, message: `Error ${status}`, fields: {} } }, { status });
    const mishap = method === 'GET' ? undefined : next.shift();
    if (mishap === 'down') throw new TypeError('Failed to fetch');
    if (typeof mishap === 'number') return refuse(mishap);
    if (method === 'GET') {
      const seen = stored;
      await holdLoad;
      return Response.json(seen);
    }
    const sent = JSON.parse(body!) as { content: Content; rev: number };
    if (path.endsWith('/publish')) {
      if (sent.rev !== stored.rev) return refuse(409, 'changed');
      const fresh = stored.published?.rev !== sent.rev;
      if (fresh) stored = { ...stored, published: { number: (stored.published?.number ?? 0) + 1, publishedAt: '', rev: sent.rev } };
      return Response.json({ ...stored.published, new: fresh });
    }
    most = Math.max(most, ++open);
    await hold;
    open--;
    puts.push(sent.content.sections[0]!.name);
    if (JSON.stringify(sent.content) !== JSON.stringify(stored.content)) {
      if (sent.rev !== stored.rev) return refuse(409, 'changed');
      stored = { ...stored, content: sent.content, rev: stored.rev + 1 };
    }
    if (mishap === 'lost') throw new TypeError('Failed to fetch');
    return Response.json({ rev: stored.rev });
  });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  setConnection({ offline: false, signedOut: false });
});

async function opened(): Promise<DraftKeeper> {
  const keeper = new DraftKeeper('ann', 'c1');
  await keeper.open();
  return keeper;
}

const kept = () => stored.content.sections[0]!.name;

test('saves one second after the last change', async () => {
  const keeper = await opened();
  for (const name of ['A', 'AB', 'ABC']) {
    keeper.edit(rename(name));
    await vi.advanceTimersByTimeAsync(900);
  }
  expect([puts, keeper.get().status]).toEqual([[], 'unsaved']);
  await vi.advanceTimersByTimeAsync(100);
  expect([puts, keeper.get().status, keeper.get().rev, keeper.unsaved]).toEqual([['ABC'], 'saved', 1, false]);
});

test('sends one request at a time, and what was typed meanwhile after it', async () => {
  const keeper = await opened();
  let release = () => {};
  hold = new Promise((resolve) => (release = resolve));
  keeper.edit(rename('A'));
  await vi.advanceTimersByTimeAsync(1000);
  keeper.edit(rename('AB'));
  await vi.advanceTimersByTimeAsync(5000);
  expect([puts, keeper.get().status]).toEqual([[], 'saving']);
  release();
  await vi.advanceTimersByTimeAsync(0);
  expect([puts, kept(), keeper.get().status, most]).toEqual([['A', 'AB'], 'AB', 'saved', 1]);
});

test('keeps what was typed without a connection and sends it by itself later', async () => {
  const keeper = await opened();
  next = ['down', 'down'];
  keeper.edit(rename('A'));
  await vi.advanceTimersByTimeAsync(1000);
  expect([keeper.get().status, keeper.unsaved]).toEqual(['stuck', true]);
  expect(keeper.get().problem).toContain('No connection');
  keeper.edit(rename('AB'));
  await vi.advanceTimersByTimeAsync(10_000);
  expect([kept(), keeper.get().status, keeper.get().problem]).toEqual(['AB', 'saved', '']);
});

test('a lost answer is no conflict, also when more was typed since', async () => {
  const keeper = await opened();
  next = ['lost'];
  keeper.edit(rename('A'));
  await vi.advanceTimersByTimeAsync(1000);
  expect(kept()).toBe('A');
  keeper.edit(rename('AB'));
  await vi.advanceTimersByTimeAsync(5000);
  expect([kept(), keeper.get().status, stored.rev]).toEqual(['AB', 'saved', 2]);
});

test('somebody else changed it: the other version or mine', async () => {
  for (const choice of ['useOther', 'keepMine'] as const) {
    const keeper = await opened();
    stored = { ...stored, content: named('Other'), rev: stored.rev + 1, changedBy: 'Bob Reed' };
    keeper.edit(rename(`Mine ${choice}`));
    await vi.advanceTimersByTimeAsync(1000);
    expect([keeper.get().status, keeper.get().other?.changedBy, kept()]).toEqual(['conflict', 'Bob Reed', 'Other']);
    // Going on typing sends nothing until the person chose.
    keeper.edit((content) => build.addSection(content));
    await vi.advanceTimersByTimeAsync(5000);
    expect(kept()).toBe('Other');
    await keeper[choice]();
    expect(keeper.get().status).toBe('saved');
    expect(kept()).toBe(choice === 'useOther' ? 'Other' : `Mine ${choice}`);
    expect(keeper.get().content).toEqual(stored.content);
    expect(stored.content.sections).toHaveLength(choice === 'useOther' ? 1 : 2);
  }
});

// Holds the answers to every load from now on. Letting go of them brings what the server had when it was asked.
function heldLoads(): () => Promise<void> {
  let release = () => {};
  holdLoad = new Promise((resolve) => (release = resolve));
  return async () => {
    release();
    holdLoad = null;
    await vi.advanceTimersByTimeAsync(0);
  };
}

test('a late load puts nothing older over what was typed, saved or published since', async () => {
  const keeper = await opened();
  let release = heldLoads();
  void keeper.open();
  keeper.edit(rename('A'));
  await vi.advanceTimersByTimeAsync(1000);
  expect([kept(), keeper.unsaved]).toEqual(['A', false]);
  await release();
  expect([keeper.get().content, keeper.get().rev, keeper.get().status]).toEqual([named('A'), 1, 'saved']);
  // What comes next is no conflict.
  const question = { ...build.newQuestion(), text: 'Clean?' };
  keeper.edit((content) => build.addQuestion(content, 's1', question));
  await vi.advanceTimersByTimeAsync(1000);
  expect([keeper.get().status, stored.rev]).toEqual(['saved', 2]);

  release = heldLoads();
  void keeper.open();
  await keeper.publish();
  await release();
  expect(keeper.get().published).toEqual(expect.objectContaining({ number: 1, rev: 2 }));

  // With nothing done since, what somebody else changed comes in. Of two loads the later one counts.
  release = heldLoads();
  void keeper.open();
  stored = { ...stored, content: named('Other'), rev: 3 };
  void keeper.open();
  await release();
  expect([keeper.get().content, keeper.get().rev]).toEqual([named('Other'), 3]);
});

test('a late load of the other version changes nothing once the conflict is over or a newer one began', async () => {
  const keeper = await opened();
  stored = { ...stored, content: named('Other'), rev: 1 };
  const release = heldLoads();
  keeper.edit(rename('Mine'));
  await vi.advanceTimersByTimeAsync(1000);
  expect([keeper.get().status, keeper.get().other]).toEqual(['conflict', null]);
  // Typing goes on. Nothing is there to choose from yet, so choosing asks again, and that answer comes first.
  keeper.edit(rename('Mine and more'));
  holdLoad = null;
  stored = { ...stored, content: named('Newer'), rev: 2 };
  await keeper.keepMine();
  expect(keeper.get().other?.rev).toBe(2);
  await release();
  expect(keeper.get().other?.rev).toBe(2);
  await keeper.keepMine();
  expect([kept(), keeper.get().status, keeper.get().other]).toEqual(['Mine and more', 'saved', null]);
});

test('typing while the other version loads does not turn it away', async () => {
  const keeper = await opened();
  stored = { ...stored, content: named('Other'), rev: 1 };
  const release = heldLoads();
  keeper.edit(rename('Mine'));
  await vi.advanceTimersByTimeAsync(1000);
  keeper.edit(rename('Mine and more'));
  await release();
  expect([keeper.get().status, keeper.get().other?.rev]).toEqual(['conflict', 1]);
});

test('says that it is not certain when the answer to publishing never came', async () => {
  const content = build.addQuestion(empty, 's1', { ...build.newQuestion(), text: 'Clean?' });
  stored = { ...stored, content, rev: 1 };
  const keeper = await opened();
  for (const mishap of ['down', 503] as const) {
    next = [mishap];
    expect(await keeper.publish()).toEqual({ said: expect.stringContaining('may already be published') });
  }
  next = [400];
  expect(await keeper.publish()).toEqual({ said: 'Not published. Error 400' });
  expect(await keeper.publish()).toEqual({ said: 'Published as version 1. Phones update by themselves.' });
});

test('waits for the same person after the sign-in ran out, and never saves for another one', async () => {
  const keeper = await opened();
  next = [401];
  keeper.edit(rename('A'));
  await vi.advanceTimersByTimeAsync(1000);
  expect(keeper.get().problem).toContain('Sign in again');
  setPerson('bob');
  expect(await keeper.save()).toBe(false);
  await vi.advanceTimersByTimeAsync(60_000);
  expect(puts).toEqual([]);
  setPerson('ann');
  await keeper.open();
  await vi.advanceTimersByTimeAsync(0);
  expect([kept(), keeper.get().status]).toEqual(['A', 'saved']);
});

test('publishing saves first, and says when there is nothing new', async () => {
  const keeper = await opened();
  expect(await keeper.publish()).toEqual({ faults: [expect.objectContaining({ field: 'questions' })], content: empty });
  const question = { ...build.newQuestion(), text: 'Clean?' };
  keeper.edit((content) => build.addQuestion(content, 's1', question));
  expect(await keeper.publish()).toEqual({ said: 'Published as version 1. Phones update by themselves.' });
  expect([stored.rev, stored.published?.rev]).toEqual([1, 1]);
  expect(await keeper.publish()).toEqual({ said: 'Phones already use this as version 1. Nothing has changed since.' });
  stored = { ...stored, content: named('Other'), rev: 2 };
  expect(await keeper.publish()).toBeNull();
  await vi.advanceTimersByTimeAsync(0);
  expect(keeper.get().status).toBe('conflict');
  await keeper.keepMine();
  expect(stored.content).toEqual(keeper.get().content);
  expect(stored.content.sections[0]!.name).toBe('Kitchen');
});
