import { expect, it, vi } from 'vitest';
import { ApiError } from '../api/client';
import type { ErrorDetail, Missing } from '../api/types';
import { rest, Sender, waitAfter, type Item, type Outbox } from './outbox';

// An outbox in memory, a clock that only moves when told to, and a server that answers as each test says.
function setUp(items: Partial<Item>[], answer: (path: string, tries: number) => unknown = () => ({})) {
  const waiting = new Map<string, Item>();
  const put = (item: Partial<Item>) => {
    const { kind = 'answer', auditId = 'a', id = 'x' } = item;
    const key = `${kind}:${auditId}:${id}`;
    waiting.set(key, { key, kind, auditId, id, rev: 1, after: '', at: 0, problem: null, ...item });
  };
  items.forEach(put);
  const clock = { now: 1_000_000 };
  const asked: string[] = [];
  const signedOut: number[] = [];
  const outbox: Outbox = {
    items: async () => [...waiting.values()],
    load: async (key) => {
      const item = waiting.get(key);
      return item ? { item, request: { method: item.kind === 'remove' || item.kind === 'unfile' ? 'DELETE' : 'PUT', path: item.id, body: { rev: item.rev } } } : null;
    },
    sent: async (item) => {
      if (waiting.get(item.key)?.rev === item.rev) waiting.delete(item.key);
    },
    refused: async (item, problem) => {
      if (waiting.get(item.key)?.rev === item.rev) waiting.set(item.key, { ...item, problem });
    },
    sendAgain: async (_, missing) => {
      missing.answers.forEach((id) => put({ id }));
      missing.files.forEach((id) => put({ kind: 'file', id }));
    },
  };
  const sender = () =>
    new Sender({
      outbox,
      send: async ({ method, path, body }) => {
        asked.push(`${method === 'PUT' ? '' : `${method} `}${path} ${(body as { rev: number }).rev}`);
        return await answer(path, asked.length);
      },
      onSignedOut: () => signedOut.push(clock.now),
      lock: `test ${expect.getState().currentTestName}`,
      now: () => clock.now,
      random: () => 0,
    });
  // As the store does it: everything of the audit goes, and one item stays.
  const remove = (auditId: string) => {
    for (const [key, item] of waiting) if (item.auditId === auditId) waiting.delete(key);
    put({ kind: 'remove', id: 'audit', auditId });
  };
  return { waiting, put, remove, clock, asked, signedOut, outbox, sender };
}

function refuse(status: number, detail: Partial<ErrorDetail> = {}): never {
  throw new ApiError(status, { code: 'x', message: 'No.', fields: {}, ...detail });
}

it('sends an email after the finish, and not while that is refused', async () => {
  const items = [
    { kind: 'send' as const, id: 'send' },
    { kind: 'finish' as const, id: 'finish' },
    { kind: 'answer' as const, id: 'answer' },
  ];
  const { sender, asked } = setUp(items);
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['answer 1', 'finish 1', 'send 1']);

  const refused = setUp(items, (path) => (path === 'finish' ? refuse(422) : {}));
  expect(await refused.sender().run()).toBeNull();
  expect(refused.asked).toEqual(['answer 1', 'finish 1']);
  expect([...refused.waiting.keys()]).toEqual(['send:a:send', 'finish:a:finish']);
});

it('does not let one email of an audit hold up another', async () => {
  const { sender, asked, waiting } = setUp(
    [
      { kind: 'send', id: 'first' },
      { kind: 'send', id: 'second' },
    ],
    (path) => (path === 'first' ? refuse(422, { message: 'Choose who gets it.' }) : {}),
  );
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['first 1', 'second 1']);
  expect([...waiting.values()].map(({ id, problem }) => [id, problem])).toEqual([['first', 'Choose who gets it.']]);
});

it('sends the site, the audit, the answers, the actions and then the finish', async () => {
  const { sender, asked, waiting } = setUp([
    { kind: 'finish', id: 'finish' },
    { kind: 'action', id: 'action' },
    { kind: 'answer', id: 'answer' },
    { kind: 'audit', id: 'audit', after: 'site::site' },
    { kind: 'site', id: 'site', auditId: '' },
  ]);
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['site 1', 'audit 1', 'answer 1', 'action 1', 'finish 1']);
  expect(waiting.size).toBe(0);
});

it('sends that a message was read after everything else, and is not held up by an audit or in its way', async () => {
  const { sender, asked, waiting } = setUp(
    [
      { kind: 'seen', id: 'late', auditId: '' },
      { kind: 'seen', id: 'read', auditId: '' },
      { kind: 'seen', id: 'gone', auditId: '' },
      { kind: 'answer', id: 'answer' },
      { kind: 'finish', id: 'finish' },
    ],
    (path) => (path === 'answer' ? refuse(422) : path === 'late' ? refuse(409, { message: 'It was stopped.' }) : path === 'gone' ? refuse(404) : {}),
  );
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['answer 1', 'gone 1', 'late 1', 'read 1']);
  // One that is not there for this person any more leaves nothing to say.
  expect([...waiting.values()].map(({ id, problem }) => [id, problem])).toEqual([
    ['late', 'It was stopped.'],
    ['answer', 'No.'],
    ['finish', null],
  ]);
});

it('takes an audit away before it sends the next one for the same planned day', async () => {
  const { sender, asked, remove, put } = setUp([{ kind: 'answer', id: 'old', auditId: 'before' }]);
  remove('before');
  put({ kind: 'audit', id: 'after', auditId: 'after' });
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['DELETE audit 1', 'after 1']);
});

it('lets quick changes rest, and sends only the last', async () => {
  const { sender, asked, put, clock } = setUp([]);
  const one = sender();
  for (let rev = 1; rev <= 10; rev++) {
    put({ rev, at: clock.now });
    expect(await one.run()).toBe(rest);
    clock.now += 50;
  }
  clock.now += rest;
  await one.run();
  expect(asked).toEqual(['x 10']);
});

it('sends an answer again that changed while it was on its way', async () => {
  const test = setUp([{ rev: 1 }], (_, tries) => {
    if (tries === 1) test.put({ rev: 2 });
  });
  await test.sender().run();
  expect(test.asked).toEqual(['x 1', 'x 2']);
  expect(test.waiting.size).toBe(0);
});

it('waits longer after each failure, from 2 seconds to 5 minutes', async () => {
  const { sender, clock } = setUp([{}], () => refuse(0));
  const one = sender();
  const waits: number[] = [];
  for (let i = 0; i < 10; i++) {
    const wait = (await one.run())!;
    waits.push(wait);
    clock.now += wait;
  }
  expect(waits.slice(0, 4)).toEqual([2_000, 4_000, 8_000, 16_000]);
  expect(waits.at(-1)).toBe(200_000);
  expect(waitAfter(1, 0.999)).toBeLessThan(3_000);
  expect(waitAfter(50, 1)).toBe(300_000);
});

it('keeps a refused item with the reason, and holds back only what comes after it', async () => {
  const { sender, asked, waiting } = setUp(
    [{ id: 'bad' }, { id: 'good' }, { kind: 'finish', id: 'finish' }, { id: 'other', auditId: 'b' }, { kind: 'finish', id: 'other finish', auditId: 'b' }],
    (path) => path === 'bad' && refuse(422, { message: 'This answer is not one of the choices.' }),
  );
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['bad 1', 'good 1', 'other 1', 'other finish 1']);
  expect([...waiting.values()].map(({ id, problem }) => [id, problem])).toEqual([
    ['bad', 'This answer is not one of the choices.'],
    ['finish', null],
  ]);
});

it('goes on with the rest when the server fails on one thing', async () => {
  const { sender, asked, clock } = setUp([{ id: 'bad' }, { id: 'good' }], (path, tries) => path === 'bad' && tries < 3 && refuse(500));
  const one = sender();
  expect(await one.run()).toBe(2_000);
  expect(asked).toEqual(['bad 1', 'good 1']);
  clock.now += 2_000;
  await one.run();
  expect(asked).toEqual(['bad 1', 'good 1', 'bad 1']);
});

it('stops when the person is signed out, and keeps everything', async () => {
  const { sender, asked, waiting, signedOut } = setUp([{ id: 'one' }, { id: 'two' }], () => refuse(401));
  expect(await sender().run()).toBeNull();
  expect([asked.length, waiting.size, signedOut.length]).toEqual([1, 2, 1]);
});

it('sends what the server says is missing, and then finishes', async () => {
  const missing: Missing = { audit: false, answers: ['lost'], actions: [], files: [] };
  const { sender, asked, clock, waiting } = setUp([{ kind: 'finish', id: 'finish' }], (_, tries) => tries === 1 && refuse(409, { missing }));
  const one = sender();
  clock.now += (await one.run())!;
  expect(await one.run()).toBeNull();
  expect(asked).toEqual(['finish 1', 'lost 1', 'finish 1']);
  expect(waiting.size).toBe(0);
});

it('sends nothing twice from two tabs', async () => {
  const items = Array.from({ length: 20 }, (_, i) => ({ id: `q${i}` }));
  const { sender, asked } = setUp(items, () => new Promise((done) => setTimeout(done, 1)));
  await Promise.all([sender().run(), sender().run()]);
  expect(asked).toHaveLength(20);
  expect(new Set(asked).size).toBe(20);
});

it('sends files one at a time after the actions, each with its details first, and then the finish', async () => {
  let running = 0;
  const { sender, asked } = setUp(
    [
      { kind: 'finish', id: 'finish' },
      { kind: 'content', id: 'photo 1' },
      { kind: 'content', id: 'photo 2' },
      { kind: 'file', id: 'photo 2', rev: 3 },
      { kind: 'file', id: 'photo 1', rev: 2 },
      { kind: 'unfile', id: 'photo 0' },
      { kind: 'action', id: 'action' },
      { kind: 'answer', id: 'answer' },
    ],
    async () => {
      expect(++running).toBe(1);
      await new Promise((done) => setTimeout(done, 1));
      running--;
    },
  );
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['answer 1', 'action 1', 'DELETE photo 0 1', 'photo 1 2', 'photo 2 3', 'photo 1 1', 'photo 2 1', 'finish 1']);
});

it('takes a photo away before it sends a new one, also when that has to be tried again', async () => {
  const items: Partial<Item>[] = [
    { kind: 'file', id: 'new' },
    { kind: 'content', id: 'new' },
    { kind: 'unfile', id: 'old' },
    { kind: 'file', id: 'other', auditId: 'b' },
    { kind: 'finish', id: 'finish' },
  ];
  const { sender, asked, clock, waiting } = setUp(items, (_, tries) => tries === 1 && refuse(500));
  const one = sender();
  clock.now += (await one.run())!;
  expect(asked).toEqual(['DELETE old 1', 'other 1']);
  expect(await one.run()).toBeNull();
  expect(asked.slice(2)).toEqual(['DELETE old 1', 'new 1', 'new 1', 'finish 1']);
  expect(waiting.size).toBe(0);
});

it('takes a photo away first when the finish asks for another one', async () => {
  const missing: Missing = { audit: false, answers: [], actions: [], files: ['lost'] };
  const test = setUp([{ kind: 'finish', id: 'finish' }], (_, tries) => {
    if (tries > 1) return;
    // Removed while the finish was on its way.
    test.put({ kind: 'unfile', id: 'old' });
    refuse(409, { missing });
  });
  const one = test.sender();
  test.clock.now += (await one.run())!;
  expect(await one.run()).toBeNull();
  expect(test.asked).toEqual(['finish 1', 'DELETE old 1', 'lost 1', 'finish 1']);
});

it('holds up only the finish for a file that is refused', async () => {
  const { sender, asked, waiting } = setUp(
    [
      { kind: 'file', id: 'bad' },
      { kind: 'content', id: 'bad' },
      { kind: 'file', id: 'good' },
      { kind: 'content', id: 'good' },
      { kind: 'finish', id: 'finish' },
      { kind: 'finish', id: 'other finish', auditId: 'b' },
    ],
    (path, tries) => path === 'bad' && tries > 1 && refuse(422, { message: 'This is not a photo.' }),
  );
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['bad 1', 'good 1', 'bad 1', 'good 1', 'other finish 1']);
  expect([...waiting.values()].map(({ kind, problem }) => [kind, problem])).toEqual([
    ['content', 'This is not a photo.'],
    ['finish', null],
  ]);
});

it('sends a file again that did not arrive whole', async () => {
  const { sender, asked, clock, waiting } = setUp([{ kind: 'content', id: 'photo' }], (_, tries) => tries === 1 && refuse(422, { code: 'mismatch' }));
  const one = sender();
  clock.now += (await one.run())!;
  expect(await one.run()).toBeNull();
  expect(asked).toEqual(['photo 1', 'photo 1']);
  expect(waiting.size).toBe(0);
});

it('removes a photo at each stage of sending, and leaves nothing behind', async () => {
  // How many requests have gone when the person removes it: none, its details, or its bytes as well.
  for (const stage of [0, 1, 2]) {
    const removeFile = () => {
      for (const kind of ['file', 'content']) test.waiting.delete(`${kind}:a:photo`);
      test.put({ kind: 'unfile', id: 'photo' });
    };
    const test = setUp([{ kind: 'file', id: 'photo' }, { kind: 'content', id: 'photo' }, { kind: 'finish', id: 'finish' }], (_, tries) => {
      // The server never heard of it, when it went before anything was sent.
      if (stage === 0 && tries === 1) refuse(404);
      if (stage > 0 && tries === stage) removeFile();
    });
    if (stage === 0) removeFile();
    expect(await test.sender().run(), `${stage}`).toBeNull();
    expect(test.asked, `${stage}`).toEqual([...Array.from({ length: stage }, () => 'photo 1'), 'DELETE photo 1', 'finish 1']);
    expect(test.waiting.size, `${stage}`).toBe(0);
  }
});

it('sends what was done with an action in the order it was done, each after its photos', async () => {
  const { sender, asked, waiting } = setUp([
    { kind: 'change', id: 'a second', auditId: 'fix', after: 'change:fix:b first' },
    { kind: 'change', id: 'b first', auditId: 'fix' },
    { kind: 'content', id: 'photo', auditId: 'fix' },
    { kind: 'file', id: 'photo', auditId: 'fix' },
    { kind: 'unfile', id: 'old', auditId: 'fix' },
    { kind: 'change', id: 'other', auditId: 'another fix' },
    // Of an audit, from before.
    { kind: 'finish', id: 'finish' },
    { kind: 'action', id: 'action' },
    { kind: 'audit', id: 'audit' },
  ]);
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['audit 1', 'action 1', 'DELETE old 1', 'photo 1', 'photo 1', 'b first 1', 'a second 1', 'other 1', 'finish 1']);
  expect(waiting.size).toBe(0);
});

it('holds back what was done after a change that is refused, and only with that action', async () => {
  const { sender, asked, waiting } = setUp(
    [
      { kind: 'change', id: 'first', auditId: 'fix' },
      { kind: 'change', id: 'second', auditId: 'fix', after: 'change:fix:first' },
      { kind: 'change', id: 'other', auditId: 'another fix' },
    ],
    (path) => path === 'first' && refuse(409, { message: 'Somebody changed this action in the meantime.' }),
  );
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['first 1', 'other 1']);
  expect([...waiting.values()].map(({ id, problem }) => [id, problem])).toEqual([
    ['first', 'Somebody changed this action in the meantime.'],
    ['second', null],
  ]);
});

it('sends the settings of a person whatever waits with an audit or a site', async () => {
  const { sender, asked } = setUp([{ kind: 'site', id: 'site', auditId: '' }, { kind: 'settings', id: 'settings', auditId: '' }], (path) => path === 'site' && refuse(422));
  await sender().run();
  expect(asked).toEqual(['settings 1', 'site 1']);
});

it('is done with removing an audit that the server never had', async () => {
  const { sender, asked, waiting, remove } = setUp([{ kind: 'audit', id: 'audit' }, { id: 'one' }, { kind: 'action', id: 'fix' }, { id: 'other', auditId: 'b' }], (path) => path === 'audit' && refuse(404));
  remove('a');
  expect(await sender().run()).toBeNull();
  expect(asked).toEqual(['DELETE audit 1', 'other 1']);
  expect(waiting.size).toBe(0);
});

it('removes an audit after the change that was on its way, whatever came of that', async () => {
  const missing: Missing = { audit: false, answers: [], actions: [], files: [] };
  for (const [name, end] of Object.entries({ arrived: () => ({}), refused: () => refuse(422), 'asked for more': () => refuse(409, { missing }), 'lost the server': () => refuse(0) })) {
    const test = setUp([{ kind: 'audit', id: 'audit' }, { id: 'one' }], (_, tries) => {
      if (tries > 1) return;
      test.remove('a');
      return end();
    });
    const one = test.sender();
    test.clock.now += (await one.run()) ?? 0;
    await one.run();
    expect(test.asked, name).toEqual(['audit 1', 'DELETE audit 1']);
    expect(test.waiting.size, name).toBe(0);
  }
});

it('tries again by itself after an error that nobody expected, and shows it', async () => {
  const shown = vi.spyOn(console, 'error').mockImplementation(() => {});
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  try {
    const { sender, asked, outbox, clock } = setUp([{}]);
    const error = new Error('The store cannot be read.');
    const items = outbox.items;
    let reads = 0;
    outbox.items = async () => {
      if (++reads <= 2) throw error;
      return items();
    };
    const one = sender();
    one.wake();
    for (const wait of [0, 2_000, 4_000]) {
      const before = reads;
      clock.now += wait;
      if (wait > 0) vi.advanceTimersByTime(wait - 1);
      expect(reads, 'before its time').toBe(before);
      vi.advanceTimersByTime(1);
      await settled(() => reads > before && (reads > 2 ? asked.length > 0 : vi.getTimerCount() > 0));
    }
    expect(asked).toEqual(['x 1']);
    expect(shown.mock.calls).toEqual([[error], [error]]);
    one.stop();
  } finally {
    vi.useRealTimers();
    shown.mockRestore();
  }
});

// Waits for work that no timer holds up.
async function settled(done: () => boolean): Promise<void> {
  for (let i = 0; i < 1_000 && !done(); i++) await new Promise((next) => setImmediate(next));
  expect(done()).toBe(true);
}
