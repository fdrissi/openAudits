import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import type { AuditReport } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, finish, idOf, ownerEmail, question, signIn, startAudit } from './app';
import { installed, kept, signal, test } from './phone';
import { addPhotos, fridge } from './pictures';

// With a server and a browser for each test, which it stops, closes and starts again. The app is the built one, and
// its service worker is on.

const onServer = async (page: Page, id: string) => (await (await page.request.get(`/api/audits/${id}`)).json()) as AuditReport;
const today = (page: Page) => page.getByRole('heading', { level: 1, name: 'Today' });
const comment = (page: Page, number: number) => question(page, number).getByRole('button', { name: new RegExp(`^Comment on question ${number}`) }).click();

// The audit of these tests: 12 questions of which the second fails, and two photos.
async function firstHalf(page: Page): Promise<string> {
  await startAudit(page, 'Opening checks');
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  return idOf(page);
}

const twoPhotos = async (page: Page) => [
  { name: 'Door.jpg', body: await fridge(page, 'Door', 800, 600) },
  { name: 'Lock.jpg', body: await fridge(page, 'Lock', 800, 600) },
];

// All of it, once, on the server and on the phone, however it got there.
async function expectArrived(page: Page, id: string) {
  await expect.poll(async () => (await onServer(page, id)).status).toBe('finished');
  const { content, answers, files, outcome, signature } = await onServer(page, id);
  const questions = content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions));
  const names = questions.map((q) => q.answers.find(({ id }) => id === answers.find(({ questionId }) => questionId === q.id)?.value)?.name);
  expect(names).toEqual(['Pass', 'Fail', ...Array.from({ length: 10 }, () => 'Pass')]);
  expect(files!.map(({ name, type }) => `${name} ${type}`).sort()).toEqual(['Door.jpg image/jpeg', 'Lock.jpg image/jpeg']);
  expect([outcome.passed, outcome.failed, outcome.score]).toEqual([11, 1, 92]);
  expect(signature?.strokes.length).toBeGreaterThan(0);
  // Nothing waits, the full photos went, and the small ones stay.
  await expect.poll(() => kept(page, 'audits', 'outbox', 'blobs', 'thumbs')).toEqual([1, 0, 0, 2]);
  const { audits } = (await (await page.request.get('/api/audits')).json()) as { audits: unknown[] };
  expect(audits).toHaveLength(1);
}

test('does a whole audit in an installed app with no server, and everything arrives', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  await phone.close();
  await server.stop();

  page = await phone.open();
  await expect(today(page)).toBeVisible();
  await expect(page.getByText(/^Offline/)).toBeVisible();
  const id = await firstHalf(page);
  await comment(page, 1);
  await addPhotos(page, 1, ...(await twoPhotos(page)));
  await answer(page, 3, 12, 'Pass');
  await finish(page);
  await expect(page.getByText('Waiting to send.')).toBeVisible();
  await expect(page.getByText('92%').first()).toBeVisible();
  // Closed again before there is a signal.
  await phone.close();
  page = await phone.open(`/audits/${id}/report`);
  await expect(page.getByText('Waiting to send.')).toBeVisible();

  await server.start();
  await signal(page);
  await expectArrived(page, id);
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeVisible();
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Share as PDF' }).click();
  expect((await download).suggestedFilename()).toMatch(/^Opening checks, Harbour Street, .*\.pdf$/);
  await expect(page).toHaveURL(/\/report$/);

  // The finished report opens with no signal too, with its small photos, and says so.
  await phone.close();
  await server.stop();
  page = await phone.open(`/audits/${id}/report`);
  await expect(page.getByText('Offline. The full photos need a signal.')).toBeVisible();
  const small = page.getByRole('img', { name: 'Small photo 2 of question 1' });
  await expect.poll(() => small.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(320);
  await expectNoSidewaysScroll(page);
});

test('sends a photo again when the connection breaks half way', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  const id = await firstHalf(page);
  await comment(page, 1);
  const broken = server.next(/^PUT .*\/content$/, 'cut');
  await addPhotos(page, 1, (await twoPhotos(page))[0]!);
  await broken;
  await expect.poll(async () => (await onServer(page, id)).files?.map(({ name, type }) => `${name} ${type}`)).toEqual(['Door.jpg image/jpeg']);
  expect(server.taken(/^PUT .*\/content$/)).toBe(1);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
});

test('ends the same when the app is closed half way', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  const reopen = async (path: string) => {
    await phone.close();
    return phone.open(path);
  };

  // The server stored an answer, and the phone did not hear of it.
  const id = await test.step('after an answer', async () => {
    const stored = server.next(/^PUT .*\/answers\//, 'no reply');
    const id = await firstHalf(page);
    await stored;
    return id;
  });
  page = await reopen(`/audits/${id}`);
  await expect(question(page, 2).getByRole('button', { name: 'Fail' })).toHaveAttribute('aria-pressed', 'true');

  // One photo is there, and the next is on its way.
  await test.step('between two photos', async () => {
    const [door, lock] = await twoPhotos(page);
    await comment(page, 1);
    await addPhotos(page, 1, door!);
    await expect.poll(() => server.taken(/^PUT .*\/content$/)).toBe(1);
    const leaving = server.next(/^PUT .*\/content$/, 'stuck');
    await addPhotos(page, 1, lock!);
    await leaving;
  });
  page = await reopen(`/audits/${id}`);
  await expect(question(page, 1).getByRole('list', { name: 'Photos of question 1' }).locator('img')).toHaveCount(2);

  // The audit is finished on the server, and the phone does not know.
  await test.step('after finishing', async () => {
    await answer(page, 3, 12, 'Pass');
    const stored = server.next(/^PUT .*\/finish$/, 'no reply');
    await finish(page);
    await stored;
  });
  page = await reopen('/');
  await expect(page.getByRole('link', { name: /Opening checks/ })).toContainText('Finished');
  await expectArrived(page, id);
  expect(server.taken(/^PUT .*\/finish$/)).toBe(2);
  expect(server.taken(/^PUT .*\/content$/)).toBe(2);
});

test('sends each thing from one of two windows', async ({ server, phone }) => {
  const one = await phone.open();
  await signIn(one);
  await installed(one);
  const two = await phone.another();
  await expect(today(two)).toBeVisible();
  await server.stop();
  const id = await firstHalf(one);
  await comment(one, 1);
  await addPhotos(one, 1, ...(await twoPhotos(one)));
  await answer(one, 3, 12, 'Pass');
  await finish(one);
  await expect(two.getByRole('link', { name: /Opening checks/ })).toContainText('Waiting to send');

  await server.start();
  await Promise.all([signal(one), signal(two)]);
  await expectArrived(one, id);
  await expect(two.getByRole('link', { name: /Opening checks/ })).toContainText('Finished');
  const puts = server.stored.filter(({ line }) => line.startsWith('PUT') && line.includes(id)).map(({ line }) => line);
  expect(puts.length).toBe(new Set(puts).size);
  expect(server.taken(/^PUT .*\/answers\//)).toBe(12);
  expect(server.taken(/^PUT .*\/content$/)).toBe(2);
});

test('keeps the work of a person whose sign-in ran out, and shows and sends it to nobody else', async ({ server, phone }) => {
  const other = 'ben@northside.example';
  server.addPerson(other);
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  await server.stop();
  const id = await firstHalf(page);
  await phone.context!.clearCookies();
  await server.start();
  await signal(page);
  await expect(page.getByText('You are signed out. Everything is saved on this phone.')).toBeVisible();
  expect(server.taken(/^PUT/)).toBe(0);
  await page.getByRole('link', { name: 'Sign in to send it' }).click();
  await expect(page.getByLabel('Email')).toHaveValue(ownerEmail);

  // Somebody else signs in on the same phone.
  await signIn(page, other);
  await expect(page.getByRole('heading', { name: 'This report did not load' }).or(page.getByRole('heading', { name: 'This audit is no longer there' }))).toBeVisible();
  await page.goto('/');
  await expect(page.getByText('No audits today')).toBeVisible();
  await signal(page);
  await page.getByRole('link', { name: 'Settings' }).click();
  await expect(page.getByLabel('First name')).toHaveValue('Ben');
  await expect(page.getByText('Everything has been sent.')).toBeVisible();
  // Also with no signal, in an app that was closed.
  await phone.close();
  await server.stop();
  page = await phone.open();
  await expect(page.getByText('No audits today')).toBeVisible();
  await server.start();
  await signal(page);
  await expect(page.getByText(/^Offline/)).toBeHidden();
  expect(server.taken(/^PUT/)).toBe(0);

  await page.getByRole('link', { name: 'Settings' }).click();
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page.getByLabel('Email')).toHaveValue('');
  // Signed out means that nobody's work opens, with no signal either.
  await phone.close();
  await server.stop();
  page = await phone.open();
  await expect(page.getByRole('heading', { name: 'This did not load' })).toBeVisible();
  await page.goto(`/audits/${id}`);
  await expect(page.getByRole('heading', { name: 'This did not load' })).toBeVisible();

  await server.start();
  await page.goto('/');
  await signIn(page);
  await page.getByRole('link', { name: /Opening checks/ }).click();
  await expect(question(page, 2).getByRole('button', { name: 'Fail' })).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(async () => (await onServer(page, id)).answers?.length).toBe(2);
});

test('goes over to the other person in every window', async ({ server, phone }) => {
  const other = 'ben@northside.example';
  server.addPerson(other);
  const one = await phone.open();
  await signIn(one);
  await installed(one);
  await firstHalf(one);
  await expect.poll(() => kept(one, 'outbox')).toEqual([0]);
  const two = await phone.another('/settings');
  await expect(two.getByLabel('First name')).toHaveValue('Amara');
  await two.getByRole('button', { name: 'Sign out' }).click();
  await signIn(two, other);
  await expect(today(two)).toBeVisible();
  // The first window had an audit of the person before.
  await expect(question(one, 1)).toHaveCount(0);
  await one.goto('/');
  await expect(one.getByText('No audits today')).toBeVisible();
});

test('goes on trying when the server fails, and names the one answer that it refuses', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  const id = await firstHalf(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);

  let failed = false;
  void server.next(/^PUT .*\/answers\//, { status: 500, message: 'Broken' }, 10).then(() => (failed = true));
  await answer(page, 3, 3, 'Pass');
  await expect(async () => {
    await signal(page);
    expect(failed).toBe(true);
  }).toPass({ intervals: [50] });
  await signal(page);
  await expect.poll(async () => (await onServer(page, id)).answers.length).toBe(3);

  const refusal = server.next(/^PUT .*\/answers\//, { status: 422, message: 'This answer does not fit.' });
  await answer(page, 4, 4, 'Pass');
  await refusal;
  const refused = page.getByRole('region', { name: 'Could not be sent' });
  await expect(refused).toContainText('The answer to question 4, Opening checks, Harbour Street. It is still on this phone.');
  await expect(refused).toContainText('This answer does not fit.');
  await answer(page, 5, 12, 'Pass');
  await expect.poll(async () => (await onServer(page, id)).answers.length).toBe(11);
  await refused.getByRole('button', { name: 'Try again' }).click();
  await expect(refused).toHaveCount(0);
  await expect.poll(async () => (await onServer(page, id)).answers.length).toBe(12);
});

test('starts a new version only when the person says so', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  await installed(page);
  const two = await phone.another('/settings');
  const release = (page: Page) => page.locator('html').getAttribute('data-release');
  const goTo = (page: Page, path: string) =>
    page.evaluate((path) => {
      history.pushState(null, '', path);
      dispatchEvent(new PopStateEvent('popstate'));
    }, path);
  const waiting = (page: Page) => page.evaluate(async () => (await navigator.serviceWorker.getRegistration())!.waiting !== null);
  const id = await firstHalf(page);

  server.release();
  await signal(page);
  await expect.poll(() => waiting(page)).toBe(true);
  // Not a word of it in an audit, and the page is still the same one.
  const notice = (page: Page) => page.getByRole('status').filter({ hasText: 'A new version is ready' });
  await answer(page, 3, 4, 'Pass');
  await expect(notice(page)).toHaveCount(0);
  expect(await release(page)).toBeNull();
  await page.getByRole('link', { name: 'Save and close' }).click();
  await expect(notice(page)).toBeVisible();
  await expect(notice(two)).toHaveCount(0);
  await expectNoSidewaysScroll(page);

  await notice(page).getByRole('button', { name: 'Update' }).click();
  await expect.poll(() => release(page)).toBe('2');
  await expect(notice(page)).toHaveCount(0);
  await page.getByRole('link', { name: /Opening checks/ }).click();
  await expect(page.getByText('4 of 12 answered')).toBeVisible();

  // The other window was not touched, and opens a part of the old version that the server no longer has.
  expect(await release(two)).toBeNull();
  const old = await two.evaluate(async () => (await (await caches.open('app')).keys()).map(({ url }) => url).find((url) => /\/Sites-(?!Release2)/.test(url))!);
  expect((await page.request.get(old)).status()).toBe(404);
  await goTo(two, '/sites');
  await expect(two.getByRole('table', { name: 'Sites' })).toBeVisible();
  await expect(notice(two)).toBeVisible();
  await notice(two).getByRole('button', { name: 'Update' }).click();
  await expect.poll(() => release(two)).toBe('2');
  await expect(two.getByRole('table', { name: 'Sites' })).toBeVisible();

  // Once no old window is left, the files of the old version go.
  await two.close();
  await expect(async () => {
    await page.reload();
    const left = await page.evaluate(async () => (await (await caches.open('app')).keys()).map(({ url }) => url));
    expect(left.filter((url) => url.endsWith('.js') && !url.includes('Release2'))).toEqual([]);
  }).toPass();
  await phone.close();
  await server.stop();
  const later = await phone.open(`/audits/${id}`);
  await expect(later.getByText('4 of 12 answered')).toBeVisible();
  expect(await release(later)).toBe('2');
});

test('keeps finished audits for 30 days, and what is not sent for ever', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  const sent = await firstHalf(page);
  await comment(page, 1);
  await addPhotos(page, 1, ...(await twoPhotos(page)));
  await answer(page, 3, 12, 'Pass');
  await finish(page);
  await expect.poll(() => kept(page, 'outbox', 'blobs', 'thumbs', 'reports')).toEqual([0, 0, 2, 1]);
  await server.stop();
  await page.goto('/');
  // Finished too, and the server does not know.
  const unsent = await firstHalf(page);
  await comment(page, 1);
  await addPhotos(page, 1, (await twoPhotos(page))[0]!);
  await answer(page, 3, 12, 'Pass');
  await finish(page);
  await page.goto('/');
  const open = await firstHalf(page);

  const all = ['audits', 'answers', 'files', 'blobs', 'thumbs', 'reports'];
  const before = await kept(page, 'outbox', ...all);
  expect(before.slice(1)).toEqual([3, 26, 3, 1, 3, 1]);
  const day = 86_400_000;
  const openLater = async (days: number) => {
    await phone.close();
    phone.now = new Date(Date.now() + days * day);
    page = await phone.open();
    await expect(today(page)).toBeVisible();
    await page.clock.fastForward(11_000);
  };
  // The clock of the phone is a year behind, and then not far enough ahead.
  for (const days of [-365, 29]) {
    await openLater(days);
    await page.clock.fastForward(1000);
    expect(await kept(page, 'outbox', ...all)).toEqual(before);
  }
  await openLater(31);
  await expect.poll(() => kept(page, ...all)).toEqual([2, 14, 1, 1, 1, 0]);
  expect(await kept(page, 'outbox')).toEqual([before[0]]);
  await openLater(5000);
  await page.clock.fastForward(1000);
  expect(await kept(page, 'outbox', ...all)).toEqual([before[0], 2, 14, 1, 1, 1, 0]);

  await phone.close();
  phone.now = null;
  await server.start();
  page = await phone.open(`/audits/${sent}/report`);
  // From the server again, and the others arrive.
  await expect(page.getByRole('img', { name: 'Small photo 2 of question 1' })).toHaveAttribute('src', /^\/api\/files\//);
  await expect.poll(async () => (await onServer(page, unsent)).status).toBe('finished');
  expect((await onServer(page, unsent)).files).toHaveLength(1);
  await expect.poll(async () => (await onServer(page, open)).answers?.length).toBe(2);
});

test('saves a copy of unsent work with no signal, and changes nothing', async ({ server, phone }, info) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  const quiet = page.getByRole('button', { name: 'Save a copy of unsent work' });
  await page.goto('/settings');
  await expect(page.getByText('Everything has been sent.')).toBeVisible();
  await expect(quiet).toHaveCount(0);
  await page.goto('/');
  await server.stop();
  const id = await firstHalf(page);
  await comment(page, 1);
  await addPhotos(page, 1, ...(await twoPhotos(page)));
  await question(page, 1).locator('input[type=file]').last().setInputFiles({ name: 'Übergabe.csv', mimeType: 'text/csv', buffer: Buffer.from('Date,Note\n2026-11-02,ok\n') });
  await expect(page.getByRole('button', { name: 'Übergabe.csv' })).toBeVisible();
  await page.goto('/settings');
  const everything = () => page.evaluate(async () => {
    const info = (await indexedDB.databases()).find(({ name }) => name?.startsWith('audit-'));
    const db = await new Promise<IDBDatabase>((done) => (indexedDB.open(info!.name!).onsuccess = (e) => done((e.target as IDBOpenDBRequest).result)));
    const all = await Promise.all([...db.objectStoreNames].map((name) => new Promise((done) => (db.transaction(name).objectStore(name).getAll().onsuccess = (e) => done((e.target as IDBRequest).result)))));
    db.close();
    return JSON.stringify(all, (_, value: unknown) => (value instanceof ArrayBuffer ? new Uint8Array(value).reduce((sum, byte) => (sum * 31 + byte) | 0, 0) : value));
  });
  // The photos are made smaller first.
  await expect.poll(() => kept(page, 'thumbs')).toEqual([2]);
  const before = await everything();
  const download = page.waitForEvent('download');
  await quiet.click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^Unsent work \d{4}-\d{2}-\d{2}\.zip$/);
  await expect(page.getByText('A copy was saved as a file.')).toBeVisible();
  expect(await everything()).toBe(before);

  const zip = info.outputPath('copy.zip');
  await file.saveAs(zip);
  execFileSync('unzip', ['-tq', zip]);
  const folder = info.outputPath('copy');
  execFileSync('unzip', ['-q', zip, '-d', folder]);
  const copy = JSON.parse(readFileSync(`${folder}/unsent.json`, 'utf8'));
  expect(copy.person.email).toBe(ownerEmail);
  expect(copy.audits).toHaveLength(1);
  const [audit] = copy.audits;
  expect([audit.id, audit.answers.length, audit.site.name]).toEqual([id, 2, 'Harbour Street']);
  expect(audit.files.map(({ path }: { path: string }) => path.split('/')[1]).sort()).toEqual(['1 Door.jpg', '2 Lock.jpg', '3 Übergabe.csv']);
  for (const { path, size } of audit.files as { path: string; size: number }[]) expect(readFileSync(`${folder}/${path}`)).toHaveLength(size);
  expect(copy.waiting.length).toBeGreaterThan(5);

  // On a phone with a share sheet it takes a second tap.
  await phone.close();
  phone.sharesFiles = true;
  page = await phone.open('/settings');
  await page.getByRole('button', { name: 'Save a copy of unsent work' }).click();
  await page.getByRole('button', { name: 'Copy ready, share it' }).click();
  await expect.poll(() => page.evaluate(() => (window as unknown as { shared: { name: string }[] }).shared.map(({ name }) => name))).toEqual([file.suggestedFilename()]);
});

test('shares the PDF from a second tap, and stays where it is', async ({ server, phone }) => {
  phone.sharesFiles = true;
  const page = await phone.open();
  await signIn(page);
  const id = await firstHalf(page);
  await comment(page, 1);
  await addPhotos(page, 1, ...(await twoPhotos(page)));
  await answer(page, 3, 12, 'Pass');
  await finish(page);
  await expectArrived(page, id);
  await page.getByRole('button', { name: 'Share as PDF' }).click();
  await page.getByRole('button', { name: 'PDF ready, share it' }).click();
  const shared = () => page.evaluate(() => (window as unknown as { shared: { name: string; size: number }[] }).shared);
  await expect.poll(async () => (await shared()).length).toBe(1);
  const [pdf] = await shared();
  expect(pdf!.name).toMatch(/^Opening checks, Harbour Street, .*\.pdf$/);
  const { length } = await (await page.request.get(`/api/audits/${id}/report.pdf`)).body();
  expect(pdf!.size).toBe(length);
  expect(new URL(page.url()).pathname).toBe(`/audits/${id}/report`);
  // With no signal it says so, and there is a way on.
  await page.reload();
  await server.stop();
  await page.getByRole('button', { name: 'Share as PDF' }).click();
  await expect(page.getByText('The server cannot be reached.')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Back to audits' })).toBeVisible();
});

test('keeps only the app itself, and never answers for the server', async ({ server, phone }) => {
  let page = await phone.open('/print/nothing#nothing');
  await expect(page.locator('html[data-print="failed"]')).toBeAttached();
  await page.waitForLoadState('networkidle');
  expect(await page.evaluate(async () => (await navigator.serviceWorker.getRegistrations()).length)).toBe(0);

  await page.goto('/');
  await signIn(page);
  await installed(page);
  await firstHalf(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  const stored = await page.evaluate(async () => {
    const names = await caches.keys();
    return [names, (await (await caches.open('app')).keys()).map(({ url }) => new URL(url).pathname)] as const;
  });
  expect(stored[0]).toEqual(['app']);
  expect(stored[1].filter((path) => /^\/(api|print)/.test(path))).toEqual([]);
  for (const part of ['/index.html', '/manifest.webmanifest', /steps-/, /scale\.worker-/, /Sites-/, /\.css$/, /600-normal.*woff2$/]) {
    expect(stored[1].some((path) => (typeof part === 'string' ? path === part : part.test(path))), String(part)).toBe(true);
  }
  const asked = await page.evaluate(async () => {
    const response = await fetch('/api/nothing-here');
    return [response.status, response.headers.get('Content-Type')];
  });
  expect(asked).toEqual([404, 'application/json; charset=utf-8']);
  await phone.close();
  await server.stop();
  page = await phone.open();
  expect(await page.evaluate(() => fetch('/api/nothing-here').then(() => 'answered', () => 'not reached'))).toBe('not reached');
  await expect(page.goto('/api/nothing-here')).rejects.toThrow();
});
