import { readdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Page } from '@playwright/test';
import type { AuditReport, Storages } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, markFinished, question, sharePdf, sign, signIn, startAudit } from './app';
import { pdfText } from './pdf';
import { test } from './phone';
import { addPhotos, fridge } from './pictures';

const panel = (page: Page) => page.getByRole('region', { name: 'Photo storage' });
const row = (page: Page, name: string) => panel(page).getByRole('list', { name: 'Storages' }).getByRole('listitem').filter({ has: page.getByRole('heading', { name }) });
const field = (page: Page, name: string) => page.getByRole('region', { name: 'Add a storage' }).getByLabel(new RegExp(`^${name}`));
const photosOnServer = async (page: Page, id: string) => ((await (await page.request.get(`/api/audits/${id}`)).json()) as AuditReport).files?.filter(({ type }) => type).length ?? 0;

// Up to the question that failed, which is where the photos go.
async function answerTwo(page: Page) {
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
}

async function finish(page: Page) {
  await answer(page, 3, 12, 'Pass');
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
}

test('sets up a bucket, keeps new photos there, and moves the old ones', async ({ server, phone, bucket }) => {
  const page = await phone.open();
  await signIn(page);
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answerTwo(page);
  await addPhotos(page, 2, { name: 'Before.jpg', body: await fridge(page, '8.4 °C') });
  await expect.poll(() => photosOnServer(page, id)).toBe(1);

  await page.goto('/connections');
  await expect(row(page, 'This computer')).toContainText('In use');
  await panel(page).getByRole('button', { name: 'Add a storage' }).click();
  const save = page.getByRole('button', { name: 'Save and use' });
  await save.click();
  for (const text of ['Choose the provider.', 'Type the endpoint.', 'Type the region.', 'Type the name of the bucket.', 'Type the key ID.', 'Type the secret key.']) await expect(page.getByText(text)).toBeVisible();

  // The endpoint follows the region until it is changed by hand.
  await field(page, 'Provider').selectOption('Wasabi');
  await expect(field(page, 'Path style')).toBeChecked();
  await field(page, 'Region').fill('eu-central-1');
  await expect(field(page, 'Endpoint')).toHaveValue('https://s3.eu-central-1.wasabisys.com');
  await field(page, 'Endpoint').fill('https://s3.example.com');
  await field(page, 'Region').fill('eu-west-1');
  await expect(field(page, 'Endpoint')).toHaveValue('https://s3.example.com');
  await field(page, 'Provider').selectOption('Cloudflare R2');
  await expect(field(page, 'Region')).toHaveValue('auto');
  await expect(field(page, 'Path style')).not.toBeChecked();
  await field(page, 'Provider').selectOption('MinIO');
  await expect(field(page, 'Region')).toHaveValue('us-east-1');
  await expect(field(page, 'Path style')).toBeChecked();
  await expectNoSidewaysScroll(page);

  const { endpoint, keyId, secret } = bucket.settings;
  await field(page, 'Endpoint').fill('http://192.0.2.1:9000');
  await field(page, 'Bucket').fill('audit-photos');
  await field(page, 'Name in this app').fill('Northside photos');
  await field(page, 'Key ID').fill(keyId);
  await field(page, 'Secret key').fill('a wrong key');
  await save.click();
  await expect(page.getByText('Use https. Without encryption only a storage on this computer can be used.')).toBeVisible();
  await field(page, 'Endpoint').fill(endpoint);
  await field(page, 'Secret key').fill('a-wrong-key');
  await save.click();
  await expect(page.getByRole('region', { name: 'Add a storage' })).toContainText('Writing a file did not work. Look at the marked field.');
  expect(((await (await page.request.get('/api/connections/storage')).json()) as Storages).storages).toHaveLength(1);
  await field(page, 'Secret key').fill(secret);
  await page.getByRole('button', { name: 'Test connection' }).click();
  await expect(page.getByText('It works. A small file was written, read back and deleted. Nothing is saved yet.')).toBeVisible();
  await expect(row(page, 'Northside photos')).toHaveCount(0);
  await save.click();
  await expect(page.getByText('New photos go to Northside photos from now on. The files you have stay where they are until you move them.')).toBeVisible();
  await expect(row(page, 'Northside photos')).toContainText('In use');
  await expect(row(page, 'This computer')).not.toContainText('In use');
  expect(bucket.files.size).toBe(0);
  expect(await (await page.request.get('/api/connections/storage')).text()).not.toContain(secret);

  // The rest of the audit has its photos in the bucket. The report and the PDF show both.
  await page.goto(`/audits/${id}`);
  await expect(question(page, 2).getByRole('list', { name: 'Photos of question 2' }).locator('img')).toHaveCount(1);
  await addPhotos(page, 2, { name: 'After.jpg', body: await fridge(page, '8.1 °C') });
  await expect.poll(() => photosOnServer(page, id)).toBe(2);
  expect(bucket.files.size).toBe(3);
  await finish(page);
  const { data } = await sharePdf(page);
  expect(pdfText(data).join(' ')).not.toContain('could not be read');
  expect(data.toString('latin1').match(/\/Subtype ?\/Image/g)!.length).toBeGreaterThanOrEqual(2);

  // The move stops and carries on. What is on this computer stays there.
  const onDisk = () => readdirSync(join(server.folder, 'storage'), { recursive: true }).toSorted();
  const before = onDisk();
  expect(before.length).toBeGreaterThanOrEqual(3);
  let release = () => {};
  const held = new Promise<void>((done) => (release = done));
  bucket.before = (method) => (method === 'PUT' ? held : undefined);
  await page.goto('/connections');
  await page.getByRole('button', { name: 'Move the files of This computer' }).click();
  const sheet = page.getByRole('dialog', { name: 'Move the files of This computer?' });
  await expect(sheet).toContainText('The copies in the old place stay.');
  await sheet.getByRole('button', { name: 'Move files' }).click();
  const move = page.getByRole('region', { name: 'From This computer to Northside photos' });
  await expect(move).toContainText('Moving');
  await move.getByRole('button', { name: 'Stop moving' }).click();
  await expect(move).toContainText('Stopped');
  release();
  await move.getByRole('button', { name: 'Carry on' }).click();
  await expect(move.getByText('Moved', { exact: true })).toBeVisible();
  await expect(row(page, 'This computer')).toContainText('No files');
  expect(onDisk()).toEqual(before);
  await page.reload();
  await expect(move.getByText('Moved', { exact: true })).toBeVisible();
  await page.goto(`/audits/${id}/report`);
  for (const name of ['Photo 1 of question 2', 'Photo 2 of question 2']) {
    const photo = page.getByRole('img', { name, exact: true });
    await expect(photo).toHaveAttribute('src', /^\/api\/files\//);
    await expect.poll(() => photo.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0);
  }

  // Back to this computer. The bucket stays in the list for its files.
  await page.goto('/connections');
  await page.getByRole('button', { name: 'Use This computer' }).click();
  await expect(page.getByText('New photos go to This computer from now on.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Remove Northside photos' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Edit Northside photos' }).click();
  await page.getByRole('region', { name: 'Edit Northside photos' }).getByLabel('Name in this app').fill('Old bucket');
  await page.getByRole('region', { name: 'Edit Northside photos' }).getByRole('button', { name: 'Save changes' }).click();
  await expect(row(page, 'Old bucket')).toContainText('bucket audit-photos');
  await expect(row(page, 'This computer')).toContainText('In use');
});

test('keeps a photo while its storage is away, and names it in the PDF', async ({ server, phone, bucket }) => {
  const page = await phone.open('/connections');
  await signIn(page);
  await expect(panel(page)).toBeVisible();
  const saved = await page.request.put('/api/connections/storage/01980000-0000-7000-8000-00000000000b', { data: bucket.settings, headers: { Origin: server.url } });
  expect(saved.status()).toBe(200);
  await page.goto('/');
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answerTwo(page);
  bucket.before = () => 403;
  await addPhotos(page, 2, { name: 'Fridge.jpg', body: await fridge(page, '8.4 °C') });
  await expect.poll(() => server.stored.filter(({ line, status }) => /^PUT .*content$/.test(line) && status === 500).length).toBeGreaterThan(0);
  expect(await photosOnServer(page, id)).toBe(0);
  bucket.before = () => {};
  await page.reload();
  await expect.poll(() => photosOnServer(page, id), { timeout: 15_000 }).toBe(1);

  bucket.before = () => 403;
  await finish(page);
  const waiting = sharePdf(page);
  let done = false;
  void waiting.then(() => (done = true));
  await expect.poll(() => (server.hurry(), done), { timeout: 20_000 }).toBe(true);
  const { data } = await waiting;
  writeFileSync(`e2e/shots/photo-missing-${test.info().project.name}.pdf`, data); // to look at
  expect(pdfText(data).join(' ')).toContain('One photo could not be read from the photo storage when this PDF was made: photo 1 of question 2.');
  // On the phone its small copy is shown instead.
  const photo = page.getByRole('img', { name: 'Photo 1 of question 2', exact: true });
  await page.goto(`/audits/${id}/report`);
  await expect(photo).toHaveAttribute('src', /^blob:/);
  await expect.poll(() => photo.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0);
});

test('goes on working while the photos on screen do not come', async ({ phone, server, bucket }) => {
  const page = await phone.open('/connections');
  await signIn(page);
  await expect(panel(page)).toBeVisible();
  await page.request.put('/api/connections/storage/01980000-0000-7000-8000-00000000000b', { data: bucket.settings, headers: { Origin: server.url } });
  await page.goto('/');
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answerTwo(page);
  const names = Array.from({ length: 8 }, (_, i) => `No ${i + 1}`);
  await addPhotos(page, 2, ...(await Promise.all(names.map(async (name) => ({ name: `${name}.jpg`, body: await fridge(page, name, 400, 300) })))));
  await expect.poll(() => photosOnServer(page, id)).toBe(8);
  // From then on the phone has only the small copies.
  await finish(page);

  let release = () => {};
  const held = new Promise<void>((done) => (release = done));
  let asked = 0;
  bucket.before = (method) => (method === 'GET' ? (asked++, held) : undefined);
  await page.goto(`/audits/${id}/report`, { waitUntil: 'commit' });
  await expect(page.getByRole('img', { name: 'Photo 8 of question 2', exact: true })).toBeAttached();
  await expect.poll(() => asked).toBeGreaterThanOrEqual(4);
  expect(await page.evaluate(async () => (await fetch('/api/audits', { signal: AbortSignal.timeout(3000) })).status)).toBe(200);
  release();
  for (const name of ['Photo 1 of question 2', 'Photo 8 of question 2']) {
    const photo = page.getByRole('img', { name, exact: true });
    await photo.scrollIntoViewIfNeeded();
    await expect.poll(() => photo.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0);
  }
});
