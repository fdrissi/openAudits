import type { Browser, Page } from '@playwright/test';
import type { AuditReport, Bootstrap } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, question, signIn, startAudit } from './app';
import { actionOf, dayFromNow, get, giveActions, step } from './given';
import { installed, kept, signal, test, type Phone } from './phone';
import { addPhotos, fridge } from './pictures';
import type { OwnServer } from './server';

// What somebody does with an action while there is no signal. The app is the built one, with its service worker, and
// each test has a server that it stops and starts.

const unsentOn = (page: Page) => page.getByRole('region', { name: 'Could not be sent' });
const newPhoto = (page: Page) => page.getByRole('img', { name: 'New photo 1', exact: true });

// An installed app with one action of the person's own on it, closed, and a server that is gone.
async function givenAndGone(phone: Phone, server: OwnServer): Promise<{ id: string; photo: Buffer }> {
  const page = await phone.open();
  await signIn(page);
  await installed(page);
  const photo = await fridge(page, 'Lock', 800, 600);
  const [id] = await giveActions(page, [{ question: 'Back door locks', text: 'Put a new lock on the back door.', due: 2, photo }]);
  await page.reload();
  await expect.poll(() => kept(page, 'given', 'thumbs')).toEqual([1, 1]);
  await phone.close();
  await server.stop();
  return { id: id!, photo };
}

// Fixed, with a comment and a photo, from the list.
async function fix(page: Page, photo: Buffer): Promise<void> {
  await page.getByRole('link', { name: 'Actions', exact: true }).click();
  await page.getByRole('button', { name: /^Open/ }).click();
  await page.getByRole('link', { name: /Back door locks/ }).click();
  const problem = page.getByRole('img', { name: /Photo of the problem/ });
  await expect.poll(() => problem.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(320);
  await page.getByRole('button', { name: 'Fixed', exact: true }).click();
  await page.getByLabel('Comments').fill('New lock is on.');
  await page.locator('main input[type=file]').setInputFiles({ name: 'New lock.jpg', mimeType: 'image/jpeg', buffer: photo });
  await expect(newPhoto(page)).toBeVisible();
  await page.getByRole('button', { name: 'Close action' }).click();
  await expect(page.getByRole('heading', { name: 'Status: Closed' })).toBeVisible();
}

// The fix is on the server once, with its photo, and nothing of it waits on the phone.
async function expectFixedOnce(page: Page, id: string): Promise<void> {
  await expect.poll(async () => (await actionOf(page, id)).status).toBe('closed');
  const { events, fix } = await actionOf(page, id);
  expect(events.filter(({ what }) => what === 'fixed').map(({ text }) => text)).toEqual(['New lock is on.']);
  expect(fix).toHaveLength(1);
  await expect.poll(() => kept(page, 'changes', 'drafts', 'files', 'blobs', 'outbox')).toEqual([0, 0, 0, 0, 0]);
}

test('a fix with a photo and a comment, made with no signal, arrives once', async ({ server, phone }) => {
  const { id, photo } = await givenAndGone(phone, server);
  let page = await phone.open();
  await fix(page, photo);
  await expect(page.getByText('Saved on this device. It is sent when there is a connection.')).toBeVisible();
  await expectNoSidewaysScroll(page);

  // Closed, and opened again before there is a signal: it is as it was left.
  await phone.close();
  page = await phone.open(`/actions/${id}`);
  await expect(page.getByText(/^Closed, with Amara/)).toBeVisible();
  await expect(page.getByText('New lock is on.')).toBeVisible();
  await expect(page.getByRole('img', { name: /Photo of the fix/ })).toBeVisible();
  await phone.close();

  // The server takes it, and the phone never hears of it. So it sends the same thing again.
  await server.start();
  const lost = server.next(/^PUT .*\/changes\//, 'no reply');
  page = await phone.open(`/actions/${id}`);
  await lost;
  await phone.close();
  page = await phone.open(`/actions/${id}`);
  await expectFixedOnce(page, id);
  expect(server.taken(/^PUT .*\/changes\//)).toBe(2);
  await expect(page.getByText(/^Saved on this device/)).toHaveCount(0);
  await expect(page.getByRole('img', { name: /Photo of the fix/ })).toBeVisible();
});

async function onAnotherDevice(browser: Browser, server: OwnServer, work: (page: Page) => Promise<void>): Promise<void> {
  const context = await browser.newContext({ baseURL: server.url });
  const page = await context.newPage();
  await page.goto('/');
  await signIn(page);
  await work(page);
  await context.close();
}

test('a fix that does not fit any more stays with its reason, text and photo, and can be used again', async ({ server, phone, browser }) => {
  const { id, photo } = await givenAndGone(phone, server);
  let page = await phone.open();
  await fix(page, photo);
  await phone.close();
  await server.start();
  await onAnotherDevice(browser, server, (other) => step(other, id, { step: 'start', text: 'The lock is ordered.' }));

  page = await phone.open();
  // Today says so, and leads to it.
  await page.getByRole('link', { name: 'Open the action' }).click();
  const unsent = unsentOn(page);
  await expect(unsent).toContainText('Somebody changed this action in the meantime.');
  await expect(unsent).toContainText('New lock is on.');
  await expect(unsent.getByRole('img', { name: /Photo not sent/ })).toBeVisible();
  // The rest of the page is what the server has now.
  await expect(page.getByText('The lock is ordered.')).toBeVisible();
  await expect(page.getByText(/^In progress/).first()).toBeVisible();
  expect((await actionOf(page, id)).events.map(({ what }) => what)).toEqual(['given', 'start']);

  await phone.close();
  page = await phone.open(`/actions/${id}`);
  await expect(unsentOn(page)).toContainText('New lock is on.');
  await page.getByRole('button', { name: 'Use it again' }).click();
  await expect(unsentOn(page)).toHaveCount(0);
  await expect(page.getByLabel('Comments')).toHaveValue('New lock is on.');
  await expect(newPhoto(page)).toBeVisible();
  await page.getByRole('button', { name: 'Close action' }).click();
  await expectFixedOnce(page, id);
});

test('what waits from the version before actions could be changed arrives in its order after the update', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  await phone.close();
  await server.stop();

  page = await phone.open();
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  await addPhotos(page, 2, { name: 'Door.jpg', body: await fridge(page, 'Door', 800, 600) });
  await question(page, 2).getByRole('link', { name: 'Create action' }).click();
  await page.getByLabel('What needs doing').fill('Put a new lock on the back door.');
  await page.getByRole('button', { name: 'Outside the team' }).click();
  await page.getByLabel('Their email').fill('tom@fixers.example');
  await page.getByRole('button', { name: 'High' }).click();
  await page.getByLabel('Due date').fill(dayFromNow(2));
  await page.getByRole('button', { name: 'Create action' }).click();
  await expect(question(page, 2)).toBeVisible();
  const [waiting] = await kept(page, 'outbox');
  expect(waiting).toBeGreaterThanOrEqual(6);
  await phone.close();

  // The same store as the version before this one left it. The page for a link does not open it.
  await server.start();
  page = await phone.open('/fix');
  await asBefore(page);
  expect(await kept(page, 'outbox', 'audits', 'files')).toEqual([waiting, 1, 1]);
  expect(server.taken(/^PUT/)).toBe(0);

  await page.goto(`/audits/${id}`);
  await signal(page);
  await expect.poll(() => kept(page, 'outbox', 'given', 'changes', 'drafts')).toEqual([0, 0, 0, 0]);
  const sent = server.stored.filter(({ line }) => line.startsWith('PUT')).map(({ line }) => /\/(answers|actions|files|content|audits)\/?[\w-]*$/.exec(line)?.[1]);
  expect(sent).toEqual(['audits', 'answers', 'answers', 'actions', 'files', 'content']);
  await expect(question(page, 2)).toContainText('Put a new lock on the back door.');
  // It said high, and nothing about the ids that priorities have now.
  const { actions } = await get<AuditReport>(page, `/api/audits/${id}`);
  const { priorities } = await get<Bootstrap>(page, '/api/bootstrap');
  expect(actions.map(({ priorityId, priorityName }) => [priorityId, priorityName])).toEqual([[priorities.find(({ name }) => name === 'High')!.id, 'High']]);
});

test('an action has its priority after the update, before the phone hears from the server', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answer(page, 1, 1, 'Fail');
  await question(page, 1).getByRole('link', { name: 'Create action' }).click();
  await page.getByLabel('What needs doing').fill('Mend it.');
  await page.getByRole('button', { name: 'Outside the team' }).click();
  await page.getByLabel('Their email').fill('tom@fixers.example');
  await page.getByRole('button', { name: 'High' }).click();
  await page.getByRole('button', { name: 'Create action' }).click();
  await expect(question(page, 1)).toContainText('priority High');
  await phone.close();
  page = await phone.open('/fix');
  await asBefore(page);
  await server.stop();

  await page.goto(`/audits/${id}`);
  await expect(question(page, 1)).toContainText('high priority');
  await question(page, 1).getByRole('link', { name: 'Change the action of question 1' }).click();
  const group = page.getByRole('group', { name: 'Priority' }).getByRole('button');
  await expect(group).toHaveText(['High', 'Medium', 'Low']);
  await expect(group.first()).toHaveAttribute('aria-pressed', 'true');
  await group.last().click();
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(question(page, 1)).toContainText('priority Low');
  await server.start();
  await page.goto('/');
  // It may not be there yet.
  const arrived = async () => ((await (await page.request.get(`/api/audits/${id}`)).json()) as Partial<AuditReport>).actions?.map(({ priorityName, rev }) => [priorityName, rev]);
  await expect.poll(arrived).toEqual([['Low', 2]]);
});

// Makes the store of this phone again without what this version added to it, with everything that was in the rest.
function asBefore(page: Page): Promise<void> {
  return page.evaluate(async () => {
    const done = <T>(request: IDBRequest<T>) =>
      new Promise<T>((resolve, reject) => {
        request.onsuccess = () => resolve(request.result);
        request.onerror = () => reject(request.error!);
      });
    const name = (await indexedDB.databases()).find(({ name }) => name?.startsWith('audit-'))!.name!;
    const now = await done(indexedDB.open(name));
    const stores: { store: string; keyPath: string | string[] | null; indexes: Pick<IDBIndex, 'name' | 'keyPath' | 'unique' | 'multiEntry'>[]; rows: unknown[] }[] = [];
    for (const store of [...now.objectStoreNames].filter((name) => !['given', 'changes', 'drafts'].includes(name))) {
      const from = now.transaction(store).objectStore(store);
      const indexes = [...from.indexNames].map((name) => from.index(name)).map(({ name, keyPath, unique, multiEntry }) => ({ name, keyPath, unique, multiEntry }));
      const rows = await done<Record<string, unknown>[]>(from.getAll());
      if (store === 'bootstrap') rows.forEach((row) => delete row.priorities);
      if (store === 'actions') rows.forEach((row) => ['priorityId', 'priorityName'].forEach((name) => delete row[name]));
      stores.push({ store, keyPath: from.keyPath, indexes, rows });
    }
    now.close();
    await done(indexedDB.deleteDatabase(name));
    // Dexie counts in tens.
    const opening = indexedDB.open(name, 30);
    opening.onupgradeneeded = () => {
      for (const { store, keyPath, indexes, rows } of stores) {
        const to = opening.result.createObjectStore(store, { keyPath });
        for (const { name, keyPath, unique, multiEntry } of indexes) to.createIndex(name, keyPath, { unique, multiEntry });
        for (const row of rows) to.put(row);
      }
    };
    (await done(opening)).close();
  });
}
