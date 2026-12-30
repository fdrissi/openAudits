import { readFileSync } from 'node:fs';
import type { Locator, Page } from '@playwright/test';
import type { AuditReport } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, isPhone, markFinished, question, sharePdf, sign, signIn, startAudit, test } from './app';
import { pdfText } from './pdf';
import { addPhotos, fileInput, fridge, photoInput, quarters, turnedPhoto, turnedUpright } from './pictures';

const heic = readFileSync('../internal/pictures/testdata/turned.heic');

const onServer = async (page: Page, id: string) => (await (await page.request.get(`/api/audits/${id}`)).json()) as AuditReport;
const tile = (page: Page, number: number, photo = 1) => page.getByRole('button', { name: new RegExp(`^Photo ${photo} of question ${number}\\b`) });

async function finish(page: Page) {
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  await expect(page.getByText(/^Finished /)).toBeVisible();
}

// Draws from one place of the photo to another, in parts of its width and height.
async function drag(page: Page, photo: Locator, from: [number, number], to: [number, number]) {
  const box = (await photo.boundingBox())!;
  await page.mouse.move(box.x + box.width * from[0], box.y + box.height * from[1]);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width * to[0], box.y + box.height * to[1], { steps: 6 });
  await page.mouse.up();
}

// As on a phone that did not make the audit.
async function deleteThumbs(page: Page) {
  await page.evaluate(async () => {
    const [info] = await indexedDB.databases();
    const db = await new Promise<IDBDatabase>((done) => (indexedDB.open(info!.name!).onsuccess = (e) => done((e.target as IDBOpenDBRequest).result)));
    const clearing = db.transaction('thumbs', 'readwrite');
    clearing.objectStore('thumbs').clear();
    await new Promise((done) => (clearing.oncomplete = done));
    db.close();
  });
  await page.reload();
}

test('adds photos, draws on one, and shows them in the report and the PDF', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page);
  const id = idOf(page);
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  await page.getByRole('button', { name: 'Carry on' }).click();
  await addPhotos(page, 2, { name: 'Fridge.jpg', body: await fridge(page, '8.4 °C') }, { name: 'Seal.jpg', body: await fridge(page, '8.1 °C', 900, 1200) });

  await tile(page, 2).click();
  await page.getByRole('link', { name: 'Mark up' }).click();
  await expect(page.getByRole('heading', { name: 'Mark up photo' })).toBeVisible();
  const photo = page.locator('[data-photo]');
  await expect(photo.getByRole('img')).toBeVisible();
  await page.getByRole('button', { name: 'Arrow' }).click();
  await drag(page, photo, [0.8, 0.6], [0.62, 0.28]);
  await page.getByRole('button', { name: 'Pen', exact: true }).click();
  await drag(page, photo, [0.2, 0.2], [0.3, 0.4]);
  await page.getByRole('button', { name: 'Undo' }).click();
  await page.getByRole('button', { name: 'Text' }).click();
  await page.getByRole('button', { name: 'Black' }).click();
  // What is written on a photo is text, whatever it looks like.
  await page.getByRole('textbox', { name: 'Text to place' }).fill('<b>Too warm</b>');
  const box = (await photo.boundingBox())!;
  await page.mouse.click(box.x + box.width * 0.4, box.y + box.height * 0.7);
  await expect(photo.locator('text')).toHaveText('<b>Too warm</b>');
  await expectNoSidewaysScroll(page);
  await page.getByRole('button', { name: 'Attach to question 2' }).click();
  await expect(question(page, 2)).toBeInViewport();

  await page.reload();
  await expect(page.getByRole('button', { name: 'Photo 1 of question 2, marked: <b>Too warm</b>' })).toBeVisible();
  await expect(tile(page, 2, 2)).toBeVisible();
  await expect.poll(async () => (await onServer(page, id)).files?.map(({ type }) => type)).toEqual(['image/jpeg', 'image/jpeg']);
  const [first] = (await onServer(page, id)).files!;
  expect(first!.marks.map(({ kind, colour }) => `${colour} ${kind}`)).toEqual(['red arrow', 'black text']);
  const [tailX, tailY] = first!.marks[0]!.points[0]!;
  expect(Math.abs(tailX! - first!.width * 0.8)).toBeLessThan(first!.width * 0.02);
  expect(Math.abs(tailY! - first!.height * 0.6)).toBeLessThan(first!.height * 0.02);

  await answer(page, 3, 18, 'Pass');
  await finish(page);
  const shown = page.getByRole('img', { name: 'Photo 1 of question 2, marked: <b>Too warm</b>', exact: true });
  await expect(shown).toBeVisible();
  await expect(page.getByRole('img', { name: 'Photo 2 of question 2', exact: true })).toBeVisible();
  // From the server now: the phone has let go of its own copy.
  await expect(shown).toHaveAttribute('src', /^\/api\/files\/.*\/report$/);
  await expect.poll(() => shown.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0);
  await expectNoSidewaysScroll(page);
  const { data } = await sharePdf(page);
  expect(pdfText(data).join(' ')).toContain('<b>Too warm</b>');
  // The two under "What failed", and their small copies.
  expect(data.toString('latin1').match(/\/Subtype \/Image/g)?.length).toBe(4);
});

test('does not finish without the photo that an answer asks for', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page);
  const id = idOf(page);
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  await page.getByRole('button', { name: 'Carry on' }).click();
  await expect(photoInput(page, 2)).toHaveAttribute('required');
  await answer(page, 3, 18, 'Pass');
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await expect(page.getByRole('button', { name: '1 question is not done' })).toBeDisabled();

  // Nor does the server, whatever a phone says.
  await expect.poll(async () => (await onServer(page, id)).answers.length).toBe(18);
  const { answers } = await onServer(page, id);
  const refused = await page.request.put(`/api/audits/${id}/finish`, {
    headers: { Origin: new URL(page.url()).origin },
    data: {
      answers: Object.fromEntries(answers.map(({ questionId, rev }) => [questionId, rev])),
      actions: {},
      files: {},
      summary: '',
      signature: { strokes: [], name: 'Amara Osei', signedAt: new Date().toISOString() },
      finishedAt: new Date().toISOString(),
      score: 94,
      result: 'fail',
    },
  });
  expect(refused.status()).toBe(422);
  expect(await refused.text()).toContain('photo');

  await page.getByRole('link', { name: 'Add a photo to question 2' }).click();
  await expect(question(page, 2)).toBeInViewport();
  await expect(photoInput(page, 2)).toBeFocused();
  await addPhotos(page, 2, { name: 'Fridge.jpg', body: await fridge(page, '8.4 °C') });
  await expect(photoInput(page, 2)).not.toHaveAttribute('required');

  // Without it the audit is not done again.
  await tile(page, 2).click();
  await page.getByRole('button', { name: 'Remove photo' }).click();
  await expect(page.getByRole('dialog', { name: 'Remove this photo?' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Keep the photo' })).toBeFocused();
  await page.getByRole('button', { name: 'Remove photo' }).click();
  await expect(tile(page, 2)).toHaveCount(0);
  await expect(photoInput(page, 2)).toHaveAttribute('required');
  await addPhotos(page, 2, { name: 'Fridge.jpg', body: await fridge(page, '8.4 °C') });
  await question(page, 2).scrollIntoViewIfNeeded();
  await page.goto(`/audits/${id}/review`);
  await markFinished(page);
  await expect(page.getByText(/^Finished /)).toBeVisible();
  await expect.poll(async () => (await onServer(page, id)).status).toBe('finished');
  expect((await onServer(page, id)).files).toHaveLength(1);
});

test('shows a photo upright that was taken with the phone upright', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety');
  const id = idOf(page);
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  await addPhotos(page, 1, { name: 'IMG_1.jpg', body: await turnedPhoto(page) });
  await expect.poll(() => quarters(page, 'Photo 1 of question 1')).toEqual(turnedUpright);
  await expect.poll(async () => (await onServer(page, id)).files?.map(({ type, width, height }) => [type, width, height])).toEqual([['image/jpeg', 900, 1200]]);
  await answer(page, 1, 10, 'Pass');
  await finish(page);
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeEnabled();
  // The small copy of the server, and not the one that this phone made.
  await deleteThumbs(page);
  const small = page.getByRole('img', { name: 'Small photo 1 of question 1' });
  await expect(small).toHaveAttribute('src', /^\/api\/files\//);
  await expect.poll(() => small.evaluate((image: HTMLImageElement) => image.complete)).toBe(true);
  expect(await quarters(page, 'Small photo 1 of question 1')).toEqual(turnedUpright);
});

test('takes a HEIC photo of an iPhone, and leaves it to the server where the browser cannot open it', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety');
  const id = idOf(page);
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  await photoInput(page, 1).setInputFiles({ name: 'IMG_2.HEIC', mimeType: 'image/heic', buffer: heic });
  await expect(page.getByRole('list', { name: 'Photos of question 1' }).locator('img')).toBeVisible();
  await expect.poll(() => quarters(page, 'Photo 1 of question 1')).toEqual(turnedUpright);
  await expect.poll(async () => (await onServer(page, id)).files?.map(({ type }) => type)).toEqual(['image/jpeg']);
  const [file] = (await onServer(page, id)).files!;
  expect(file!.height).toBeGreaterThan(file!.width);
  // It can be drawn on once its size is known.
  await tile(page, 1).click();
  await page.getByRole('link', { name: 'Mark up' }).click();
  await expect(page.locator('[data-photo] img')).toBeVisible();
});

test('keeps photos with no signal, and sends them when it is back', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety');
  const id = idOf(page);
  const body = await fridge(page, 'Exit');
  await context.setOffline(true);
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  await addPhotos(page, 1, { name: 'One.jpg', body }, { name: 'Two.jpg', body }, { name: 'Three.jpg', body });
  await fileInput(page, 1).setInputFiles({ name: 'Drill record.csv', mimeType: 'text/csv', buffer: Buffer.from('Date,Minutes\n2026-11-02,4\n') });
  await expect(page.getByRole('button', { name: 'Drill record.csv' })).toBeVisible();
  await answer(page, 1, 10, 'Pass');
  await finish(page);
  await expect(page.getByText('Waiting to send.')).toBeVisible();
  await expect(page.getByRole('img', { name: 'Small photo 3 of question 1' })).toHaveAttribute('src', /^blob:/);

  await context.setOffline(false);
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeEnabled();
  expect((await onServer(page, id)).files).toHaveLength(4);
  const link = page.getByRole('link', { name: 'Drill record.csv' });
  const saved = page.waitForEvent('download');
  await link.click();
  expect((await saved).suggestedFilename()).toBe('Drill record.csv');
  // The phone keeps the small photos, and lets go of the full ones and of the file.
  await page.goto('/');
  await expect(page.getByRole('link', { name: /Fire safety/ })).toContainText('Finished');
  const left = await page.evaluate(async () => {
    const [info] = await indexedDB.databases();
    const db = await new Promise<IDBDatabase>((done) => (indexedDB.open(info!.name!).onsuccess = (e) => done((e.target as IDBOpenDBRequest).result)));
    const count = (name: string) => new Promise<number>((done) => (db.transaction(name).objectStore(name).count().onsuccess = (e) => done((e.target as IDBRequest<number>).result)));
    return [await count('blobs'), await count('thumbs'), await count('outbox')];
  });
  expect(left).toEqual([0, 3, 0]);
});

test('replaces one of ten photos with no signal', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety');
  const id = idOf(page);
  const body = await fridge(page, 'Exit', 400, 300);
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  await addPhotos(page, 1, ...Array.from({ length: 10 }, (_, i) => ({ name: `${i + 1}.jpg`, body })));
  const names = async () => (await onServer(page, id)).files?.filter(({ type }) => type).map(({ name }) => name).sort();
  await expect.poll(async () => (await names())?.length).toBe(10);

  await context.setOffline(true);
  await tile(page, 1).click();
  await page.getByRole('button', { name: 'Remove photo' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Remove photo' }).click();
  await expect(tile(page, 1, 10)).toHaveCount(0);
  await addPhotos(page, 1, { name: 'New.jpg', body });
  await expect(tile(page, 1, 10)).toBeVisible();
  await context.setOffline(false);
  await expect.poll(names).toEqual(['10.jpg', '2.jpg', '3.jpg', '4.jpg', '5.jpg', '6.jpg', '7.jpg', '8.jpg', '9.jpg', 'New.jpg']);
  await expect(page.getByRole('region', { name: 'Could not be sent' })).toHaveCount(0);
});

test('names a file that the server refuses, and lets the audit finish without it', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety');
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  // The name says CSV, and what is in it is a program.
  await fileInput(page, 1).setInputFiles({ name: 'Drill record.csv', mimeType: 'text/csv', buffer: Buffer.from('7f454c4602010100000000000000000002003e00', 'hex') });
  const refused = page.getByRole('region', { name: 'Could not be sent' });
  await expect(refused).toContainText('The file "Drill record.csv" of question 1, Fire safety, Harbour Street.');
  await answer(page, 1, 10, 'Pass');
  await finish(page);
  await expect(refused).toBeVisible();
  await expect(page.getByText('Waiting to send.')).toBeVisible();
  await refused.getByRole('button', { name: 'Try again' }).click();
  await expect(refused).toBeVisible();
  await refused.getByRole('button', { name: 'Remove file' }).click();
  await page.getByRole('dialog', { name: 'Remove this file?' }).getByRole('button', { name: 'Remove file' }).click();
  await expect(refused).toBeHidden();
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeEnabled();
});

test('says that the phone is full, and keeps every answer', async ({ page, context, browserName, baseURL }) => {
  test.skip(browserName !== 'chromium', 'Only Chrome can be told how much room there is.');
  // Set before anything is stored: Chrome looks at how much room there is only now and then.
  const cdp = await context.newCDPSession(page);
  await cdp.send('Storage.overrideQuotaForOrigin', { origin: baseURL!, quotaSize: 3 * 2 ** 20 });
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety');
  await answer(page, 1, 2, 'Pass');
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  const body = await fridge(page, 'Exit', 4000, 3000);
  expect(body.length).toBeGreaterThan(3 * 2 ** 20);
  await photoInput(page, 1).setInputFiles({ name: 'Exit.jpg', mimeType: 'image/jpeg', buffer: body });
  await expect(page.getByRole('alert').filter({ hasText: `This ${isPhone(page) ? 'phone' : 'computer'} is full, so the last change was not saved.` })).toBeVisible();
  await expect(question(page, 1)).toContainText('The photo was not added.');
  await expect(tile(page, 1)).toHaveCount(0);
  await expectNoSidewaysScroll(page);
  await page.screenshot({ path: `e2e/shots/phone-full-${test.info().project.name}.png` });

  await answer(page, 3, 3, 'Pass');
  await expect(page.getByText('so the last change was not saved')).toBeHidden();
  await page.reload();
  await expect(page.getByText('3 of 10 answered')).toBeVisible();
});

test('removes an audit with its photos, on a phone with no signal too', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  await addPhotos(page, 1, { name: 'Door.jpg', body: await fridge(page, 'Door') });
  await expect.poll(async () => (await onServer(page, id)).files?.map(({ type }) => type)).toEqual(['image/jpeg']);
  const [file] = (await onServer(page, id)).files!;
  const picture = async () => (await page.request.get(`/api/files/${file!.id}/report`)).status();
  expect(await picture()).toBe(200);

  await context.setOffline(true);
  await page.getByRole('navigation', { name: 'Sections' }).getByRole('button').last().click();
  await page.getByRole('button', { name: 'Remove this audit' }).click();
  await expect(page.getByRole('dialog')).toContainText('1 photo will be removed.');
  await page.getByRole('button', { name: 'Remove audit' }).click();
  // The removal itself still has to go, and Today says the same as signing out does.
  await expect(page.getByText(/^Offline\. 1 removal/)).toBeVisible();
  if (isPhone(page)) await page.getByRole('link', { name: 'Settings' }).click();
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page.getByText('Not sent yet: 1 removal')).toBeVisible();
  await page.getByRole('button', { name: 'Stay signed in' }).click();

  await context.setOffline(false);
  await expect.poll(picture).toBe(404);
});

test('says that an audit was removed on another device, and takes it out of the list', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Opening checks', 'Station Kiosk');
  const id = idOf(page);
  await answer(page, 1, 12, 'Pass');
  await finish(page);
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeEnabled();
  await page.goto('/audits');
  const row = page.locator(`a[href*="${id}"]`);
  await expect(row).toBeVisible();
  // The list as this phone saved it, with an audit that has gone in the meantime.
  await page.route(/\/api\/audits(\?|$)/, (route) => route.fulfill({ status: 503, json: { error: { message: 'Busy' } } }));
  await page.route(`**/api/audits/${id}`, (route) => route.fulfill({ status: 404, json: { error: { message: 'Not found' } } }));
  await row.click();
  await expect(page.getByRole('heading', { name: 'This audit is no longer there' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeHidden();
  await page.getByRole('link', { name: 'Go to audits' }).click();
  await expect(page.getByRole('searchbox')).toBeVisible();
  await expect(row).toHaveCount(0);
});
