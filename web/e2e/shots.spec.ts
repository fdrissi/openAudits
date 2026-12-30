import { readdirSync, truncateSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page } from '@playwright/test';
import type { Bootstrap, Delivery, Download, ExtraFieldDetails, PeopleSetUp, ReportTagDetails, SavePerson, SaveRole, SaveRule, SiteDetails, SiteList } from '../src/api/types';
import { usualDesign } from '../src/design';
import { newId } from '../src/ids';
import { answer, expect, expectNoSidewaysScroll, idOf, isPhone, markFinished, ownerEmail, question, sharePdf, sign, signIn, startAudit, test } from './app';
import { approveLink, decide, finishAudit, rule as addRule } from './approving';
import { addChecklist, ask, change, contentOf, idOfChecklist } from './checklists';
import { monday, someRounds } from './figures';
import { actionOf, addFixer, ben, dayFromNow, fix, get, giveActions, giveReport, linkIn, mailsTo, put, step, subjectOf, tell } from './given';
import { setText } from './looking';
import { mailFiles } from './mail';
import { pdfText } from './pdf';
import { installed, kept, signal, test as phoneTest } from './phone';
import { addPhotos, fridge, logo } from './pictures';
import { addSchedule, doPlanned, fillForm, pick, planned, section, weekOf } from './schedules';

async function shoot(page: Page, name: string) {
  await page.evaluate(() => document.fonts.ready);
  await expectNoSidewaysScroll(page);
  await page.screenshot({ path: `e2e/shots/${name}-${test.info().project.name}.png` });
}

// A picture of every screen in e2e/shots, to look at after a change.
test('pictures of every screen', async ({ page }) => {
  await page.goto('/sign-in');
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
  await shoot(page, 'sign-in-empty');
  await page.getByLabel('Email').fill('owner');
  await page.getByRole('textbox', { name: 'Password' }).fill('not the password');
  await page.getByRole('link', { name: 'Forgotten password?' }).click();
  await expect(page.getByText('This app cannot send emails yet', { exact: false })).toBeVisible();
  await shoot(page, 'sign-in-help');
  await page.getByRole('link', { name: 'Back to sign in' }).click();
  await page.getByRole('textbox', { name: 'Password' }).fill('not the password');
  await page.getByLabel('Email').fill(`shots-${test.info().project.name}@northside.example`);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByText('do not match')).toBeVisible();
  await shoot(page, 'sign-in-wrong');

  await signIn(page);
  await expect(page.getByText('No audits today')).toBeVisible();
  await shoot(page, 'today');

  await page.goto('/checklists');
  await expect(page.getByRole('table', { name: 'Checklists' })).toBeVisible();
  await shoot(page, 'checklists');
  if (isPhone(page)) {
    await page.getByRole('button', { name: 'Menu' }).click();
    await shoot(page, 'menu');
  }

  await page.goto('/nothing-here');
  await expect(page.getByText('There is nothing at this address')).toBeVisible();
  await shoot(page, 'not-found');
});

test('pictures of a part that did not load', async ({ page, context }) => {
  await page.addInitScript(() => Reflect.deleteProperty(Navigator.prototype, 'serviceWorker'));
  await page.goto('/settings');
  await signIn(page);
  await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
  await context.setOffline(true);
  await page.getByRole('button', { name: 'Change password' }).click();
  await expect(page.getByRole('dialog', { name: 'This did not load' })).toBeVisible();
  await shoot(page, 'part-not-loaded');
});

test('pictures of an audit from start to report', async ({ page, context }) => {
  const down = () => page.locator('main').evaluate((main) => main.scrollTo(0, main.scrollHeight));
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Opening checks', 'Mill Road');
  await answer(page, 1, 2, 'Pass');
  await page.getByRole('link', { name: 'Save and close' }).click();

  await page.getByRole('link', { name: 'Start audit' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Start audit' })).toBeVisible();
  await shoot(page, 'start');
  await page.getByRole('button', { name: 'Food safety' }).click();
  await page.getByRole('button', { name: 'Add a site' }).click();
  await page.getByRole('button', { name: 'Save site' }).click();
  await page.getByLabel('Site name').scrollIntoViewIfNeeded();
  await shoot(page, 'start-new-site');
  await page.getByRole('button', { name: 'Add a site' }).click();
  await page.getByRole('button', { name: 'Harbour Street' }).click();
  await down();
  await shoot(page, 'start-ready');
  await page.getByRole('button', { name: 'Start audit' }).click();

  await answer(page, 1, 1, 'Pass');
  await question(page, 2).getByRole('button', { name: 'Fail' }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await shoot(page, 'runner-needs-action');
  await page.getByRole('dialog').getByRole('link', { name: 'Create action' }).click();
  await expect(page.getByLabel('What needs doing')).toBeVisible();
  await shoot(page, 'action');
  await page.getByRole('button', { name: 'Tom Lindqvist' }).click();
  await page.getByRole('button', { name: 'High' }).click();
  await page.getByLabel('Due date').fill(new Date(Date.now() + 3 * 86_400_000).toISOString().slice(0, 10));
  await down();
  await shoot(page, 'action-ready');
  await page.getByLabel('Add photo').setInputFiles({ name: 'Fridge.jpg', mimeType: 'image/jpeg', buffer: await fridge(page, '8.4 °C', 2000, 1500) });
  await expect(page.locator('main img')).toBeVisible();
  await down();
  await shoot(page, 'action-photo');
  await page.getByRole('button', { name: 'Create action' }).click();
  await question(page, 2).getByLabel('Comment').fill('Read 8 °C twice, door seal torn.');
  await addPhotos(page, 2, { name: 'Seal.jpg', body: await fridge(page, '8.1 °C', 1500, 2000) });
  await question(page, 2).locator('input[type=file]').last().setInputFiles({ name: 'Service record fridge 2.csv', mimeType: 'text/csv', buffer: Buffer.from('Date,Done\n2026-11-02,yes\n') });
  await expect(page.getByRole('button', { name: 'Service record fridge 2.csv' })).toBeVisible();
  await shoot(page, 'runner-failed');
  await page.getByRole('button', { name: 'Photo 1 of question 2' }).click();
  await expect(page.getByRole('dialog').locator('img')).toBeVisible();
  await shoot(page, 'photo-sheet');
  await page.getByRole('button', { name: 'Remove photo' }).click();
  await shoot(page, 'photo-remove');
  await page.getByRole('button', { name: 'Keep the photo' }).click();
  await page.getByRole('link', { name: 'Mark up' }).click();
  await expect(page.locator('[data-photo] img')).toBeVisible();
  const photo = (await page.locator('[data-photo]').boundingBox())!;
  const at = (x: number, y: number) => [photo.x + photo.width * x, photo.y + photo.height * y] as const;
  const draw = async (...points: [number, number][]) => {
    await page.mouse.move(...at(...points[0]!));
    await page.mouse.down();
    for (const point of points) await page.mouse.move(...at(...point), { steps: 6 });
    await page.mouse.up();
  };
  await draw([0.33, 0.12], [0.5, 0.09], [0.68, 0.13], [0.7, 0.24], [0.5, 0.33], [0.32, 0.29], [0.32, 0.14]);
  await page.getByRole('button', { name: 'Arrow' }).click();
  await page.getByRole('button', { name: 'Yellow' }).click();
  await draw([0.85, 0.62], [0.66, 0.34]);
  await page.getByRole('button', { name: 'Text' }).click();
  await page.getByRole('textbox', { name: 'Text to place' }).fill('Should be 5 °C');
  await page.mouse.click(...at(0.78, 0.7));
  await shoot(page, 'annotate');
  await page.getByRole('button', { name: 'Attach to question 2' }).click();
  await expect(page.getByRole('button', { name: /^Photo 1 of question 2, marked/ })).toBeVisible();
  await shoot(page, 'runner-photos');
  await answer(page, 3, 8, 'Pass');
  await answer(page, 9, 9, 'N/A');
  await answer(page, 10, 10, 'Pass');
  await answer(page, 11, 11, 'Fail');
  await page.getByRole('button', { name: 'Carry on' }).click();
  await shoot(page, 'runner-photo-required');
  await answer(page, 12, 13, 'Pass');
  await question(page, 12).getByRole('button', { name: 'How to check this' }).click();
  await shoot(page, 'runner-help');
  await answer(page, 14, 17, 'Pass');
  await down();
  await shoot(page, 'runner-end');
  await page.getByRole('button', { name: 'Remove this audit' }).click();
  await shoot(page, 'runner-remove');
  await page.getByRole('button', { name: 'Keep it' }).click();
  await page.getByRole('link', { name: 'Sign off, 1 unanswered' }).click();
  await expect(page.getByText('This audit failed')).toBeVisible();
  await shoot(page, 'sign-off');
  await page.getByLabel('Summary note').fill('Fridge 2 is out of use until the seal is replaced.');
  await sign(page);
  await down();
  await shoot(page, 'sign-off-signed');
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await expect(page.getByText('Not done yet')).toBeVisible();
  await shoot(page, 'review-open');
  await page.getByRole('link', { name: 'Add a photo to question 11' }).click();
  await addPhotos(page, 11, { name: 'Label.jpg', body: await fridge(page, 'No date', 1600, 1200) });
  await page.goto(`/audits/${idOf(page)}/review`);
  await page.getByRole('button', { name: 'Mark question 18 as N/A' }).click();
  await down();
  await shoot(page, 'review-ready');

  await context.setOffline(true);
  await markFinished(page);
  await expect(page.getByText('Waiting to send.')).toBeVisible();
  await shoot(page, 'report-waiting');
  await context.setOffline(false);
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeVisible();
  await shoot(page, 'report');
  await page.getByRole('heading', { name: 'What failed' }).scrollIntoViewIfNeeded();
  await page.locator('main').evaluate((main) => main.scrollBy(0, 500));
  await expect.poll(() => page.locator('main img').evaluateAll((all) => all.every((image) => (image as HTMLImageElement).naturalWidth > 0))).toBe(true);
  await shoot(page, 'report-photos');
  const { data } = await sharePdf(page);
  writeFileSync(`e2e/shots/photos-${test.info().project.name}.pdf`, data);
  // The signature is in one piece, and with an answer on its page.
  expect(pdfText(data).at(-1)).toMatch(/18 No sign of pests N\/A Signature Amara Osei/);
  await down();
  await shoot(page, 'report-end');

  await page.goto('/');
  await expect(page.getByRole('link', { name: /Food safety/ })).toBeVisible();
  await shoot(page, 'today-with-audits');
  await page.goto('/audits');
  await expect(page.getByRole('link', { name: /Food safety/ }).first()).toBeVisible();
  await shoot(page, 'audits');
});

phoneTest('pictures of the installed app with no signal', async ({ server, phone }) => {
  phone.sharesFiles = true;
  const page = await phone.open();
  await signIn(page);
  await installed(page);
  await startAudit(page, 'Opening checks');
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  const photos = [await fridge(page, '8.1 °C', 1500, 2000), await fridge(page, '4.2 °C', 1600, 1200)];
  await addPhotos(page, 2, ...photos.map((body, i) => ({ name: `Fridge ${i + 1}.jpg`, body })));
  await answer(page, 3, 12, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  // A computer downloads it.
  if (isPhone(page)) {
    await page.getByRole('button', { name: 'Share as PDF' }).click();
    await expect(page.getByRole('button', { name: 'PDF ready, share it' })).toBeVisible();
    await shoot(page, 'report-pdf-ready');
  }
  await expect.poll(() => kept(page, 'outbox', 'blobs')).toEqual([0, 0]);
  const report = page.url();
  await server.stop();
  await page.goto(report);
  await expect(page.getByText('Offline. The full photos need a signal.')).toBeVisible();
  await shoot(page, 'report-offline');
  await page.getByRole('heading', { name: 'What failed' }).scrollIntoViewIfNeeded();
  await page.locator('main').evaluate((main) => main.scrollBy(0, 300));
  await expect.poll(() => page.locator('main img').evaluateAll((all) => all.every((image) => (image as HTMLImageElement).naturalWidth > 0))).toBe(true);
  await shoot(page, 'report-offline-photos');

  await page.goto('/');
  await startAudit(page, 'Food safety', 'Mill Road');
  await answer(page, 1, 1, 'Pass');
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  await addPhotos(page, 1, { name: 'Fridge.jpg', body: photos[0]! });
  await page.goto('/settings');
  const save = page.getByRole('button', { name: 'Save a copy of unsent work' });
  await save.scrollIntoViewIfNeeded();
  await shoot(page, 'settings-waiting');
  await save.click();
  await expect(page.getByRole('button', { name: 'Copy ready, share it' }).or(page.getByText('A copy was saved as a file.'))).toBeVisible();
  await shoot(page, 'settings-copy');

  await server.start();
  server.release();
  await page.goto('/');
  await expect(page.getByText('A new version is ready')).toBeVisible();
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  await shoot(page, 'today-new-version');
});

phoneTest('pictures of a report by email', async ({ server, phone, mail }) => {
  const page = await phone.open();
  await signIn(page);
  await installed(page);
  const headers = { Origin: server.url };
  const bottom = () => page.locator('main').evaluate((main) => main.scrollTo(0, main.scrollHeight));
  const emails = page.getByRole('region', { name: 'Report by email' }).locator('> div > ul > li');
  const again = async (subject: string) => {
    await page.getByRole('link', { name: 'Send by email' }).click();
    await page.getByLabel('Subject').fill(subject);
    await page.getByRole('button', { name: /^Send to/ }).click();
  };

  await startAudit(page, 'Opening checks');
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  await addPhotos(page, 2, { name: 'Fridge.jpg', body: await fridge(page, '8.1 °C', 1500, 2000) });
  await answer(page, 3, 12, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await page.getByRole('button', { name: 'Mark as finished' }).click();
  await expect(page.getByRole('button', { name: 'Send to 2 people' })).toBeVisible();
  await shoot(page, 'send-report');
  await bottom();
  await shoot(page, 'send-report-end');
  const subject = await page.getByLabel('Subject').inputValue();
  await page.getByLabel('Add an email').fill('tom@northside');
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await page.getByLabel('Subject').fill('');
  await page.getByRole('button', { name: /^Send to/ }).click();
  await shoot(page, 'send-report-error');
  await page.getByLabel('Add an email').fill('');
  await page.getByLabel('Subject').fill(subject);
  await page.getByRole('button', { name: /^Send to/ }).click();
  await expect(emails.first()).toContainText('Saved as a file');
  await shoot(page, 'report-email-saved');

  // The same with one each, and with a PDF that is too large for an email.
  const { checklists, deliveries } = (await (await page.request.get('/api/bootstrap')).json()) as Bootstrap;
  const checklist = checklists.find(({ name }) => name === 'Opening checks')!;
  const separate = { ...deliveries.find(({ checklistId }) => checklistId === checklist.id)!, combined: false } satisfies Delivery;
  await page.request.put(`/api/checklists/${checklist.id}/delivery`, { data: separate, headers });
  await again('Separate');
  await expect(emails.first()).toContainText('Saved as a file');
  await page.request.put(`/api/checklists/${checklist.id}/delivery`, { data: { ...separate, combined: true }, headers });
  const reports = readdirSync(server.folder, { recursive: true, encoding: 'utf8' }).filter((name) => name.endsWith('.pdf'));
  expect(reports).toHaveLength(1);
  truncateSync(join(server.folder, reports[0]!), 21 * 2 ** 20);
  await again('Too large');
  await expect(emails).toHaveCount(3);
  await expect(emails.first()).toContainText('Saved as a file');
  const files = mailFiles(server.folder);
  const about = (words: string) => files.filter(({ head }) => head.includes(words));
  expect(files).toHaveLength(4);
  expect(about('Separate')).toHaveLength(2);
  expect(about('Too large')[0]!.pdf).toBeNull();
  expect(about('Too large')[0]!.text).toContain(`${server.url}/audits/${idOf(page)}/report`);
  if (isPhone(page)) {
    for (const [name, words] of [['combined', '92%'], ['separate', 'Separate'], ['too-large', 'Too large']] as const) writeFileSync(`e2e/shots/email-${name}.eml`, about(words)[0]!.raw, 'latin1');
  }

  await page.goto('/connections');
  await expect(page.getByText('No mail server is set up')).toBeVisible();
  await shoot(page, 'connections-empty');
  await page.request.put('/api/connections/mail', { data: { ...mail.settings, userName: 'audit', password: 'a test password' }, headers });
  await page.reload();
  const trial = page.getByRole('region', { name: 'Send a test email' });
  await trial.getByLabel('Send it to').fill('amara@northside.example');
  await shoot(page, 'connections-saved');
  await trial.getByRole('button', { name: 'Send a test' }).click();
  await expect.poll(() => mail.took.length).toBe(1);
  await page.request.put('/api/connections/mail', { data: { ...mail.settings, port: 1, userName: 'audit', password: 'a test password' }, headers });
  await trial.getByRole('button', { name: 'Send a test' }).click();
  await expect(trial).toContainText('could not be reached');
  await trial.scrollIntoViewIfNeeded();
  await shoot(page, 'connections-failed');
  await page.getByRole('button', { name: 'Remove this mail server' }).scrollIntoViewIfNeeded();
  await shoot(page, 'connections-remove');
  await page.getByRole('button', { name: 'Remove this mail server' }).click();
  await shoot(page, 'connections-remove-ask');
  await page.getByRole('button', { name: 'Remove mail server' }).click();
  await expect(page.getByText('The mail server and its password are removed.')).toBeVisible();
  await shoot(page, 'connections-removed');

  await page.goto('/report-design');
  await page.getByRole('button', { name: 'Food safety' }).click();
  await page.getByRole('button', { name: 'Email delivery' }).click();
  await page.getByLabel('Also to').fill('head.office@northside.example');
  await shoot(page, 'report-design-email');
  await page.getByRole('region', { name: 'Preview of the email' }).scrollIntoViewIfNeeded();
  await shoot(page, 'report-design-email-preview');

  await page.request.put('/api/connections/mail', { data: mail.settings, headers });
  await page.goto('/audits');
  await page.getByRole('link', { name: /Opening checks/ }).first().click();
  await again('Opening checks, sent');
  await expect(emails.first()).toContainText('Sent');
  await shoot(page, 'report-email-sent');
  mail.refuses.add('tom@northside.example');
  await again('Opening checks, refused');
  await expect(emails.first()).toContainText('Not sent to 1 of 2');
  await shoot(page, 'report-email-failed');
  // Removed while one of the two still waits.
  mail.refuses.clear();
  mail.later.add('office@northside.example');
  await again('Opening checks, removed');
  await expect(emails.first()).toContainText('It is tried again');
  await page.request.delete('/api/connections/mail', { headers });
  server.hurry();
  await again('Opening checks, as a file');
  await expect(emails.nth(1)).toContainText('office@northside.example, copy, saved as a file');
  await shoot(page, 'report-email-partly-saved');
  mail.later.clear();
  await page.request.put('/api/connections/mail', { data: mail.settings, headers });
  // The server is there and the mail server is not: tried again later.
  await mail.stop();
  await again('Opening checks, later');
  await expect(emails.first()).toContainText('It is tried again');
  await shoot(page, 'report-email-later');

  await server.stop();
  await page.getByRole('link', { name: 'Send by email' }).click();
  await expect(page.getByText('You are offline. The report goes out when you reconnect.')).toBeVisible();
  await shoot(page, 'send-report-offline');
  await page.getByRole('button', { name: /^Send to/ }).click();
  await expect(emails.first()).toContainText('Waiting to send');
  await shoot(page, 'report-email-waiting');
});

phoneTest('pictures of the photo storage', async ({ server, phone, bucket }) => {
  const page = await phone.open();
  await signIn(page);
  const headers = { Origin: server.url };
  await startAudit(page, 'Opening checks');
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  await addPhotos(page, 2, { name: 'Fridge.jpg', body: await fridge(page, '8.4 °C') }, { name: 'Seal.jpg', body: await fridge(page, '8.1 °C') });
  await expect.poll(() => server.taken(/^PUT .*\/content$/)).toBe(2);

  await page.goto('/connections');
  const list = page.getByRole('region', { name: 'Photo storage' });
  const form = page.getByRole('region', { name: 'Add a storage' });
  const bring = (region: typeof list) => region.evaluate((element) => element.scrollIntoView({ block: 'start' }));
  await bring(list);
  await shoot(page, 'storage-local');
  await page.getByRole('button', { name: 'Add a storage' }).click();
  await form.getByLabel(/^Provider/).selectOption('Amazon S3');
  await form.getByLabel(/^Region/).fill('eu-central-1');
  await bring(form);
  await shoot(page, 'storage-form');
  await form.getByLabel(/^Provider/).selectOption('Backblaze B2');
  await bring(form);
  await shoot(page, 'storage-form-backblaze');
  await form.getByLabel(/^Provider/).selectOption('Cloudflare R2');
  await bring(form);
  await shoot(page, 'storage-form-cloudflare');
  await form.getByRole('button', { name: 'Save and use' }).click();
  await expect(form).toContainText('Type the key ID.');
  await form.getByLabel(/^Secret key/).scrollIntoViewIfNeeded();
  await shoot(page, 'storage-form-empty');
  const { endpoint, keyId } = bucket.settings;
  await form.getByLabel(/^Provider/).selectOption('MinIO');
  await form.getByLabel(/^Endpoint/).fill(endpoint);
  await form.getByLabel(/^Bucket/).fill('audit-photos');
  await form.getByLabel(/^Key ID/).fill(keyId);
  await form.getByLabel(/^Secret key/).fill('a-wrong-key');
  await form.getByRole('button', { name: 'Test connection' }).click();
  await expect(form).toContainText('Writing a file did not work. Look at the marked field.');
  await form.getByRole('button', { name: 'Cancel' }).scrollIntoViewIfNeeded();
  await shoot(page, 'storage-form-refused');
  await form.getByRole('button', { name: 'Cancel' }).click();

  await page.request.put('/api/connections/storage/01980000-0000-7000-8000-00000000000b', { data: bucket.settings, headers });
  await page.reload();
  await bring(list);
  await shoot(page, 'storage-bucket');
  await list.getByRole('button', { name: 'Move the files of This computer' }).click();
  await shoot(page, 'storage-move-ask');
  // One file is not what it was any more, and the last one takes a while.
  const files = join(server.folder, 'storage');
  const changed = readdirSync(files, { recursive: true, encoding: 'utf8' }).filter((name) => /\.\w+$/.test(name)).toSorted()[0]!;
  writeFileSync(join(files, changed), 'not a photo');
  let release = () => {};
  const held = new Promise<void>((done) => (release = done));
  const taken = new Set<string>();
  bucket.before = (method, key) => {
    if (method === 'PUT') taken.add(/[0-9a-f-]{36}/.exec(key)![0]);
    return taken.size > 1 ? held : undefined;
  };
  await page.getByRole('button', { name: 'Move files' }).click();
  const move = page.getByRole('region', { name: 'From This computer to Northside photos' });
  await expect(move).toContainText('1 of ');
  await bring(list);
  await shoot(page, 'storage-moving');
  release();
  await expect(move).toContainText('is not what was stored there');
  await expect(move.getByRole('button', { name: 'Stop moving' })).toHaveCount(0);
  await bring(move);
  await shoot(page, 'storage-move-failed');
});

phoneTest('pictures of what sets up the company', async ({ phone }) => {
  const page = await phone.open('/sites/departments');
  await signIn(page);
  const add = async (what: string, name: string) => {
    await page.getByRole('button', { name: `Add ${what}` }).click();
    await expect(page.getByRole('heading', { name: `New ${what}` })).toBeFocused();
    await page.getByRole('textbox', { name: 'Name', exact: true }).fill(name);
  };
  const save = async (name: string) => {
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText(`${name} saved.`)).toBeVisible();
  };
  const change = (part: string) => page.getByRole('button', { name: `Change ${part}` }).click();

  await add('department', 'Cafes');
  await page.getByLabel('Short name').fill('CAF');
  await page.getByLabel('Choose a logo').setInputFiles({ name: 'Cafes.png', mimeType: 'image/png', buffer: await logo(page, 'Cafes', '#2C4A3E') });
  await page.getByLabel('Usual start time').fill('07:00');
  await page.getByLabel('Usual finish time').fill('17:30');
  await shoot(page, 'departments-new');
  await save('Cafes');
  await add('department', 'Bakeries');
  await save('Bakeries');
  await shoot(page, 'departments');

  await page.getByRole('link', { name: 'Fixers' }).click();
  await expect(page.getByText('No fixers yet.')).toBeVisible();
  await shoot(page, 'fixers-empty');
  await page.getByRole('button', { name: 'Add fixer' }).click();
  await page.getByRole('textbox', { name: 'Full name' }).fill('Sam Repair');
  await page.getByRole('textbox', { name: 'Email', exact: true }).fill('sam');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Email', exact: true })).toBeFocused();
  await shoot(page, 'fixers-refused');
  await page.getByRole('textbox', { name: 'Email', exact: true }).fill('sam@repairs.example');
  await page.getByLabel('Department').selectOption({ label: 'Cafes' });
  await page.getByLabel('Default fixer').check();
  await shoot(page, 'fixers-new');
  await save('Sam Repair');
  await shoot(page, 'fixers');
  await page.getByRole('link', { name: 'Departments' }).click();
  await page.getByRole('button', { name: /^Cafes/ }).click();
  await expect(page.getByRole('heading', { name: 'Cafes' })).toBeVisible();
  await page.getByRole('button', { name: 'Save', exact: true }).scrollIntoViewIfNeeded();
  await shoot(page, 'departments-change');

  await page.getByRole('link', { name: 'Tags' }).click();
  for (const [name, ...tags] of [['Region', 'North', 'South'], ['Kind', 'With kitchen', 'Takeaway only', 'Late opening']] as const) {
    await add('category', name);
    for (const [i, tag] of tags.entries()) {
      await page.getByRole('button', { name: 'Add a tag' }).click();
      await expect(page.getByRole('textbox', { name: `Tag ${i + 1}` })).toBeFocused();
      await page.getByRole('textbox', { name: `Tag ${i + 1}` }).fill(tag);
    }
    if (name === 'Kind') await shoot(page, 'tags-new');
    await save(name);
  }
  await shoot(page, 'tags');

  await page.getByRole('link', { name: 'Sites' }).last().click();
  await expect(page.getByRole('table', { name: 'Sites' })).toBeVisible();
  await page.getByRole('button', { name: /^Harbour Street/ }).click();
  await page.getByLabel('Department').selectOption({ label: 'Cafes' });
  await page.getByRole('textbox', { name: 'Code', exact: true }).fill('LON-CENTRAL-014-EAST');
  await page.getByRole('textbox', { name: 'Name' }).focus();
  await shoot(page, 'sites-change');
  for (const part of ['time zone', 'map position', 'report emails', 'tags and fixer']) await change(part);
  await page.getByRole('searchbox', { name: 'Search a city or region' }).fill('europe');
  await page.getByLabel('Latitude').fill('north');
  await page.getByLabel('Longitude').fill('-0.1276');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByLabel('Latitude')).toBeFocused();
  await shoot(page, 'sites-refused');
  await page.getByLabel('Latitude').fill('51.5072');
  await page.getByRole('button', { name: 'With kitchen' }).click();
  await page.getByRole('button', { name: 'North' }).click();
  await page.getByLabel('Usual fixer').selectOption({ label: 'Sam Repair' });
  await page.getByRole('button', { name: 'Save', exact: true }).scrollIntoViewIfNeeded();
  await shoot(page, 'sites-parts');
  await save('Harbour Street');
  await shoot(page, 'sites');
  await page.getByRole('button', { name: /^Mill Road/ }).click();
  await page.getByRole('button', { name: 'Archive this site' }).click();
  await shoot(page, 'sites-archive');
  await page.getByRole('button', { name: 'Keep it' }).click();
  await page.getByRole('button', { name: 'Cancel' }).click();

  await page.getByRole('button', { name: 'Import' }).click();
  await shoot(page, 'import');
  const { sites } = (await (await page.request.get('/api/setup/sites')).json()) as SiteList;
  const code = sites.find(({ name }) => name === 'Mill Road')!.code;
  const rows = [
    'Name;Code;Address;Postcode;Department;Tags;Latitude;Longitude;Manager',
    `Mill Road;${code};3 Mill Road;;Cafes;With kitchen;;;Ann`,
    'Old Dock;OD1;1 Dock Lane;AB1 2CD;Kiosks;Seaside, North;51.5;-0.12;Ben',
    'Park Gate;WAREHOUSEMANCHESTER1;12 Park Lane;AB2 3EF;Bakeries;;;;',
    'Hill Top;WAREHOUSEMANCHESTER1;9 Hill Road;;;;ninety;;',
  ];
  await page.getByLabel('Choose the file with the sites').setInputFiles({ name: 'Sites.csv', mimeType: 'text/csv', buffer: Buffer.from(rows.join('\r\n')) });
  await expect(page.getByRole('heading', { name: 'What this file does' })).toBeFocused();
  await shoot(page, 'import-preview');
  await page.getByRole('region', { name: 'To correct' }).last().scrollIntoViewIfNeeded();
  await shoot(page, 'import-rows');
  await page.getByRole('button', { name: 'Add 1 site and change 1' }).click();
  await expect(page.getByText('1 site added and 1 site changed.')).toBeVisible();
  await shoot(page, 'import-done');

  await page.goto('/branding');
  await expect(page.getByLabel('Company name')).toHaveValue('Northside');
  await shoot(page, 'branding');
  await page.getByLabel('Choose a logo').setInputFiles({ name: 'Northside.png', mimeType: 'image/png', buffer: await logo(page, 'Northside', '#6B2737') });
  await page.getByRole('button', { name: 'Grey blue' }).click();
  await page.getByRole('region', { name: 'Live preview' }).scrollIntoViewIfNeeded();
  await shoot(page, 'branding-light');
  await page.getByRole('textbox', { name: 'Brand colour' }).fill('#FFFFFF');
  await page.getByRole('button', { name: 'Remove logo' }).click();
  await page.getByText('Readable text').scrollIntoViewIfNeeded();
  await shoot(page, 'branding-white');
  await page.getByRole('region', { name: 'Live preview' }).scrollIntoViewIfNeeded();
  await shoot(page, 'branding-white-preview');
  await page.getByLabel('Choose a logo').setInputFiles({ name: 'Northside.png', mimeType: 'image/png', buffer: await logo(page, 'Northside', '#6B2737') });
  await page.getByRole('button', { name: 'Burgundy' }).click();
  await page.getByRole('button', { name: 'Save branding' }).click();
  await expect(page.getByText('Finished ones stay as they are.')).toBeVisible();
  await page.evaluate(() => scrollTo(0, 0));
  await shoot(page, 'branding-saved');

  await page.goto('/');
  await startAudit(page, 'Opening checks');
  await answer(page, 1, 12, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  await shoot(page, 'branding-report');
  // The server has it when it can make the PDF.
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeEnabled();
  await page.goto('/sites');
  await expect(page.getByRole('row', { name: /^Harbour Street/ })).toContainText('100%');
  await page.getByRole('region', { name: 'Sites' }).last().scrollIntoViewIfNeeded();
  await shoot(page, 'sites-scores');
});

const yard = `Section;Question;Type;Answers;Owner
Doors;Is every fire door shut?;;;Tom
;Does each door close by itself?;;Yes, No;Tom
;Who looked at the locks?;Text;;Ann
Yard;Is the gate shut at night?;;;Ann
;How warm is the store?;Temperature;;Ann
;Which bins are full?;Checkbox;Paper; Glass; Food;Ann
;Is the ground free of oil?;Traffic light;;Tom
;;;Ask Tom about the lamps;Tom
;Do all lamps work?;;;Tom
`.replace('Paper; Glass; Food', '"Paper; Glass; Food"');

phoneTest('pictures of a new checklist from a file, and of archived ones', async ({ phone }) => {
  const page = await phone.open('/checklists');
  await signIn(page);
  const button = (name: string | RegExp) => page.getByRole('button', { name, exact: true });
  await button('New checklist').click();
  await button('From a file').click();
  await expect(page.getByText('Any list works.')).toBeVisible();
  await shoot(page, 'checklist-file-empty');
  await page.getByLabel('Choose the file with the questions').setInputFiles({ name: 'Yard round.csv', mimeType: 'text/csv', buffer: Buffer.from(yard) });
  await expect(page.getByRole('table', { name: 'Rows of the file' })).toBeVisible();
  await shoot(page, 'checklist-file');
  await page.getByRole('group', { name: 'Which rows' }).evaluate((rows) => rows.scrollIntoView());
  await shoot(page, 'checklist-file-rows');
  await button('Close').click();
  for (const name of ['Fire safety', 'Opening checks']) {
    await button(`Archive ${name}`).click();
    await expect(page.getByText(`${name} is archived.`)).toBeVisible();
  }
  await shoot(page, 'checklists-undo');
  await button('Archived').click();
  await expect(button('Bring back Fire safety')).toBeVisible();
  await shoot(page, 'checklists-archived');
  await page.goto(`/checklists/${await idOfChecklist(page, 'Food safety')}`);
  await button('Download').click();
  await shoot(page, 'builder-download');
});

phoneTest('pictures of the first steps', async ({ phone, server }) => {
  const page = await phone.open('/get-started');
  await signIn(page);
  await expect(page.getByText('4 of 7 steps done')).toBeVisible();
  await shoot(page, 'get-started');
  const headers = { Origin: server.url };
  const mail = { server: '127.0.0.1', port: 2525, security: 'none', userName: '', password: '', fromName: 'Northside', fromAddress: 'audits@northside.example' };
  expect((await page.request.put('/api/connections/mail', { data: mail, headers })).ok()).toBe(true);
  const fixer = { userId: '', name: 'Brook Locks', email: 'locks@outside.example', cc: [], departmentId: '', approvalRequired: false, isDefault: false };
  expect((await page.request.put('/api/setup/fixers/01980000-0000-7000-8000-00000000f1f1', { data: fixer, headers })).ok()).toBe(true);
  expect((await page.request.put(`/api/checklists/${await idOfChecklist(page, 'Food safety')}/design`, { data: { ...usualDesign, title: 'Food safety report' }, headers })).ok()).toBe(true);
  await page.reload();
  await expect(page.getByText('All 7 steps are done')).toBeVisible();
  await page.getByRole('button', { name: 'Put away', exact: true }).click();
  await expect(page.getByText('Out of the menu.')).toBeVisible();
  await shoot(page, 'get-started-done');
  await page.goto('/settings');
  const again = page.getByRole('button', { name: 'Show them again', exact: true });
  await expect(again).toBeVisible();
  await again.evaluate((button) => button.scrollIntoView({ block: 'center' }));
  await shoot(page, 'settings-get-started');
});

phoneTest('pictures of the checklist builder', async ({ phone, server }) => {
  const page = await phone.open('/checklists');
  await signIn(page);
  const button = (name: string | RegExp) => page.getByRole('button', { name, exact: true });
  await expect(page.getByRole('table', { name: 'Checklists' })).toBeVisible();
  await shoot(page, 'checklists-own');
  await button('New checklist').click();
  await expect(page.getByRole('heading', { name: 'What it asks' })).toBeVisible();
  await shoot(page, 'checklist-starter');
  await button('Blank').click();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill('Delivery checks');
  await button('Create draft').click();
  await expect(page.getByText('Start with a section')).toBeVisible();
  await shoot(page, 'builder-empty');

  await page.goto(`/checklists/${await idOfChecklist(page, 'Food safety')}`);
  await expect(page.getByRole('heading', { level: 1, name: 'Food safety' })).toBeVisible();
  await expect(page.getByText('Saved', { exact: false }).first()).toBeVisible();
  await shoot(page, 'builder');
  await page.getByRole('button', { name: /^2/ }).first().click();
  await page.getByRole('button', { name: /^Fail/ }).click();
  await shoot(page, 'builder-answer');
  await page.getByRole('button', { name: /^Fail/ }).first().click();
  await page.getByRole('button', { name: /^Show only if/ }).click();
  await page.getByRole('checkbox', { name: /^Depends on another answer/ }).check();
  await page.getByRole('combobox', { name: 'Question to check' }).selectOption({ index: 1 });
  await page.getByRole('combobox', { name: 'Answer to match' }).selectOption({ label: 'Fail' });
  await page.getByRole('combobox', { name: 'Condition' }).scrollIntoViewIfNeeded();
  await shoot(page, 'builder-rule');
  await button('On the phone').click();
  await page.getByRole('region', { name: 'Phone preview' }).getByRole('button', { name: 'Pass' }).click();
  await shoot(page, 'builder-on-the-phone');
  await button('Try it').click();
  await expect(question(page, 1)).toBeVisible();
  await question(page, 1).getByRole('button', { name: 'Fail' }).click();
  await shoot(page, 'builder-try-it');

  // The numbers are those of the phone, so a question that is switched off has none.
  const off = await addChecklist(page, 'Closing checks', contentOf(['Kitchen', ask('Is the sink clean?'), ask('Is the old oven clean?', { active: false }), ask('Is the floor clean?')], ['Entrance', ask('Is the door locked?')]));
  await page.goto(`/checklists/${off}`);
  await button(/^Is the old oven clean\?/).click();
  await expect(page.getByRole('heading', { name: 'Question that is not active' })).toBeVisible();
  if (isPhone(page)) {
    await shoot(page, 'builder-not-active-question');
    await button('Back to the questions').click();
  }
  await expect(button(/^2 ?Is the floor clean\?/)).toBeVisible();
  await shoot(page, 'builder-not-active');

  // What goes wrong. Two things are missing in this one.
  const [name, text] = [ask('Is the hand wash basin clean?'), ask('')];
  name.answers[1]!.name = '';
  const id = await addChecklist(page, 'Kitchen checks', contentOf(['Kitchen', ask('Is the fridge at 5 °C or colder?'), name], ['Entrance', text]), false);
  await page.goto(`/checklists/${id}`);
  await button('Publish changes').click();
  await expect(page.getByText('Not published yet.')).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Answer', exact: true })).toBeFocused();
  await shoot(page, 'builder-publish-refused');

  await change(page, id, contentOf(['Kitchen', ask('Is the fridge at 5 °C or colder?')]), false);
  await page.getByRole('textbox', { name: 'Answer', exact: true }).fill('Dirty');
  await expect(page.getByRole('alert').first()).toContainText('Amara Osei saved other changes');
  await page.getByRole('alert').first().scrollIntoViewIfNeeded();
  await shoot(page, 'builder-changed-twice');
  await button('Keep mine').click();
  await expect(page.getByText('This checklist was changed somewhere else too')).toHaveCount(0);

  await server.stop();
  await page.getByRole('textbox', { name: 'Answer', exact: true }).fill('Not clean');
  await expect(page.getByText('Not saved. No connection.')).toBeVisible();
  await page.evaluate(() => scrollTo(0, 0));
  await shoot(page, 'builder-no-connection');

  if (isPhone(page)) await button('Menu').click();
  await page.getByRole('link', { name: 'Settings', exact: true }).click();
  await page.getByLabel('Last name').fill('Okafor');
  await button('Save changes').click();
  await button('Sign out').click();
  await expect(page.getByText(/^Not saved: your changes to Kitchen checks\./)).toBeVisible();
  await expect(page.getByText(/^Not sent yet: your settings\./)).toBeVisible();
  await button('Stay signed in').scrollIntoViewIfNeeded();
  await shoot(page, 'sign-out-not-saved');
});

phoneTest('pictures of an audit with questions that depend on an answer', async ({ phone, server, browser }) => {
  const page = await phone.open();
  await signIn(page);
  await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
  const [cold, thrown, floor, basin] = [
    ask('Is the fridge at 5 °C or colder?', { defaultComment: 'Read on the display.', links: ['https://example.com/fridge'], help: 'Read the display, not the dial.' }),
    ask('Was the food in it thrown away?'), ask('Is the floor dry?', { emailOnFail: 'manager' }), ask('Is the hand wash basin clean?', { emailOnFail: 'manager' }),
  ];
  const [paperwork, exit, lamp] = [ask('Is all paperwork up to date?'), ask('Is the way out clear?'), ask('Does every lamp work?')];
  thrown.showIf = { questionId: cold.id, is: true, answerId: cold.answers[1]!.id };
  thrown.action = { ...thrown.action, on: true, defaultText: 'Throw away the food in the fridge' };
  for (const one of [paperwork, exit, lamp]) one.defaultAnswer = one.answers[0]!.id;
  await addChecklist(page, 'Kitchen checks', contentOf(['Kitchen', cold, thrown, floor, basin], ['Entrance', paperwork, exit, lamp]));
  await page.goto('/');
  await startAudit(page, 'Kitchen checks');
  await question(page, 1).getByRole('button', { name: 'How to check this' }).click();
  await shoot(page, 'runner-rule-before');
  await answer(page, 1, 1, 'Fail');
  await question(page, 1).getByRole('button', { name: 'Hide help' }).click();
  await question(page, 2).getByRole('button', { name: 'Fail', exact: true }).click();
  await page.getByRole('dialog').getByRole('link', { name: 'Create action' }).click();
  await page.getByRole('button', { name: 'Tom Lindqvist' }).click();
  await page.getByRole('button', { name: 'High' }).click();
  await page.getByLabel('Due date').fill(new Date(Date.now() + 86_400_000).toISOString().slice(0, 10));
  await page.getByRole('button', { name: 'Create action' }).click();
  await question(page, 1).scrollIntoViewIfNeeded();
  await shoot(page, 'runner-rule-after');

  await answer(page, 1, 1, 'Pass');
  await answer(page, 3, 4, 'Fail');
  await question(page, 4).getByLabel('Comment').fill('No soap since Monday.');
  await page.getByRole('button', { name: /^Next: / }).click();
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await expect(page.getByRole('heading', { name: 'This action falls away' })).toBeVisible();
  await page.getByRole('heading', { name: '3 answers are still the usual ones' }).scrollIntoViewIfNeeded();
  await shoot(page, 'review-usual-answers');
  await page.getByRole('heading', { name: 'This action falls away' }).evaluate((heading) => heading.scrollIntoView());
  await shoot(page, 'review-action-falls-away');
  await markFinished(page);
  await expect(page.getByRole('region', { name: 'Report by email' })).toContainText('2 questions failed');
  await shoot(page, 'report-hidden-questions');
  await page.getByRole('heading', { name: 'All answers' }).evaluate((heading) => heading.scrollIntoView());
  await shoot(page, 'report-hidden-questions-answers');

  // The email as a mail program shows it.
  const reader = await browser.newPage({ viewport: page.viewportSize()! });
  await expect.poll(() => mailFiles(server.folder).length).toBe(1);
  await reader.setContent(mailFiles(server.folder)[0]!.html);
  await reader.screenshot({ path: `e2e/shots/email-question-failed-${test.info().project.name}.png` });
  await reader.close();
});

phoneTest('pictures of priorities', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await page.goto('/rules');
  await expect(page.getByRole('row', { name: /^Medium/ })).toBeVisible();
  await shoot(page, 'priorities');
  await button('Add priority').click();
  await expect(page.getByRole('heading', { name: 'New priority' })).toBeFocused();
  await shoot(page, 'priorities-form');
  await button('Save').click();
  await expect(page.getByRole('combobox', { name: 'Checklist', exact: true })).toBeFocused();
  await shoot(page, 'priorities-error');
  await page.getByRole('combobox', { name: 'Checklist', exact: true }).selectOption('Opening checks');
  await page.getByRole('textbox', { name: 'Priority', exact: true }).fill('Before the doors open to guests');
  await page.getByRole('textbox', { name: 'Due in days', exact: true }).fill('0');
  await button('Amber').click();
  await page.getByLabel('Default priority').check();
  await button('Save').click();
  await expect(page.getByText('Before the doors open to guests saved.')).toBeVisible();
  await shoot(page, 'priorities-long-names');
  await page.getByRole('row', { name: /^Before the doors/ }).getByRole('button').click();
  await button('Archive this priority').click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await shoot(page, 'priorities-archive');
});

phoneTest('pictures of the weekly email and its switch', async ({ server, phone, browser }) => {
  phoneTest.slow();
  let page = await phone.open();
  await signIn(page);
  await page.goto('/rules/reminders');
  const box = page.getByRole('checkbox', { name: /^Weekly email/ });
  await expect(box).not.toBeChecked();
  await shoot(page, 'rules-reminders');
  await box.click();
  await expect(box).toBeChecked();
  await shoot(page, 'rules-reminders-on');
  const tom = 'tom@fixers.example';
  await addFixer(page, 'Tom Lindqvist', tom);
  await giveActions(page, [
    { question: 'Fridge 2 at or below 5 °C', text: 'Get the fridge back to 5 °C or below.', to: tom, due: 0, priority: 'high' },
    { question: 'Back door locks', text: 'Put a new lock on the back door.', to: tom, due: 20, priority: 'low' },
  ]);
  await phone.close();
  await server.stop();
  const monday = new Date();
  monday.setUTCDate(monday.getUTCDate() + 7 - ((monday.getUTCDay() + 6) % 7));
  // Eight in London is seven in UTC in summer.
  const summer = new Intl.DateTimeFormat('en-GB', { timeZone: 'Europe/London', timeZoneName: 'longOffset' }).format(monday).endsWith('+01:00');
  monday.setUTCHours(summer ? 7 : 8, 0, 5, 0);
  server.now = monday;
  await server.start();
  await expect.poll(() => mailsTo(server.folder, tom).map(subjectOf)).toContainEqual(expect.stringMatching(/^Reminder: 2/));
  page = await browser.newPage({ viewport: { width: isPhone(page) ? 390 : 1280, height: 800 } });
  await page.setContent(mailsTo(server.folder, tom).find((mail) => subjectOf(mail).startsWith('Reminder: 2'))!.html);
  await page.screenshot({ path: `e2e/shots/email-weekly-${phoneTest.info().project.name}.png`, fullPage: true });
  await page.close();
});

phoneTest('pictures of all actions in a table', async ({ server, phone, browser }) => {
  phoneTest.setTimeout(90_000);
  const page = await phone.open();
  phoneTest.skip(isPhone(page), 'The phone has a list of its own.');
  await signIn(page);
  await page.goto('/actions');
  await expect(page.getByText('0 actions', { exact: true })).toBeVisible();
  await shoot(page, 'web-actions-none');
  const [tom, cold] = ['tom@fixers.example', 'maintenance.coordination.department@wolfeschlegelsteinhausenbergerdorff.example'];
  const site = 'Llanfairpwllgwyngyll Harbour Street Central Kitchen and Conference Rooms';
  await put(page, `/api/sites/${newId()}`, { name: site, code: 'LHS', address: '1 Station Road' });
  await addFixer(page, 'Tom Lindqvist', tom, true);
  await addFixer(page, 'Wolfeschlegelsteinhausenbergerdorff Refrigeration and Air Conditioning Services', cold, true);
  const photo = await fridge(page, '8.4 °C', 800, 600);
  const [fridgeId, sinkId, doorId] = await giveActions(page, [
    { question: 'Fridge 2 at or below 5 °C', text: 'Get the fridge back to 5 °C or below.', to: tom, due: -3, priority: 'high', photo },
    { question: 'Hand wash sinks have soap', text: 'Fill the soap at both sinks.', due: -1 },
    { question: 'Back door locks', text: 'Put a new lock on the back door.', to: tom, due: 2, priority: 'low', photo },
    { question: 'Extractor filters are clean', text: 'Clean the filters.', due: 0 },
  ]);
  const [exitId] = await giveActions(page, [{ question: 'Is the emergency exit beside the walk-in refrigerator free of boxes, trolleys, cleaning materials and anything else that somebody could fall over?', text: 'Clear the way to the exit and keep it clear.', to: cold, due: 5, priority: 'high', photo }], site);
  await page.goto('/actions');
  await expect(page.getByText('5 actions', { exact: true })).toBeVisible();
  await shoot(page, 'web-actions');
  await page.goto(`/actions?open=${sinkId}`);
  await expect(page.getByRole('heading', { name: 'Hand wash sinks have soap' })).toBeVisible();
  await shoot(page, 'web-actions-open');
  await page.goto(`/actions?open=${fridgeId}`);
  await expect(page.getByRole('img', { name: /Photo of the problem/ })).toBeVisible();
  await shoot(page, 'web-actions-panel');
  await page.goto(`/actions?open=${doorId}&search=zebra`);
  await expect(page.getByText('No actions match.')).toBeVisible();
  await shoot(page, 'web-actions-no-hits');

  // The panel for a fix that waits, and for more time that somebody asked for.
  const other = await browser.newContext({ baseURL: server.url, locale: 'en-GB' });
  const reader = await other.newPage();
  const mailOf = (address: string, subject: string) => mailsTo(server.folder, address).findLast((mail) => subjectOf(mail).startsWith(subject));
  const linkOf = async (address: string, subject: string) => {
    await expect.poll(() => mailOf(address, subject)).toBeTruthy();
    return linkIn(mailOf(address, subject)!);
  };
  await reader.goto(await linkOf(tom, 'Action for you: Back door'));
  await reader.getByRole('button', { name: 'Fixed', exact: true }).click();
  await reader.getByLabel('Comments').fill('The new lock is on, and the manager has both keys.');
  await reader.locator('input[type=file]').setInputFiles({ name: 'Lock.jpg', mimeType: 'image/jpeg', buffer: photo });
  await reader.getByRole('button', { name: 'Send for approval' }).click();
  await expect(reader.getByRole('heading', { name: 'Status: Waiting for approval' })).toBeVisible();
  await reader.goto(await linkOf(cold, 'Action for you'));
  await reader.getByRole('button', { name: 'Ask for more time' }).click();
  await reader.getByLabel('New due date').fill(dayFromNow(9));
  await reader.getByLabel('Why').fill('The boxes are too heavy for one person. Somebody comes to help next week.');
  await reader.getByRole('button', { name: 'Send request' }).click();
  await expect(reader.getByText('You asked for more time')).toBeVisible();
  await other.close();
  await page.goto(`/actions?open=${doorId}`);
  await expect(page.getByRole('button', { name: 'Approve' })).toBeVisible();
  await expect(page.getByRole('img', { name: /Photo of the fix/ })).toBeVisible();
  await shoot(page, 'web-actions-waiting');
  await page.goto('/actions?show=waiting');
  await expect(page.getByText('1 action', { exact: true })).toBeVisible();
  await shoot(page, 'web-actions-waiting-tab');
  await page.goto(`/actions?open=${exitId}`);
  await expect(page.getByRole('button', { name: 'Another date' })).toBeVisible();
  await expect(page.getByRole('img', { name: /Photo of the problem/ })).toBeVisible();
  await shoot(page, 'web-actions-more-time');

  // A list of many, some of them chosen, and the reminder about them.
  await giveActions(page, Array.from({ length: 27 }, (_, i) => ({ question: `Cold room ${i + 1} at or below 5 °C`, text: 'Set it back, wait an hour and read the display again.', to: cold, due: 3 + (i % 9), priority: (['high', 'medium', 'low'] as const)[i % 3]! })), site);
  await page.goto('/actions');
  await expect(page.getByText('32 actions', { exact: true })).toBeVisible();
  await shoot(page, 'web-actions-many');
  await fix(page, sinkId!, 'Soap is at both sinks.', photo);
  const dialog = page.getByRole('dialog');
  const asked = page.getByRole('button', { name: 'Send reminder' });
  for (const name of ['Fridge 2 at or below 5 °C', 'Hand wash sinks have soap', 'Extractor filters are clean', 'Cold room 1 at or below 5 °C', 'Cold room 2 at or below 5 °C']) {
    await page.getByRole('checkbox', { name: `Select ${name}`, exact: true }).check();
  }
  await shoot(page, 'web-actions-chosen');
  await asked.click();
  await expect(dialog.getByText('Left out:')).toBeVisible();
  await shoot(page, 'web-actions-remind');
  await dialog.getByRole('button', { name: 'Send to 3 people' }).click();
  await expect(dialog.getByRole('heading', { name: 'Reminder on its way' })).toBeVisible();
  await shoot(page, 'web-actions-reminded');
  await dialog.getByRole('button', { name: 'Close' }).click();
  await page.getByRole('checkbox', { name: 'Select every open action' }).check();
  await asked.click();
  await expect(dialog.getByRole('checkbox', { name: /with a reminder today/ })).toBeVisible();
  await dialog.getByRole('checkbox', { name: /with a reminder today/ }).check();
  await shoot(page, 'web-actions-remind-again');
  await dialog.getByRole('button', { name: /^Send to/ }).click();
  await expect(dialog.getByRole('heading', { name: 'Reminder on its way' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Close' }).click();
  for (const [address, subject, name, width] of [
    [tom, 'Reminder: Fridge', 'reminder', 640],
    [cold, 'Reminder: 28', 'reminder-many', 640],
    [cold, 'Reminder: 28', 'reminder-many-narrow', 390],
  ] as const) {
    await expect.poll(() => mailOf(address, subject)).toBeTruthy();
    const paper = await browser.newPage({ viewport: { width, height: 800 } });
    await paper.setContent(mailOf(address, subject)!.html);
    await paper.screenshot({ path: `e2e/shots/email-action-${name}-${phoneTest.info().project.name}.png`, fullPage: true });
    await paper.close();
  }

  await page.getByRole('button', { name: 'Export' }).click();
  await expect(dialog.getByRole('button', { name: 'Excel file' })).toBeVisible();
  await shoot(page, 'web-actions-export');
});

phoneTest('pictures of actions', async ({ server, phone, browser }) => {
  phoneTest.setTimeout(90_000);
  const { name: project, use } = phoneTest.info().project;
  const page = await phone.open();
  await signIn(page);
  await page.goto('/actions');
  await expect(page.getByText('Nothing here right now.')).toBeVisible();
  await shoot(page, 'actions-none');

  const long = { site: 'Llanfairpwllgwyngyll Harbour Street Central Kitchen and Conference Rooms', question: 'Is the emergency exit beside the walk-in refrigerator free of boxes, trolleys, cleaning materials and anything else that somebody could fall over?', name: 'Wolfeschlegelsteinhausenbergerdorff Refrigeration and Air Conditioning Services', email: 'maintenance.coordination.department@wolfeschlegelsteinhausenbergerdorff.example' };
  const tom = 'tom@fixers.example';
  await put(page, `/api/sites/${newId()}`, { name: long.site, code: 'LHS', address: '1 Station Road' });
  await addFixer(page, 'Tom Lindqvist', tom, true);
  await addFixer(page, long.name, long.email, true);
  const photo = await fridge(page, '8.4 °C', 800, 600);
  const [fridgeId, sinkId, doorId, filterId] = await giveActions(page, [
    { question: 'Fridge 2 at or below 5 °C', text: 'Get the fridge back to 5 °C or below.', to: tom, due: -3, priority: 'high', photo },
    { question: 'Hand wash sinks have soap', text: 'Fill the soap at both sinks.', due: -1 },
    { question: 'Back door locks', text: 'Put a new lock on the back door.', to: tom, due: 2, priority: 'low', photo },
    { question: 'Extractor filters are clean', text: 'Clean the filters.', due: 0 },
  ]);
  const [longId] = await giveActions(page, [{ question: long.question, text: 'Clear the way to the exit and keep it clear. Put a sign on the door that says so in every language that the team speaks.', to: long.email, due: 5, priority: 'high', photo }], long.site);

  const other = await browser.newContext({ baseURL: server.url, locale: 'en-GB', viewport: use.viewport ?? null, isMobile: use.isMobile ?? false, hasTouch: use.hasTouch ?? false });
  const reader = await other.newPage();
  const down = (page: Page, name: string) => page.getByText(name).first().evaluate((element) => element.scrollIntoView({ block: 'start' }));
  const emailOf = async (address: string, subject: string) => {
    const find = () => mailsTo(server.folder, address).findLast((mail) => subjectOf(mail).startsWith(subject));
    await expect.poll(find).toBeTruthy();
    return find()!;
  };
  const pictureOf = async (address: string, subject: string, name: string) => {
    const paper = await other.newPage();
    await paper.setContent(`<meta name="viewport" content="width=device-width">${(await emailOf(address, subject)).html}`);
    await paper.screenshot({ path: `e2e/shots/email-action-${name}-${project}.png`, fullPage: true });
    await paper.close();
  };
  await pictureOf(tom, 'Action for you: Fridge', 'given');
  await pictureOf(long.email, 'Action for you', 'given-long');

  // The page by link, from the first look to a fix that waits.
  await reader.goto(linkIn(await emailOf(tom, 'Action for you: Fridge')));
  await expect(reader.getByRole('img', { name: /Photo of the problem/ })).toBeVisible();
  await shoot(reader, 'fix-link');
  await reader.getByRole('button', { name: 'Ask for more time' }).click();
  await down(reader, 'Ask for more time');
  await shoot(reader, 'fix-link-more-time');
  await reader.getByLabel('New due date').fill(dayFromNow(9));
  await reader.getByLabel('Why').fill('The part has to be ordered.');
  await reader.getByRole('button', { name: 'Send request' }).click();
  await expect(reader.getByText('You asked for more time')).toBeVisible();
  await pictureOf(ownerEmail, 'More time asked for: Fridge', 'asks-time');
  await reader.getByRole('button', { name: 'Fixed', exact: true }).click();
  await reader.getByLabel('Comments').fill('Set back to 4 °C and changed the door seal.');
  await reader.locator('input[type=file]').setInputFiles({ name: 'Fixed.jpg', mimeType: 'image/jpeg', buffer: await fridge(page, '4.2 °C', 800, 600) });
  await expect(reader.getByRole('img', { name: 'New photo 1', exact: true })).toBeVisible();
  await down(reader, 'Comments');
  await shoot(reader, 'fix-link-form');

  // More time, asked and answered.
  await page.goto('/actions?show=open');
  await expect(page.getByText(/Asks for more time/)).toBeVisible();
  await shoot(page, 'actions-open');
  await page.goto(`/actions/${fridgeId}`);
  await expect(page.getByRole('button', { name: 'Another date' })).toBeVisible();
  await expect(page.getByRole('img', { name: /Photo of the problem/ })).toBeVisible();
  await shoot(page, 'action-asks-more-time');
  await page.getByRole('button', { name: 'Another date' }).click();
  await shoot(page, 'action-another-date');
  await page.getByRole('dialog').getByLabel('New due date').fill(dayFromNow(4));
  await page.getByRole('dialog').getByRole('button', { name: 'Give this date' }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await down(page, 'History');
  await shoot(page, 'action-more-time-answered');
  await pictureOf(tom, 'New due date', 'more-time');
  await reader.reload();
  await expect(reader.getByRole('region', { name: 'Last answer' })).toBeVisible();
  await shoot(reader, 'fix-link-more-time-answered');
  await reader.getByRole('button', { name: 'Send for approval' }).click();
  await expect(reader.getByRole('heading', { name: 'Status: Waiting for approval' })).toBeVisible();
  await shoot(reader, 'fix-link-sent');
  await pictureOf(ownerEmail, 'Waiting for approval: Fridge', 'waiting');

  await page.goto('/actions?show=waiting');
  await expect(page.getByText('Fridge 2 at or below 5 °C')).toBeVisible();
  await shoot(page, 'actions-waiting');
  await page.goto(`/actions/${fridgeId}`);
  await expect(page.getByRole('button', { name: 'Approve' })).toBeVisible();
  await expect(page.getByRole('img', { name: /Photo of the fix/ })).toBeVisible();
  await shoot(page, 'action-waiting');
  await down(page, 'History');
  await shoot(page, 'action-waiting-history');
  await page.getByRole('button', { name: 'Send back' }).click();
  await page.getByRole('dialog').getByLabel('What still needs doing').fill('The display still shows 8 °C at noon.');
  await shoot(page, 'action-send-back');
  await page.getByRole('dialog').getByRole('button', { name: 'Send back' }).click();
  await expect(page.getByText(/^In progress, with Tom/)).toBeVisible();
  await shoot(page, 'action-sent-back');
  await pictureOf(tom, 'Not done yet', 'sent-back');
  await reader.reload();
  await expect(reader.getByRole('region', { name: 'Last answer' })).toContainText('8 °C at noon');
  await down(reader, 'Get the fridge back');
  await shoot(reader, 'fix-link-sent-back');

  // One that is the person's own, and one that somebody else gets now.
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Overdue actions' })).toBeVisible();
  await shoot(page, 'today-overdue');
  await page.goto('/actions?show=overdue');
  await expect(page.getByRole('link', { name: /Hand wash sinks/ })).toBeVisible();
  await shoot(page, 'actions-overdue');
  await page.goto(`/actions/${sinkId}`);
  await expect(page.getByLabel('Comments')).toBeVisible();
  await shoot(page, 'action-own');
  await page.getByRole('button', { name: 'Fixed', exact: true }).click();
  await page.getByLabel('Comments').fill('Soap is at both sinks.');
  await page.locator('main input[type=file]').setInputFiles({ name: 'Soap.jpg', mimeType: 'image/jpeg', buffer: photo });
  await expect(page.getByRole('img', { name: 'New photo 1', exact: true })).toBeVisible();
  await down(page, 'Comments');
  await shoot(page, 'action-own-form');
  await page.getByRole('button', { name: 'Close action' }).click();
  await expect(page.getByRole('heading', { name: 'Status: Closed' })).toBeVisible();
  await shoot(page, 'action-own-closed');
  await page.goto('/actions?show=done');
  await expect(page.getByRole('link', { name: /Hand wash sinks/ })).toBeVisible();
  await shoot(page, 'actions-done');

  await page.goto(`/actions/${longId}`);
  await expect(page.getByText(long.question)).toBeVisible();
  await expect(page.getByRole('img', { name: /Photo of the problem/ })).toBeVisible();
  await shoot(page, 'action-long-names');
  await down(page, 'Give it to somebody else');
  await shoot(page, 'action-long-names-end');
  await page.getByRole('button', { name: 'Change date' }).click();
  await page.getByRole('dialog').getByLabel('New due date').fill(dayFromNow(5));
  await shoot(page, 'action-change-date');
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await page.getByRole('button', { name: 'Give it to somebody else' }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await shoot(page, 'action-new-fixer');
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
  await page.getByRole('button', { name: 'Send reminder' }).click();
  await expect(page.getByRole('dialog').getByText('1 person gets an email about 1 action.')).toBeVisible();
  await shoot(page, 'action-remind');
  await page.getByRole('dialog').getByRole('button', { name: 'Send to 1 person' }).click();
  await expect(page.getByRole('dialog').getByRole('heading', { name: 'Reminder on its way' })).toBeVisible();
  await shoot(page, 'action-reminded');
  await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
  await expect(page.getByText(/^Last reminder /)).toBeVisible();
  await shoot(page, 'action-last-reminder');
  await reader.goto(linkIn(await emailOf(long.email, 'Action for you')));
  await expect(reader.getByText(long.question)).toBeVisible();
  await shoot(reader, 'fix-link-long-names');
  await reader.getByRole('button', { name: 'In progress' }).click();
  await reader.getByLabel('Comments').fill('Half of the boxes are gone.');
  await step(page, longId!, { step: 'comment', text: 'The boxes belong in the cellar.' });
  await reader.getByRole('button', { name: 'Save progress' }).click();
  await expect(reader.getByText(/^Somebody changed this action/)).toBeVisible();
  await shoot(reader, 'fix-link-changed');
  await reader.getByRole('button', { name: 'Ask for more time' }).click();
  await reader.getByLabel('New due date').fill(dayFromNow(9));
  await reader.getByLabel('Why').fill('The boxes are too heavy for one person. Somebody comes to help next week, and the sign has to be printed first.');
  await reader.getByRole('button', { name: 'Send request' }).click();
  await expect(reader.getByText('You asked for more time')).toBeVisible();
  await pictureOf(ownerEmail, 'More time asked for: Is the emergency', 'asks-time-long');
  await reader.getByRole('button', { name: 'Fixed', exact: true }).click();
  await reader.getByLabel('Comments').fill('Everything is in the cellar now, and the sign is on the door.');
  await reader.locator('input[type=file]').setInputFiles({ name: 'Exit.jpg', mimeType: 'image/jpeg', buffer: photo });
  await reader.getByRole('button', { name: 'Send for approval' }).click();
  await expect(reader.getByRole('heading', { name: 'Status: Waiting for approval' })).toBeVisible();
  await pictureOf(ownerEmail, 'Waiting for approval: Is the emergency', 'waiting-long');

  // The report page with what was fixed since, one of them not approved yet.
  await expect.poll(async () => (await actionOf(page, sinkId!)).status, { message: 'the fix from the phone' }).toBe('closed');
  await fix(page, filterId!, 'The filters are clean.', photo);
  await step(page, filterId!, { step: 'open_again', text: 'One of them still drips.' });
  for (const [id, name] of [[sinkId, 'report-fixed'], [longId, 'report-fixed-long-names']] as const) {
    await page.goto(`/audits/${(await actionOf(page, id!)).auditId}/report`);
    await expect(page.getByText(/fixed after this audit was signed/)).toBeVisible();
    await expect(page.getByRole('img', { name: 'Photo of the fix' })).toBeVisible();
    await shoot(page, name);
    await page.getByRole('img', { name: 'Photo of the fix' }).evaluate((photo) => photo.scrollIntoView({ block: 'center' }));
    await shoot(page, `${name}-photo`);
  }
  await reader.goto(`${server.url}/fix#not-a-link`);
  await expect(reader.getByText('This link cannot be opened')).toBeVisible();
  await shoot(reader, 'fix-link-wrong');

  // A fix that did not fit any more when the signal came back.
  if (isPhone(page)) {
    await installed(page);
    await page.goto(`/actions/${doorId}`);
    await page.getByRole('button', { name: 'Write about the fix' }).click();
    await page.context().setOffline(true);
    await page.getByLabel('Comments').fill('New lock is on.');
    await page.getByRole('button', { name: 'In progress', exact: true }).click();
    await page.getByRole('button', { name: 'Save progress' }).click();
    await expect(page.getByRole('heading', { name: 'Status: In progress' })).toBeVisible();
    await shoot(page, 'action-offline-saved');
    await page.goto('/actions?show=open');
    await shoot(page, 'actions-offline');
    const elsewhere = await other.newPage();
    await elsewhere.goto('/');
    await signIn(elsewhere);
    await step(elsewhere, doorId!, { step: 'start', text: 'Already on it.' });
    await page.context().setOffline(false);
    await page.goto(`/actions/${doorId}`);
    await expect(page.getByRole('region', { name: 'Could not be sent' })).toBeVisible();
    await shoot(page, 'action-not-sent');
  }
  await other.close();
});

const longSite = 'Harbour Street Restaurant and Takeaway, Upper Floor and Terrace by the Old Lighthouse';
const longChecklist = 'Food safety and hygiene in kitchens, cold stores and delivery areas of the whole company';

phoneTest.describe('the schedule', () => {
  phoneTest.use({ now: new Date('2027-01-18T09:00:00Z') });

  phoneTest('pictures of the form of a schedule', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    await page.goto('/schedule/all');
    await expect(page.getByText('No schedules yet.')).toBeVisible();
    await shoot(page, 'schedules-none');
    // Each part of the form, and what it comes to in words.
    const parts = async (name: string, ...names: string[]) => {
      for (const part of names) {
        await section(page, part).evaluate((part) => part.scrollIntoView({ block: 'start' }));
        await shoot(page, `schedule-${name}-${part.toLowerCase().replaceAll(' ', '-')}`);
      }
    };
    await page.goto('/schedule/new');
    await expect(section(page, 'Summary')).toBeVisible();
    await parts('empty', 'Details', 'Where', 'When', 'Settings', 'Summary');
    await page.getByRole('button', { name: 'Create schedule' }).click();
    await expect(section(page, 'Details')).toContainText('Type a title.');
    await parts('wrong', 'Details', 'Where', 'When', 'Summary');

    await fillForm(page, { title: 'Weekly food check', sites: ['Harbour Street', 'Mill Road'], people: ['Amara Osei', 'Tom Lindqvist'] });
    await page.getByLabel('Description').fill('Ask for the key of the cold store first.');
    await page.getByLabel('Start time').fill('08:00');
    await page.getByLabel('Finish by').fill('15:00');
    await parts('weekly', 'Details', 'Where', 'Who', 'When', 'Summary');
    for (const [often, name] of [['Daily', 'daily'], ['Quarterly', 'quarterly'], ['Yearly', 'yearly']] as const) {
      await pick(page, 'How often', often).click();
      await parts(name, 'When', 'Summary');
    }
    await pick(page, 'How often', 'Monthly').click();
    await page.getByLabel('Which day').selectOption('weekday');
    await page.getByLabel('Ends').selectOption('count');
    await page.getByLabel('Number of times').fill('6');
    await parts('monthly', 'When', 'Summary');
    await pick(page, 'How often', 'Custom').click();
    await page.getByLabel('Ends').selectOption('date');
    await page.getByLabel('Last date').fill('2027-06-30');
    await parts('custom', 'When', 'Summary');
    await pick(page, 'How often', 'Weekly').click();
    await pick(page, 'On these days', 'Tuesday').click();
    await pick(page, 'On these days', 'Friday').click();
    await page.getByLabel('Last date').fill('2027-01-20');
    await page.getByRole('button', { name: 'Create schedule' }).click();
    await parts('no-day', 'When', 'Summary');
    await page.getByLabel('Ends').selectOption('never');
    await pick(page, 'On these days', 'Friday').click();
    await pick(page, 'On these days', 'Tuesday').click();
    for (const name of ['Email before it is due', 'Notify someone else', 'Allow early start']) await page.getByRole('checkbox', { name }).click();
    await page.getByLabel('Their email').fill('office@northside.example');
    await page.getByLabel('Hours', { exact: true }).fill('4');
    await parts('settings', 'Settings', 'Summary');
    await page.getByRole('button', { name: 'Create schedule' }).click();
    await expect(page.getByText('Weekly food check is planned.')).toBeVisible();
    await shoot(page, 'schedules');

    // The same checklist at the same site, with names that are as long as they get.
    await put(page, `/api/sites/${newId()}`, { name: longSite, code: 'HSR', address: '14 Harbour Street' });
    await addChecklist(page, longChecklist, contentOf(['Kitchen', ask('Is it clean?')]));
    await fillForm(page, { title: 'Food safety and hygiene for every kitchen by the harbour, before the inspection of the council', sites: ['Harbour Street', 'Mill Road', longSite] });
    await expect(section(page, 'Summary')).toContainText('already has Weekly food check');
    await parts('clash', 'Where', 'Summary');
    await page.getByLabel('Checklist').selectOption({ label: longChecklist });
    await parts('long-names', 'What', 'Where', 'Summary');
    await page.getByRole('button', { name: 'Create schedule' }).click();
    await expect(page.getByText(/is planned\.$/)).toBeVisible();
    await shoot(page, 'schedules-long-names');

    await page.getByRole('link', { name: 'Weekly food check' }).click();
    await expect(section(page, 'From which day')).toBeVisible();
    await parts('change', 'Details', 'From which day', 'Summary');
    await page.getByRole('button', { name: 'Stop this schedule' }).click();
    await shoot(page, 'schedule-stop');
    await page.getByRole('button', { name: 'Stop schedule' }).click();
    await expect(page.getByText('Weekly food check stops.')).toBeVisible();
    await page.getByLabel('Which schedules').selectOption('stopped');
    await page.getByRole('link', { name: 'Weekly food check' }).click();
    await expect(page.getByText(/^Stopped: /)).toBeVisible();
    await shoot(page, 'schedule-stopped');
  });

  phoneTest('pictures of an import of schedules', async ({ phone }) => {
    const page = await phone.open();
    await signIn(page);
    await put(page, `/api/sites/${newId()}`, { name: longSite, code: 'HSR', address: '14 Harbour Street' });
    await addSchedule(page, '2027-01-18', { title: 'Daily check', sites: ['Harbour Street', 'Mill Road'] });
    await page.goto('/schedule/all');
    await expect(page.getByText('1 schedule', { exact: true })).toBeVisible();
    await shoot(page, 'schedule-list-import');
    await page.getByRole('button', { name: 'Import', exact: true }).click();
    await shoot(page, 'schedule-import');
    const rows = [
      'Title;Checklist;Sites;People;How often;Weekdays;Day of the month;Start date;Last date;Finish by;Email before it is due;Notify someone else;Lock after the due date;Area',
      'Friday round;Food safety;HS;Amara Osei;weekly;Friday;;2027-01-18;;15:00;;;;North',
      'Morning round of the kitchens and the stores behind them;Food safety;"HS; MR";"Amara Osei; tom@northside.example; Priya Nair";daily;;;2027-01-19;2027-06-30;11:30;24 hours;area@northside.example;yes;',
      `Closing;Opening checks;"HS; MR; SK; ${longSite}";Tom Lindqvist;monthly;;last Friday;2027-01-18;;22:00;;;;`,
      'Fire doors;Fire doors;MR;Amara Osei;every 2 weeks;Mon to Fri;;01/02/2027;;25:00;;;;',
      ';Food safety;Mill Road, Harbour Street;Sam;weekly;;;2027-01-18;;12:00;soon;;;',
    ];
    await page.getByLabel('Choose the file with the schedules').setInputFiles({ name: 'Schedules.csv', mimeType: 'text/csv', buffer: Buffer.from(rows.join('\r\n')) });
    await expect(page.getByRole('heading', { name: 'What this file does' })).toBeFocused();
    await expectNoSidewaysScroll(page);
    await shoot(page, 'schedule-import-preview');
    for (const [name, shot] of [['To correct', 'wrong'], ['New, with an audit that is planned twice', 'clashes'], ['New', 'new']] as const) {
      await page.getByRole('heading', { name, exact: true }).evaluate((title) => title.scrollIntoView());
      await shoot(page, `schedule-import-${shot}`);
    }
    await page.getByRole('button', { name: 'Add 3 schedules' }).click();
    await expect(page.getByText('3 schedules added.', { exact: true })).toBeVisible();
    await shoot(page, 'schedule-import-done');
  });

  phoneTest('pictures of planned audits', async ({ server, phone, other }) => {
    phoneTest.slow();
    server.addPerson('ben@northside.example');
    server.now = phone.now = new Date('2027-01-16T07:00:00Z');
    await server.stop();
    await server.start();
    let page = await phone.open();
    await signIn(page);
    await installed(page);
    await addSchedule(page, '2027-01-19', { title: 'Fire safety round', checklist: 'Fire safety', sites: ['Mill Road'] });
    await planned(page, 12);
    await page.goto('/');
    await expect(page.getByText('Nothing is due today.')).toBeVisible();
    await shoot(page, 'today-planned-none');

    const both = (await get<Bootstrap>(page, '/api/bootstrap')).people.filter(({ name }) => ['Amara Osei', 'Ben Hale'].includes(name)).map(({ id }) => id);
    await addSchedule(page, '2027-01-16', { title: 'Opening of the shop', checklist: 'Opening checks' });
    await addSchedule(page, '2027-01-18', { title: 'Closing of the shop', checklist: 'Opening checks', sites: ['Mill Road'], startTime: '16:00', finishBy: '18:00', early: true, earlyHours: 1 });
    await addSchedule(page, '2027-01-18', { title: 'Before the first train', checklist: 'Fire safety', sites: ['Station Kiosk'], finishBy: '08:00', locks: true });
    await addSchedule(page, '2027-01-18', { title: 'Weekly food check', sites: ['Station Kiosk'], peopleIds: both, startTime: '08:00', finishBy: '15:00' });
    await addSchedule(page, '2027-01-18', { title: 'Cold store', description: 'Ask for the key of the cold store first.\nThe thermometer is in the drawer by the door.', startTime: '08:00', finishBy: '12:00', locks: true });
    await put(page, `/api/sites/${newId()}`, { name: longSite, code: 'HSR', address: '14 Harbour Street' });
    await addChecklist(page, longChecklist, contentOf(['Kitchen', ask('Is it clean?')]));
    await addSchedule(page, '2027-01-18', { title: 'Food safety and hygiene for every kitchen by the harbour, before the inspection of the council', checklist: longChecklist, sites: [longSite], finishBy: '16:00' });
    await phone.close();

    await server.stop();
    server.now = phone.now = other.now = new Date('2027-01-18T09:00:00Z');
    await server.start();
    page = await phone.open();
    const theirs = await other.open();
    await signIn(theirs, 'ben@northside.example');
    await installed(theirs);
    const open = async (page: Page, name: RegExp) => {
      await page.goto('/');
      await page.getByRole('link', { name }).first().click();
      await expect(page.getByRole('heading', { level: 1, name: 'Start audit' })).toBeVisible();
    };
    // Both start the same one, and the other person is first.
    await expect(page.getByText(/Station Kiosk, due by 15:00/)).toBeVisible();
    await server.stop();
    await open(page, /due by 15:00/);
    await page.getByRole('button', { name: 'Start audit' }).click();
    await answer(page, 1, 2, 'Pass');
    const audit = idOf(page);
    await phone.close();
    await server.start();
    await open(theirs, /due by 15:00/);
    await theirs.getByRole('button', { name: 'Start audit' }).click();
    await expect.poll(() => kept(theirs, 'outbox')).toEqual([0]);
    page = await phone.open(`/audits/${audit}`);
    await expect(page.getByRole('note', { name: 'About this audit' })).toBeVisible();
    await shoot(page, 'audit-not-counted');
    await signal(theirs);
    await theirs.goto('/');
    await theirs.reload();
    await theirs.getByRole('link', { name: /Food safety/ }).first().click();
    await expect(theirs.getByRole('note', { name: 'About this audit' })).toBeVisible();
    await shoot(theirs, 'audit-also-started');

    await open(page, /Harbour Street, due by 17:00/);
    await expect(page.getByRole('button', { name: 'Start audit' })).toBeEnabled();
    await page.getByRole('button', { name: 'Start audit' }).click();
    await answer(page, 1, 5, 'Pass');
    await page.goto('/');
    await expect(page.getByText('5 of 12 answered')).toBeVisible();
    const down = () => page.locator('main').evaluate((main) => main.scrollTo(0, main.scrollHeight));
    await expect(page.getByText('2 late, 4 due today')).toBeVisible();
    await shoot(page, 'today-planned');
    await down();
    await shoot(page, 'today-planned-end');
    for (const [name, row, says] of [
      ['late', /Sat 16 January/, 'Start audit'],
      ['open', /due by 12:00/, 'Start audit'],
      ['early', /due by 18:00/, 'Not open yet'],
      ['locked', /due by 08:00/, 'Cannot be started'],
      ['taken', /Started by Ben Hale/, ''],
      ['long-names', /Food safety and hygiene/, 'Start audit'],
    ] as const) {
      await open(page, row);
      await expect(says ? page.getByRole('button', { name: says }) : page.getByText('Ben Hale started this one first.')).toBeVisible();
      await shoot(page, `planned-${name}`);
    }
    await page.goto('/start/01980000-0000-7000-8000-00000000dead');
    await expect(page.getByText('This audit is no longer planned')).toBeVisible();
    await shoot(page, 'planned-gone');

    await server.stop();
    await page.goto('/');
    await expect(page.getByText(/^Offline/)).toBeVisible();
    await shoot(page, 'today-planned-offline');
    await open(page, /due by 12:00/);
    await shoot(page, 'planned-open-offline');
  });

  phoneTest('pictures of the week', async ({ server, phone }) => {
    phoneTest.slow();
    server.addPerson('ben@northside.example');
    server.now = phone.now = new Date('2027-01-14T07:00:00Z');
    await server.stop();
    await server.start();
    let page = await phone.open();
    await signIn(page);
    await page.goto('/schedule');
    await expect(page.getByText('Nothing is planned in this week.')).toBeVisible();
    await shoot(page, 'week-empty');

    await addChecklist(page, 'Short round', contentOf(['Kitchen', ask('Is it clean?')]));
    const { people } = await get<Bootstrap>(page, '/api/bootstrap');
    const both = people.filter(({ name }) => ['Amara Osei', 'Tom Lindqvist'].includes(name)).map(({ id }) => id);
    await addSchedule(page, '2027-01-14', { title: 'Morning round', checklist: 'Short round', sites: ['Harbour Street', 'Mill Road'], peopleIds: both, finishBy: '12:00' });
    await addSchedule(page, '2027-01-14', { title: 'Evening round', checklist: 'Short round', startTime: '16:00', finishBy: '20:00', early: true, earlyHours: 1 });
    await addSchedule(page, '2027-01-14', { title: 'Before the first train', checklist: 'Fire safety', sites: ['Station Kiosk'], finishBy: '08:00', locks: true });
    await expect.poll(async () => (await weekOf(page, '2027-01-18')).length).toBe(28);
    await phone.close();

    await server.stop();
    server.now = phone.now = new Date('2027-01-20T13:00:00Z');
    await server.start();
    page = await phone.open();
    const all = [...(await weekOf(page, '2027-01-11')), ...(await weekOf(page, '2027-01-18'))];
    const at = (day: string, site: string, by: string) => all.find((one) => one.day === `2027-01-${day}` && one.site === site && one.finishBy === by)!;
    const skip = (day: string, site: string, reason: string) => put(page, `/api/occurrences/${at(day, site, '12:00').id}/skipped`, { skipped: true, reason, rev: 1 });
    for (const day of ['14', '16', '18', '19']) await doPlanned(page, at(day, 'Harbour Street', '12:00'), 'Short round', '09:00', '09:40');
    await doPlanned(page, at('15', 'Harbour Street', '20:00'), 'Short round', '16:00', '21:10');
    await doPlanned(page, at('20', 'Harbour Street', '12:00'), 'Short round', '09:00');
    await skip('21', 'Harbour Street', 'Closed for repairs of the floor. The builders have the key until Friday.');
    const ben = people.find(({ name }) => name === 'Ben Hale')!;
    await put(page, `/api/occurrences/${at('21', 'Mill Road', '12:00').id}/person`, { personId: ben.id, rev: 1 });

    const table = page.getByRole('main');
    await page.goto('/schedule');
    await expect(table.getByText('Skipped')).toBeVisible();
    await shoot(page, 'week');
    await page.goto('/schedule?week=2027-01-11');
    await expect(table.getByText(/^Missed, /).first()).toBeVisible();
    await shoot(page, 'week-past');
    const sheet = page.getByRole('dialog');
    const open = async (name: string, one: { id: string; day: string }, says: string | RegExp) => {
      await page.goto(`/schedule?week=${one.day < '2027-01-18' ? '2027-01-11' : '2027-01-18'}&open=${one.id}`);
      await expect(sheet).toContainText(says);
      await shoot(page, `opened-${name}`);
    };
    await open('planned', at('22', 'Mill Road', '12:00'), 'Amara Osei or Tom Lindqvist');
    await open('early', at('20', 'Harbour Street', '20:00'), 'It can be started from');
    await open('late', at('20', 'Mill Road', '12:00'), 'Late');
    await open('missed', at('20', 'Station Kiosk', '08:00'), 'It was locked on');
    await open('started', at('20', 'Harbour Street', '12:00'), 'Started by');
    await open('done', at('19', 'Harbour Street', '12:00'), 'Finished');
    await open('done-late', at('15', 'Harbour Street', '20:00'), 'Finished');
    await open('skipped', at('21', 'Harbour Street', '12:00'), 'The builders have the key');
    await open('given', at('21', 'Mill Road', '12:00'), 'Ben Hale');
    await sheet.getByRole('button', { name: 'Cover this day' }).click();
    await sheet.getByRole('button', { name: 'Cover this day' }).click();
    await shoot(page, 'opened-cover');
    await open('planned', at('22', 'Mill Road', '12:00'), 'Amara Osei or Tom Lindqvist');
    await sheet.getByRole('button', { name: 'Skip this day' }).click();
    await sheet.getByRole('button', { name: 'Skip this day' }).click();
    await shoot(page, 'opened-skip');
    await page.goto('/schedule?open=01980000-0000-7000-8000-00000000dead');
    await expect(sheet).toContainText('not in the schedule any more');
    await shoot(page, 'opened-gone');

    // Many sites with long names, and three a day at each.
    await put(page, `/api/sites/${newId()}`, { name: longSite, code: 'HSR', address: '14 Harbour Street' });
    for (let i = 1; i <= 8; i++) await put(page, `/api/sites/${newId()}`, { name: `Restaurant and takeaway ${i}`, code: `RT${i}`, address: `${i} Mill Road` });
    await addChecklist(page, longChecklist, contentOf(['Kitchen', ask('Is it clean?')]));
    const names = (await get<Bootstrap>(page, '/api/bootstrap')).sites.map(({ name }) => name);
    const title = 'Food safety and hygiene for every kitchen by the harbour, before the inspection of the council';
    for (const [i, finishBy] of ['09:00', '12:00', '15:00'].entries())
      await addSchedule(page, '2027-01-20', { title: `${title}, part ${i + 1}`, checklist: longChecklist, sites: names, finishBy, peopleIds: people.map(({ id }) => id).slice(0, 4) });
    await expect.poll(async () => (await weekOf(page, '2027-01-18')).length).toBe(28 + names.length * 13);
    await page.goto('/schedule');
    await expect(table.getByText(longSite).first()).toBeVisible();
    await shoot(page, 'week-full');
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
    await shoot(page, 'week-full-end');
    await open('long-names', (await weekOf(page, '2027-01-18')).find(({ site, day }) => site === longSite && day === '2027-01-21')!, longChecklist);
  });

  phoneTest('pictures of handing over on the phone', async ({ server, phone, other }) => {
    server.addPerson('ben@northside.example');
    const page = await phone.open();
    await signIn(page);
    const { people } = await get<Bootstrap>(page, '/api/bootstrap');
    await addChecklist(page, longChecklist, contentOf(['Kitchen', ask('Is it clean?')]));
    await addSchedule(page, '2027-01-18', { title: 'Weekly food check', checklist: longChecklist, swaps: true, peopleIds: people.map(({ id }) => id) });
    await planned(page, 15);
    const theirs = await other.open();
    await signIn(theirs, 'ben@northside.example');
    await installed(theirs);
    const [first, second] = (await get<Bootstrap>(theirs, '/api/bootstrap')).occurrences;
    const sheet = theirs.getByRole('dialog');
    await theirs.goto(`/start/${first!.id}`);
    await theirs.getByRole('button', { name: 'Hand over' }).scrollIntoViewIfNeeded();
    await shoot(theirs, 'hand-over');
    await theirs.getByRole('button', { name: 'Hand over' }).click();
    await sheet.getByLabel('Who does it').selectOption({ label: 'Tom Lindqvist' });
    await shoot(theirs, 'hand-over-sheet');
    await sheet.getByRole('button', { name: 'Hand over' }).click();
    await expect(theirs.getByRole('button', { name: 'Take it back' })).toBeVisible();
    await shoot(theirs, 'hand-over-given');
    await theirs.goto(`/schedule?open=${first!.id}`);
    await expect(sheet.getByRole('button', { name: 'Take it back' })).toBeVisible();
    await shoot(theirs, 'opened-given-by-me');
    await put(page, `/api/occurrences/${second!.id}/skipped`, { skipped: true, reason: 'Closed for repairs of the floor. The builders have the key.', rev: 1 });
    await theirs.goto('/');
    await expect(theirs.getByRole('link', { name: /due Wed 20 January/ })).toBeVisible();
    await theirs.goto(`/start/${second!.id}`);
    await expect(theirs.getByText(/It was skipped/)).toBeVisible();
    await shoot(theirs, 'planned-skipped');
    await other.context!.setOffline(true);
    await theirs.goto('/');
    await theirs.getByRole('link', { name: /due Wed 20 January/ }).click();
    await expect(theirs.getByText('Handing over needs a connection.')).toBeVisible();
    await shoot(theirs, 'hand-over-offline');
    await theirs.goto(`/start/${first!.id}`);
    await expect(theirs.getByText('This audit is not on this phone')).toBeVisible();
    await shoot(theirs, 'planned-not-here');
  });

  phoneTest('pictures of the emails about planned audits', async ({ server, phone, browser }) => {
    phoneTest.slow();
    const [ben, area] = ['ben@northside.example', 'area@outside.example'];
    server.addPerson(ben);
    const from = async (time: string) => {
      await phone.close();
      await server.stop();
      server.now = phone.now = new Date(`2027-01-18T${time}Z`);
      await server.start();
      return phone.open();
    };
    let page = await phone.open();
    await signIn(page);
    await put(page, `/api/sites/${newId()}`, { name: longSite, code: 'HSR', address: '14 Harbour Street' });
    await addChecklist(page, longChecklist, contentOf(['Kitchen', ask('Is it clean?')]));
    await addChecklist(page, 'Short round', contentOf(['Kitchen', ask('Is it clean?')]));
    const theirId = (await get<Bootstrap>(page, '/api/bootstrap')).people.find(({ name }) => name === 'Ben Hale')!.id;
    const usual = { finishBy: '12:00', warns: true, warnNumber: 1, notifies: true, notify: ownerEmail };
    await addSchedule(page, '2027-01-18', { ...usual, title: 'Morning round', checklist: 'Short round', description: 'Begin at the back door.\nThe key is with the night porter until eight.' });
    await addSchedule(page, '2027-01-18', { ...usual, title: longChecklist, checklist: longChecklist, sites: [longSite], locks: true, notify: area });
    await addSchedule(page, '2027-01-18', { ...usual, title: 'Kiosk', checklist: 'Food safety', sites: ['Station Kiosk'] });
    await addSchedule(page, '2027-01-18', { ...usual, title: 'Mill Road', checklist: 'Short round', sites: ['Mill Road'], peopleIds: [theirId] });
    await planned(page, 45);
    page = await from('11:00:10');

    const paper = await browser.newPage({ viewport: page.viewportSize()! });
    const picture = async (address: string, subject: string, name: string) => {
      const find = () => mailsTo(server.folder, address).findLast((mail) => subjectOf(mail).startsWith(subject));
      await expect.poll(find).toBeTruthy();
      await paper.setContent(find()!.html);
      await expectNoSidewaysScroll(paper);
      await paper.screenshot({ path: `e2e/shots/email-planned-${name}-${phoneTest.info().project.name}.png`, fullPage: true });
    };
    await picture(ownerEmail, '3 audits due soon', 'before-many');
    await picture(ben, 'Due Monday 18 January 2027, 12:00', 'before');
    const week = await weekOf(page, '2027-01-18');
    const at = (day: string, site: string) => week.find((one) => one.day === `2027-01-${day}` && one.site === site)!;
    await put(page, `/api/occurrences/${at('19', 'Harbour Street').id}/person`, { personId: theirId, rev: 1 });
    await picture(ben, 'Audit for you', 'handed');
    page = await from('11:50:00');
    await doPlanned(page, at('18', 'Harbour Street'), 'Short round', '11:10', '11:40');
    await picture(ownerEmail, 'Done: Short round', 'done');
    page = await from('12:00:10');
    await picture(ownerEmail, 'Late: 2 audits', 'late-many');
    await picture(area, 'Late: ', 'late');
    page = await from('12:40:00');
    await doPlanned(page, at('18', 'Mill Road'), 'Short round', '11:10', '11:50');
    await picture(ownerEmail, 'Done: Short round, Mill Road', 'done-sent-later');
    await doPlanned(page, at('18', 'Station Kiosk'), 'Food safety', '11:40', '12:30');
    await picture(ownerEmail, 'Done late', 'done-late');
    await paper.close();
  });
});

// People, what they may do, and coming in without a password of one's own.
phoneTest.describe('people', () => {
  phoneTest.use({ now: new Date('2027-01-18T09:00:00Z') });

  const tom = 'tom@northside.example';
  const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
  const press = (page: Page, name: string) => page.getByRole('button', { name, exact: true }).click();
  const open = (page: Page, name: string) => page.getByRole('rowheader', { name: new RegExp(`^${name}`) }).getByRole('button').click();
  const known = (page: Page) => get<PeopleSetUp>(page, '/api/people/set-up');
  // A form from its top to its end, in as many pictures as the screen needs.
  const shootForm = async (page: Page, name: string, ...labels: string[]) => {
    const panel = page.getByRole('region').last();
    await panel.evaluate((panel) => panel.scrollIntoView({ block: 'start' }));
    await shoot(page, name);
    for (const label of labels) {
      await panel.getByText(new RegExp(`^${label}`)).last().evaluate((part) => part.scrollIntoView({ block: 'center' }));
      await shoot(page, `${name}-${label.toLowerCase().replaceAll(' ', '-')}`);
    }
  };
  const someone = (roleId: string, part: Partial<SavePerson>): SavePerson => ({
    firstName: '', lastName: '', email: '', jobTitle: '', shortName: '', roleId, timeZone: 'Europe/London',
    parts: ['app', 'results'], siteIds: [], checklistIds: [], tagIds: [], fixer: false, keepsAudits: false, needsApproval: false, rev: 1, password: 'nine wet stones by the quay', welcome: false, ...part,
  });
  const rule = (part: Partial<SaveRule>): SaveRule => ({ name: '', kind: 'places', parts: [], permissions: [], departmentIds: [], siteIds: [], checklistIds: [], rev: 1, ...part });

  phoneTest('pictures of people', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    await page.goto('/people');
    await expect(page.getByText('Tom Lindqvist')).toBeVisible();
    await shoot(page, 'people');
    await page.getByRole('combobox', { name: 'Which people' }).selectOption('disabled');
    await expect(page.getByText('Nobody is disabled.')).toBeVisible();
    await shoot(page, 'people-none-disabled');
    await page.getByRole('combobox', { name: 'Which people' }).selectOption('active');

    await press(page, 'Add person');
    await shootForm(page, 'person-new', 'Sites and checklists');
    await page.getByRole('checkbox', { name: /^Send welcome email/ }).uncheck();
    await field(page, 'Email').fill('tom');
    await press(page, 'Save');
    await expect(page.getByText('Type a first name.')).toBeVisible();
    await shootForm(page, 'person-wrong', 'Role', 'Sites and checklists');
    await field(page, 'First name').fill('Nora');
    await field(page, 'Last name').fill('Marsh');
    await field(page, 'Email').fill('nora@northside.example');
    await page.getByRole('combobox', { name: 'Role', exact: true }).selectOption({ label: 'Auditor' });
    await press(page, 'Change what they can use');
    await press(page, 'Change sites and checklists');
    await page.getByRole('group', { name: 'Sites', exact: true }).getByRole('button', { name: 'Mill Road' }).click();
    await press(page, 'Change actions and audits');
    await shootForm(page, 'person-small', 'Set up', 'Sites', 'Cannot delete audits');

    // Tom has something of everything that stays open.
    const tomId = (await get<Bootstrap>(page, '/api/bootstrap')).people.find(({ name }) => name === 'Tom Lindqvist')!.id;
    const fixerId = newId();
    await put(page, `/api/setup/fixers/${fixerId}`, { userId: tomId, name: '', email: '', cc: [], departmentId: '', approvalRequired: false, isDefault: false });
    await put(page, `/api/setup/sites/${newId()}`, { name: 'Old Lighthouse', departmentId: '', code: 'OL', address: '', postcode: '', timeZone: 'Europe/London', latitude: null, longitude: null, to: [], cc: [], bcc: [], tagIds: [], usualFixerId: fixerId } satisfies SiteDetails);
    await addSchedule(page, '2027-01-18', { peopleIds: [tomId] });
    await expect.poll(async () => (await weekOf(page, '2027-01-18')).length).toBe(7);
    await giveActions(page, [{ question: 'Is the cold store clean?', to: tom }, { question: 'Does the door close?', to: tom }]);
    await page.goto('/people');
    await open(page, 'Tom Lindqvist');
    await shootForm(page, 'person', 'Sites and checklists', 'Disable this person');
    await press(page, 'Disable this person');
    await expect(page.getByRole('dialog').getByRole('listitem').first()).toBeVisible();
    await shoot(page, 'person-disable');
    await page.getByRole('dialog').getByRole('button', { name: 'Disable Tom' }).click();
    await expect(page.getByText('Tom Lindqvist is disabled.', { exact: true })).toBeVisible();
    await page.getByRole('combobox', { name: 'Which people' }).selectOption('disabled');
    await open(page, 'Tom Lindqvist');
    await shootForm(page, 'person-disabled', 'Enable again');

    await page.goto('/people');
    await open(page, 'Amara Osei');
    await shootForm(page, 'person-owner', 'Hand over the app');
    await press(page, 'Hand over the app');
    await shoot(page, 'hand-over-app');
  });

  phoneTest('pictures of roles and access rules', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    await page.goto('/people/roles');
    await expect(page.getByRole('table', { name: 'Roles' })).toBeVisible();
    await shoot(page, 'roles');
    await press(page, 'Add role');
    await press(page, 'Save');
    await expect(page.getByText('Choose a rule to see here what this role gives.')).toBeVisible();
    await shootForm(page, 'role-wrong', 'Access rules in this role');
    await page.goto('/people/roles');
    await open(page, 'Auditor');
    await shootForm(page, 'role', 'Access rules in this role', 'Archive this role');
    await press(page, 'Archive this role');
    await shoot(page, 'role-archive');
    await page.getByRole('dialog').getByRole('button', { name: 'Archive role' }).click();
    await expect(page.getByText(/^This role cannot be archived/)).toBeVisible();
    await shoot(page, 'role-in-use');

    await page.goto('/people/access-rules');
    await expect(page.getByRole('table', { name: 'Access rules' })).toBeVisible();
    await shoot(page, 'access-rules');
    await press(page, 'Add access rule');
    await press(page, 'Save');
    await shootForm(page, 'rule-places', 'Checklists');
    await page.getByRole('combobox', { name: 'Type' }).selectOption({ label: 'App, set up and results' });
    await press(page, 'Save');
    await shootForm(page, 'rule-parts');
    await page.getByRole('combobox', { name: 'Type' }).selectOption({ label: 'Group of permissions' });
    await shootForm(page, 'rule-permissions');

    const { sites, roles } = await known(page);
    const id = newId();
    await put(page, `/api/access-rules/${id}`, rule({ name: 'Only Mill Road', siteIds: [sites.find(({ name }) => name === 'Mill Road')!.id] }));
    const { id: roleId, ruleIds } = roles.find(({ name }) => name === 'Auditor')!;
    await page.goto('/people/roles');
    await open(page, 'Auditor');
    await page.getByRole('checkbox', { name: /^Only Mill Road/ }).check();
    await press(page, 'Save');
    await shoot(page, 'role-confirm');
    await put(page, `/api/roles/${roleId}`, { name: 'Auditor', type: 'auditor', description: '', ruleIds: [...ruleIds, id], rev: roles.find(({ id }) => id === roleId)!.rev + 1 } satisfies SaveRole);
    await page.goto('/people/access-rules');
    await open(page, 'Only Mill Road');
    await page.getByRole('group', { name: 'Sites', exact: true }).getByRole('button', { name: 'Harbour Street' }).click();
    await press(page, 'Save');
    await shoot(page, 'rule-confirm');
  });

  phoneTest('pictures of many people with long names, and of outside contacts', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    await page.goto('/people/contacts');
    await expect(page.getByText('No outside contacts yet.')).toBeVisible();
    await shoot(page, 'contacts-none');
    await press(page, 'Add contact');
    await press(page, 'Save');
    await shootForm(page, 'contact-wrong');

    const siteIds: string[] = [];
    for (const [i, name] of [longSite, ...Array.from({ length: 11 }, (_, i) => `Restaurant and takeaway ${i + 1}`)].entries()) {
      siteIds.push(newId());
      await put(page, `/api/sites/${siteIds.at(-1)}`, { name, code: `RT${i}`, address: '14 Harbour Street' });
    }
    const longRule = 'Restaurants, takeaways and kiosks of the harbour and the old town';
    const ruleId = newId();
    await put(page, `/api/access-rules/${ruleId}`, rule({ name: longRule, siteIds }));
    const { roles } = await known(page);
    const auditor = roles.find(({ name }) => name === 'Auditor')!;
    const area = newId();
    await put(page, `/api/roles/${area}`, { name: 'Area manager for food safety and hygiene', type: 'admin', description: 'Looks after the restaurants by the harbour and the people who check them every week.', ruleIds: [...auditor.ruleIds, ruleId], rev: 1 } satisfies SaveRole);
    await put(page, `/api/people/${newId()}`, someone(area, { firstName: 'Anne-Charlotte Wilhelmina', lastName: 'Featherstonehaugh-Montgomery', email: 'anne-charlotte.featherstonehaugh-montgomery@northside.example', jobTitle: 'Regional manager for food safety and hygiene' }));
    await put(page, `/api/people/${newId()}`, someone(auditor.id, { firstName: 'Anton', lastName: 'Berg', email: 'anton@northside.example', siteIds: siteIds.slice(0, 7) }));
    for (let i = 1; i <= 58; i++) await put(page, `/api/people/${newId()}`, someone(auditor.id, { firstName: 'Sample', lastName: `Person ${i}`, email: `sample${i}@northside.example`, jobTitle: 'Kitchen' }));
    for (let i = 1; i <= 12; i++) await addFixer(page, i === 1 ? 'Coldline Repairs of Fridges, Freezers and Cold Stores Limited' : `Repairs ${i}`, `repairs${i}@coldline.example`);
    await page.goto('/people');
    await expect(page.getByText('Anton Berg')).toBeVisible();
    await shoot(page, 'people-long');
    await page.getByRole('button', { name: 'Show more' }).scrollIntoViewIfNeeded();
    await shoot(page, 'people-more');
    await open(page, 'Anne-Charlotte');
    await shootForm(page, 'person-long', 'Sites and checklists');
    await page.goto('/people');
    await open(page, 'Anton Berg');
    await press(page, 'Change sites and checklists');
    await shootForm(page, 'person-many-sites', 'Sites', 'Actions and audits');
    for (const [address, name] of [['roles', 'Roles'], ['access-rules', 'Access rules'], ['contacts', 'Outside contacts']] as const) {
      await page.goto(`/people/${address}`);
      await expect(page.getByRole('table', { name })).toBeVisible();
      await shoot(page, `${address}-long`);
    }
  });

  phoneTest('pictures of choosing a password and of access that ended', async ({ phone, other, server, mail, browser }) => {
    phoneTest.slow();
    const page = await phone.open('/connections');
    await signIn(page);
    await put(page, '/api/connections/mail', mail.settings);
    const { roles } = await known(page);
    const auditor = roles.find(({ name }) => name === 'Auditor')!.id;
    await put(page, `/api/people/${newId()}`, someone(auditor, { firstName: 'Nora', lastName: 'Marsh', email: 'nora@northside.example', password: '', welcome: true }));
    const paper = await browser.newPage({ viewport: page.viewportSize()! });
    const email = async (count: number, name: string) => {
      await expect.poll(() => mail.took.length).toBe(count);
      const { html, text } = mail.took[count - 1]!.mail;
      await paper.setContent(`<meta name="viewport" content="width=device-width">${html}`);
      await expectNoSidewaysScroll(paper);
      await paper.screenshot({ path: `e2e/shots/email-${name}-${phoneTest.info().project.name}.png`, fullPage: true });
      return /http:\/\/\S+\/password#\S+/.exec(text)![0];
    };
    const link = await email(1, 'welcome');
    const theirs = await other.open(link);
    await expect(theirs.getByText('Nora Marsh, Northside')).toBeVisible();
    await shoot(theirs, 'password-welcome');
    await field(theirs, 'New password').fill('nora@northside');
    await press(theirs, 'Save password');
    await expect(theirs.getByText(/^This password is mostly a name/)).toBeVisible();
    await shoot(theirs, 'password-wrong');
    await field(theirs, 'New password').fill('four slow trains in the rain');
    await press(theirs, 'Save password');
    await expect(theirs.getByText('Your password is saved. Sign in with it now.')).toBeVisible();
    await shoot(theirs, 'sign-in-saved');
    await signIn(theirs, 'nora@northside.example', 'four slow trains in the rain');
    await expect(theirs.getByText('No audits today')).toBeVisible();
    await theirs.goto('/reports');
    await expect(theirs.getByRole('heading', { level: 1, name: 'Reports' })).toBeVisible();
    if (isPhone(theirs)) await press(theirs, 'Menu');
    await shoot(theirs, 'menu-auditor');
    await theirs.goto('/people');
    await expect(theirs.getByText('You have no access to this page')).toBeVisible();
    await shoot(theirs, 'people-no-access');
    await theirs.goto(link);
    await expect(theirs.getByText('This link cannot be opened')).toBeVisible();
    await shoot(theirs, 'password-link-used');

    await theirs.goto('/forgotten');
    await expect(theirs.getByLabel('Email')).toBeVisible();
    await shoot(theirs, 'forgotten');
    await theirs.getByLabel('Email').fill(tom);
    await press(theirs, 'Send the link');
    await expect(theirs.getByRole('heading', { name: 'Look in your email' })).toBeVisible();
    await shoot(theirs, 'forgotten-asked');
    await theirs.goto(await email(2, 'forgotten'));
    await expect(theirs.getByText('Tom Lindqvist, Northside')).toBeVisible();
    await shoot(theirs, 'password-forgotten');

    const person = (name: string) => page.getByRole('rowheader', { name }).getByRole('button');
    await page.goto('/people');
    await person('Tom Lindqvist').click();
    await press(page, 'Change password');
    await field(page, 'Password').fill('nine wet stones by the quay');
    await shootForm(page, 'person-password', 'Password');
    await press(page, 'Save');
    await expect(page.getByText('Tom Lindqvist saved.', { exact: true })).toBeVisible();
    await theirs.context().clearCookies();
    await theirs.goto('/sign-in');
    await signIn(theirs, tom, 'nine wet stones by the quay');
    await expect(theirs.getByRole('heading', { name: 'Choose your own password' })).toBeVisible();
    await shoot(theirs, 'password-own');
    await field(theirs, 'New password').fill('six green doors on a hill');
    await press(theirs, 'Save password');
    await expect(theirs.getByText('No audits today')).toBeVisible();
    await theirs.goto('/settings');
    await press(theirs, 'Change password');
    await field(theirs, 'Password you have now').fill('not this one at all');
    await field(theirs, 'New password').fill('six green doors on a hill');
    await press(theirs, 'Save password');
    await expect(theirs.getByText('This is not your password. Check it and try again.')).toBeVisible();
    await field(theirs, 'New password').evaluate((part) => part.scrollIntoView({ block: 'center' }));
    await shoot(theirs, 'settings-password');

    // Disabled while something waits on the phone.
    await theirs.goto('/');
    await installed(theirs);
    await other.context!.setOffline(true);
    await startAudit(theirs, 'Food safety', 'Harbour Street');
    await person('Tom Lindqvist').click();
    await press(page, 'Disable this person');
    await page.getByRole('dialog').getByRole('button', { name: 'Disable Tom' }).click();
    await expect(page.getByText('Tom Lindqvist is disabled.', { exact: true })).toBeVisible();
    await other.context!.setOffline(false);
    await signal(theirs);
    await theirs.getByRole('link', { name: 'Sign in to send it' }).click();
    await field(theirs, 'Password').fill('six green doors on a hill');
    await press(theirs, 'Sign in');
    await expect(theirs.getByText(/^Not sent yet: 1 audit\./)).toBeVisible();
    await shoot(theirs, 'access-ended');
    await server.stop();
    await paper.close();
  });
});

// Audits and fixes that somebody has to say yes to.
phoneTest.describe('approvals', () => {
  phoneTest.use({ now: new Date('2027-01-18T09:00:00Z') });

  const tom = 'tom@northside.example';
  const press = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true }).click();
  const down = (page: Page) => page.locator('main').evaluate((main) => main.scrollTo(0, main.scrollHeight));
  const to = (page: Page, text: string) => page.getByText(text).last().evaluate((part) => part.scrollIntoView({ block: 'center' }));

  phoneTest('pictures of the rules for approval', async ({ server, phone }) => {
    phoneTest.slow();
    server.makeAdmin(tom);
    const page = await phone.open('/rules/audits');
    await signIn(page);
    await expect(page.getByText('No approval rules yet.')).toBeVisible();
    await shoot(page, 'rules-audits-empty');
    await press(page, 'Add approval rule');
    await press(page, 'Save');
    await expect(page.getByText('Choose who approves.', { exact: true })).toBeVisible();
    await shoot(page, 'rules-audits-wrong');
    await page.goto('/rules/fixes');
    await expect(page.getByText('No approval rules yet.')).toBeVisible();
    await shoot(page, 'rules-fixes-empty');

    await addRule(page, {}, 'Opening checks');
    await addRule(page, { signature: true });
    await addRule(page, { kind: 'actions' });
    await page.goto('/rules/audits');
    await expect(page.getByRole('row')).toHaveCount(3);
    await shoot(page, 'rules-audits');
    await page.goto('/rules/fixes');
    await expect(page.getByRole('row')).toHaveCount(2);
    await shoot(page, 'rules-fixes');
    await page.getByRole('rowheader').getByRole('button').first().click();
    await shoot(page, 'rules-fix-form');

    const siteIds: string[] = [];
    for (const [i, name] of [longSite, ...Array.from({ length: 11 }, (_, i) => `Restaurant and takeaway ${i + 1}`)].entries()) {
      siteIds.push(newId());
      await put(page, `/api/sites/${siteIds.at(-1)}`, { name, code: `RT${i}`, address: '14 Harbour Street' });
    }
    const checklistIds: string[] = [];
    for (const name of [longChecklist, ...Array.from({ length: 6 }, (_, i) => `Kitchen round ${i + 1}`)]) {
      await addChecklist(page, name, contentOf(['Kitchen', ask('Is it clean?')]));
      checklistIds.push(await idOfChecklist(page, name));
    }
    await addRule(page, { siteIds, checklistIds, signature: true });
    await addRule(page, { siteIds: [siteIds[0]!], checklistIds: [checklistIds[0]!] });
    for (let i = 1; i < 7; i++) await addRule(page, { siteIds: [siteIds[i]!] });
    await page.goto('/rules/audits');
    await expect(page.getByRole('row')).toHaveCount(11);
    await shoot(page, 'rules-audits-long');
    await page.getByRole('rowheader', { name: new RegExp(`^${longChecklist}`) }).getByRole('button').first().click();
    await shoot(page, 'rules-form-long');
    for (const label of ['Sites', 'Approver', 'Archive this rule']) {
      await to(page, label);
      await shoot(page, `rules-form-long-${label.toLowerCase().replaceAll(' ', '-')}`);
    }
    await press(page, 'Archive this rule');
    await shoot(page, 'rules-archive');
  });

  phoneTest('pictures of an audit that waits, and of approving it', async ({ server, phone, other, browser }) => {
    phoneTest.slow();
    server.makeAdmin(tom);
    let page = await phone.open();
    await signIn(page);
    await addRule(page, { signature: true }, 'Opening checks');
    await addSchedule(page, '2027-01-18', { title: 'Opening checks', checklist: 'Opening checks', finishBy: '12:00' });
    await planned(page, 15);
    await page.goto('/');
    await page.getByRole('main').getByRole('link', { name: /Opening checks/ }).first().click();
    await press(page, /^Start/);
    await expect(question(page, 1)).toBeVisible();
    const id = idOf(page);
    await question(page, 1).getByRole('button', { name: 'Fail', exact: true }).click();
    await addPhotos(page, 1, { name: 'Fridge.jpg', body: await fridge(page, '11 °C', 1200, 900) }, { name: 'Shelf.jpg', body: await fridge(page, '9 °C', 900, 1200) });
    await answer(page, 2, 11, 'Pass');
    await answer(page, 12, 12, 'Fail');
    await finishAudit(page);
    await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();
    await shoot(page, 'waiting-send');
    await press(page, 'Send to 2 people once approved');
    await expect(page.getByText('It goes out when the audit is approved.', { exact: false })).toBeVisible();
    await shoot(page, 'waiting-report');
    await down(page);
    await shoot(page, 'waiting-report-end');
    writeFileSync(`e2e/shots/approval-waiting-${phoneTest.info().project.name}.pdf`, (await sharePdf(page)).data);
    for (const [address, name] of [['/audits', 'list'], ['/audits?status=waiting', 'list-only'], ['/', 'today'], ['/schedule', 'week']] as const) {
      await page.goto(address);
      await expect(page.getByRole('main').getByText('Opening checks').filter({ visible: true }).first()).toBeVisible();
      await shoot(page, `waiting-${name}`);
    }
    await page.goto(`/audits/${id}/approve`);
    await expect(page.getByText('This is your own audit', { exact: false })).toBeVisible();
    await shoot(page, 'approve-own');

    const paper = await browser.newPage({ viewport: page.viewportSize()! });
    const email = async (address: string, subject: string, name: string) => {
      const find = () => mailsTo(server.folder, address).findLast((mail) => subjectOf(mail).startsWith(subject));
      await expect.poll(find).toBeTruthy();
      await paper.setContent(`<meta name="viewport" content="width=device-width">${find()!.html}`);
      await expectNoSidewaysScroll(paper);
      await paper.screenshot({ path: `e2e/shots/email-approval-${name}-${phoneTest.info().project.name}.png`, fullPage: true });
      return find()!;
    };
    await email(tom, 'Approve: ', 'asked');
    // Two days later it is asked for once more.
    await phone.close();
    await server.stop();
    server.now = phone.now = other.now = new Date('2027-01-20T09:05:00Z');
    await server.start();
    page = await phone.open();
    const link = approveLink(await email(tom, 'Reminder, approve: ', 'reminder'));

    const theirs = await other.open(link);
    await expect(theirs.getByRole('heading', { level: 1, name: 'Approve audit' })).toBeVisible();
    await expect.poll(() => theirs.locator('main img').evaluateAll((all) => all.every((image) => (image as HTMLImageElement).naturalWidth > 0))).toBe(true);
    await shoot(theirs, 'approve-link');
    await to(theirs, 'What failed');
    await shoot(theirs, 'approve-link-failed');
    await down(theirs);
    await shoot(theirs, 'approve-link-unsigned');
    await sign(theirs);
    await down(theirs);
    await shoot(theirs, 'approve-link-signed');
    await press(theirs, 'Send back');
    await down(theirs);
    await shoot(theirs, 'approve-link-comment-missing');
    await theirs.getByRole('textbox', { name: 'Comment' }).fill('The fridge reads 4 °C now.\nPlease look again and take a new photo of the display.');
    await down(theirs);
    await shoot(theirs, 'approve-link-send-back');
    await press(theirs, 'Open the full report');
    await expect(theirs.getByRole('heading', { name: 'All answers' })).toBeVisible();
    await shoot(theirs, 'approve-link-report');
    await theirs.goBack();
    await press(theirs, 'Approve');
    await press(theirs, 'Approve and send to 2 people');
    await expect(theirs.getByRole('status')).toContainText('Approved and signed by you.');
    await shoot(theirs, 'approve-link-approved');
    await theirs.goto(link);
    await expect(theirs.getByText('This audit is decided')).toBeVisible();
    await shoot(theirs, 'approve-link-ended');
    await theirs.goto('/approve#not-a-link');
    await expect(theirs.getByText('This link cannot be opened')).toBeVisible();
    await shoot(theirs, 'approve-link-unknown');

    await page.goto(`/audits/${id}/report`);
    await expect(page.getByText(/^Approved by Tom Lindqvist, /)).toBeVisible();
    await shoot(page, 'approved-report');
    await down(page);
    await shoot(page, 'approved-report-end');
    writeFileSync(`e2e/shots/approval-approved-${phoneTest.info().project.name}.pdf`, (await sharePdf(page)).data);
    await email(ownerEmail, 'Approved: ', 'approved');
    await paper.close();
  });

  phoneTest('pictures of an audit that was sent back, and of deciding too late', async ({ server, phone, other, browser }) => {
    phoneTest.slow();
    server.makeAdmin(tom);
    server.makeAdmin('priya@northside.example');
    const page = await phone.open();
    await signIn(page);
    await put(page, `/api/sites/${newId()}`, { name: longSite, code: 'HSR', address: '14 Harbour Street' });
    await addChecklist(page, longChecklist, contentOf(['Kitchen', ask('Is it clean?')]));
    await addRule(page, {});
    await page.reload();
    await startAudit(page, 'Opening checks', 'Mill Road');
    const id = idOf(page);
    await answer(page, 1, 12, 'Pass');
    await finishAudit(page);
    await page.goto('/');
    await startAudit(page, longChecklist, longSite);
    const longId = idOf(page);
    await answer(page, 1, 1, 'Pass');
    await finishAudit(page);
    await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();

    const theirs = await other.open(`/audits/${id}/approve`);
    await signIn(theirs, tom);
    await expect(theirs.getByRole('button', { name: 'Approve audit' })).toBeVisible();
    await shoot(theirs, 'approve-app');
    const late = await other.another(`/audits/${id}/approve`);
    await expect(late.getByRole('button', { name: 'Approve audit' })).toBeVisible();
    await decide(theirs, id, 1, { decision: 'sent_back', comment: 'The fridge reads 4 °C now.\nPlease look again and take a new photo of the display.' });
    await press(late, 'Approve audit');
    await expect(late.getByRole('status')).toContainText('Tom Lindqvist sent this audit back');
    await shoot(late, 'approve-too-late');
    await late.close();
    await decide(theirs, longId, 1, { decision: 'sent_back', comment: 'A comment that goes on for a while: the photo of the cold store is blurred, the thermometer was not calibrated, and the second person who was there is missing. Please go there again before Friday and take the reading at the back of the lowest shelf.' });
    await theirs.goto('/audits');
    await expect(theirs.getByRole('main').getByText('Sent back').filter({ visible: true }).first()).toBeVisible();
    await shoot(theirs, 'sent-back-list');

    await page.goto('/');
    await expect(page.getByRole('main').getByText('Sent back').first()).toBeVisible();
    await shoot(page, 'sent-back-today');
    await page.getByRole('main').getByRole('link', { name: new RegExp(longChecklist) }).first().click();
    await expect(page.getByRole('note', { name: 'Sent back' })).toBeVisible();
    await shoot(page, 'sent-back-runner-long');
    await page.goto(`/audits/${id}`);
    await expect(page.getByRole('note', { name: 'Sent back' })).toBeVisible();
    await shoot(page, 'sent-back-runner');
    await question(page, 1).getByRole('button', { name: 'Fail', exact: true }).click();
    await page.getByRole('button', { name: /^Front of house, 3 of 3 answered/ }).click();
    await finishAudit(page);
    await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();

    await theirs.goto(`/audits/${id}/report`);
    await expect(theirs.getByRole('link', { name: 'Approve or send back' })).toBeVisible();
    await shoot(theirs, 'waiting-report-approver');
    await theirs.getByRole('link', { name: 'Earlier versions' }).click();
    await expect(theirs.getByRole('region', { name: 'Earlier versions' })).toBeInViewport();
    await shoot(theirs, 'earlier-versions');
    await theirs.getByRole('link', { name: 'Open this version' }).click();
    await expect(theirs.getByText('12 passed, none failed')).toBeVisible();
    await shoot(theirs, 'earlier-version');

    const paper = await browser.newPage({ viewport: page.viewportSize()! });
    const sentBack = () => mailsTo(server.folder, ownerEmail).filter((mail) => subjectOf(mail).startsWith('Sent back: '));
    await expect.poll(() => sentBack().length).toBe(2);
    for (const mail of sentBack()) {
      await paper.setContent(`<meta name="viewport" content="width=device-width">${mail.html}`);
      await expectNoSidewaysScroll(paper);
      await paper.screenshot({ path: `e2e/shots/email-approval-sent-back${mail.text.includes('blurred') ? '-long' : ''}-${phoneTest.info().project.name}.png`, fullPage: true });
    }
    await paper.close();
    await page.request.get('/api/health', { headers: { 'X-Forwarded-For': '198.51.100.7' } });
    await page.goto('/connections');
    await expect(page.getByText('This app is behind another server', { exact: false })).toBeVisible();
    await shoot(page, 'connections-proxy');
  });

  phoneTest('pictures of a fix that its approver looks at', async ({ server, phone, other, browser }) => {
    server.makeAdmin(tom);
    const page = await phone.open();
    await signIn(page);
    await addFixer(page, 'Repairs', 'repairs@northside.example');
    await addRule(page, { kind: 'actions' });
    await giveActions(page, [{ question: 'Does the door close?', text: 'Repair the lock.', to: 'repairs@northside.example' }]);
    await expect.poll(() => mailsTo(server.folder, 'repairs@northside.example').length).toBe(1);
    const fixing = await other.open(linkIn(mailsTo(server.folder, 'repairs@northside.example')[0]!));
    await press(fixing, 'Fixed');
    await fixing.getByLabel('Comments').fill('New lock.');
    await fixing.locator('input[type=file]').setInputFiles({ name: 'Lock.jpg', mimeType: 'image/jpeg', buffer: await fridge(fixing, 'Lock', 800, 600) });
    await fixing.getByRole('button', { name: 'Send for approval' }).click();
    await expect.poll(() => mailsTo(server.folder, tom).length).toBe(1);
    const [asked] = mailsTo(server.folder, tom);
    const paper = await browser.newPage({ viewport: page.viewportSize()! });
    await paper.setContent(`<meta name="viewport" content="width=device-width">${asked!.html}`);
    await expectNoSidewaysScroll(paper);
    await paper.screenshot({ path: `e2e/shots/email-approval-fix-${phoneTest.info().project.name}.png`, fullPage: true });
    await paper.close();
    const theirs = await other.another(/https?:\/\/\S+\/actions\/[\w-]+/.exec(asked!.text)![0]);
    await signIn(theirs, tom);
    await expect(theirs.getByRole('button', { name: 'Approve', exact: true })).toBeVisible();
    await shoot(theirs, 'approve-fix');
  });
});

phoneTest('pictures of the report design', async ({ phone }) => {
  phoneTest.setTimeout(120_000);
  const page = await phone.open('/report-design');
  await signIn(page);
  const shot = (name: string) => shoot(page, `report-design-${name}`);
  const preview = page.getByRole('group', { name: 'Report preview' });
  await page.getByRole('button', { name: 'Fire safety', exact: true }).click();
  await expect(preview).toContainText('An example of a comment');
  await shot('empty');
  await preview.scrollIntoViewIfNeeded();
  await shot('empty-preview');

  await page.goto('/');
  await startAudit(page, 'Fire safety');
  await answer(page, 1, 2, 'Pass');
  await answer(page, 3, 3, 'Fail');
  await question(page, 3).getByRole('textbox', { name: 'Comment' }).fill('Two boxes stand in front of the back door.');
  await addPhotos(page, 3, { name: 'one.jpg', body: await fridge(page, '1 of 3') }, { name: 'two.jpg', body: await fridge(page, '2 of 3', 1200, 1600) }, { name: 'three.jpg', body: await fridge(page, '3 of 3') });
  await answer(page, 4, 7, 'Pass');
  await answer(page, 8, 8, 'Fail');
  await addPhotos(page, 8, { name: 'four.jpg', body: await fridge(page, 'Number 8') });
  await answer(page, 9, 10, 'Pass');
  const id = idOf(page);
  await finishAudit(page);
  const pdf = async (name: string) => {
    await page.goto(`/audits/${id}/report`);
    writeFileSync(`e2e/shots/design-${name}.pdf`, (await sharePdf(page)).data);
  };
  await expect.poll(async () => (await page.request.get(`/api/audits/${id}/report.pdf`)).status()).toBe(200);
  if (!isPhone(page)) await pdf('usual');

  const open = async () => {
    await page.goto('/report-design');
    await page.getByRole('button', { name: 'Fire safety', exact: true }).click();
    await expect(preview).toContainText('Two boxes stand');
  };
  const [title, description, usage, last] = ['Title', 'Description', 'How to use this report', 'Confidentiality text'].map((name) => page.getByRole('textbox', { name })) as [Locator, Locator, Locator, Locator];
  await open();
  await page.getByLabel('Logo on the left').locator('input').setInputFiles({ name: 'left.png', mimeType: 'image/png', buffer: await logo(page, 'Northside', '#1F3A5F') });
  await page.getByLabel('Logo on the right').locator('input').setInputFiles({ name: 'right.png', mimeType: 'image/png', buffer: await logo(page, 'Council', '#6B2E2E') });
  await title.fill('Fire safety round');
  await description.fill('A walk through the site by one auditor, on every working day.');
  await usage.fill('Start with what failed. Each failure has somebody who puts it right, and a date.');
  await last.fill('For Northside Coffee and the council. Please do not pass it on.');
  await page.getByRole('button', { name: 'Large', exact: true }).click();
  await expect(preview).toContainText('Please do not pass it on.');
  await page.evaluate(() => scrollTo(0, 0));
  await shot('normal');
  await page.getByRole('button', { name: 'Large', exact: true }).scrollIntoViewIfNeeded();
  await shot('normal-switches');
  await preview.scrollIntoViewIfNeeded();
  await shot('normal-preview');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Design saved for Fire safety.', { exact: false })).toBeVisible();
  await page.evaluate(() => scrollTo(0, 0));
  await shot('saved');
  await page.goto(`/audits/${id}/report`);
  await expect(page.getByRole('button', { name: 'Rebuild the PDF' })).toBeVisible();
  await shot('newer');
  await page.getByRole('button', { name: 'Rebuild the PDF' }).click();
  await expect(page.getByText(/^Design changed on /)).toBeVisible();
  await shot('rebuilt');
  await page.getByText('Question 3', { exact: false }).first().scrollIntoViewIfNeeded();
  await shot('large-photos');
  if (!isPhone(page)) await pdf('full');

  await open();
  const long = 'A long text that somebody wrote to say all of it at once, with every reason and every exception. ';
  await title.fill(long.repeat(2).trim());
  await description.fill(long.repeat(8).trim());
  await usage.fill(long.repeat(8).trim());
  await last.fill(long.repeat(6).trim());
  await page.evaluate(() => scrollTo(0, 0));
  await shot('long');
  await preview.scrollIntoViewIfNeeded();
  await shot('long-preview');
  await title.fill(long.repeat(3));
  await usage.fill(long.repeat(30));
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('The title is too long.', { exact: false })).toBeVisible();
  await page.evaluate(() => scrollTo(0, 0));
  await shot('errors');

  await open();
  await title.fill('');
  for (const name of ['Score of each section', 'Every answer', 'Actions', 'Signature']) await page.getByRole('checkbox', { name }).uncheck();
  await page.getByRole('button', { name: 'Small', exact: true }).click();
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Design saved for Fire safety.', { exact: false })).toBeVisible();
  if (!isPhone(page)) {
    await page.goto(`/audits/${id}/report`);
    await page.getByRole('button', { name: 'Rebuild the PDF' }).click();
    await expect(page.getByRole('button', { name: /^Rebuild/ })).toHaveCount(0);
    await pdf('short');
    await open();
  }
  for (const name of ['Failures first', 'Photos']) await page.getByRole('checkbox', { name, exact: name === 'Photos' }).uncheck();
  for (const field of [description, usage, last]) await field.fill('');
  await expect(preview).not.toContainText('Two boxes stand');
  await page.evaluate(() => scrollTo(0, 0));
  await shot('off');
  await preview.scrollIntoViewIfNeeded();
  await shot('off-preview');
});

phoneTest('pictures of the reports', async ({ phone }) => {
  phoneTest.setTimeout(120_000);
  const page = await phone.open('/reports');
  await signIn(page);
  const shot = (name: string) => shoot(page, `reports-${name}`);
  const button = (name: string | RegExp) => page.getByRole('button', { name });
  const dialog = page.getByRole('dialog');
  const total = (text: string) => page.getByText(text, { exact: true }).filter({ visible: true });
  await expect(page.getByText('No reports yet.')).toBeVisible();
  await shot('empty');

  const long = 'Regional distribution centre and staff canteen of the harbour';
  await put(page, `/api/sites/${newId()}`, { name: long, code: 'RDC', address: '14 Harbour Street' });
  const fails = ask('Is the fridge cold?');
  fails.answers.find(({ name }) => name === 'Fail')!.failsAudit = true;
  await addChecklist(page, 'Kitchen round', contentOf(['Kitchen', { ...fails, critical: true }, ask('Is the floor dry?'), ask('Is the door shut?')]));
  await addChecklist(page, 'Weekly hygiene inspection of kitchens, cold rooms and staff areas', contentOf(['Bar', ask('Is the ice clean?'), ask('Is the bar tidy?')]));
  const people = ['Amara Osei', 'Priya Nair', 'Joel Marsh', 'Tom Lindqvist'];
  const sites = ['Harbour Street', 'Mill Road', 'Station Kiosk'];
  const photo = await fridge(page, '9.8 °C');
  const first = await giveReport(page, { checklist: 'Kitchen round', failed: [1, 3], comment: 'The door does not close.', photo });
  await giveReport(page, { checklist: 'Weekly hygiene inspection of kitchens, cold rooms and staff areas', site: long, auditor: 'Priya Nair', days: 1, failed: [2] });
  for (let i = 0; i < 12; i++) await giveReport(page, { checklist: i % 3 === 0 ? 'Fire safety' : 'Kitchen round', site: sites[i % 3]!, auditor: people[i % 4]!, days: 2 + i * 2, failed: i % 4 === 1 ? [2] : [] });
  await page.goto('/reports');
  await expect(total('14 reports')).toBeVisible();
  await shot('list');
  await button('More for Kitchen round, Harbour Street').first().click();
  await shot('row-menu');
  await page.keyboard.press('Escape');
  await page.goto(`/reports?from=${dayFromNow(-40)}&to=${dayFromNow(0)}&result=failed`);
  await page.getByRole('combobox', { name: 'Auditor' }).selectOption('Amara Osei');
  await expect(total('1 report')).toBeVisible();
  await shot('filters');
  await page.getByRole('searchbox').fill('nothing like it');
  await expect(page.getByText('No reports match.', { exact: false })).toBeVisible();
  await shot('no-match');

  await page.goto('/reports');
  await page.getByRole('checkbox', { name: 'Select every report of this list' }).check();
  await page.getByRole('checkbox', { name: 'Select Kitchen round, Harbour Street' }).first().uncheck();
  await expect(total('13 reports selected')).toBeVisible();
  await shot('selected');
  await button('Email again').click();
  await expect(dialog.getByRole('button', { name: /^Send \d+ emails?$/ })).toBeVisible();
  await shot('email');
  await dialog.getByRole('button', { name: /^Send \d+ emails?$/ }).click();
  await expect(dialog.getByRole('heading', { name: 'Emails on their way' })).toBeVisible();
  await shot('emailed');
  await dialog.getByRole('button', { name: 'Close' }).click();
  await button('Export').click();
  await expect(dialog.getByText(/^14 rows|14 reports/).first()).toBeVisible();
  await shot('export');
  await dialog.getByRole('button', { name: 'Cancel' }).click();

  await button('More for Kitchen round, Harbour Street').first().click();
  await button('Edit details').click();
  await dialog.getByLabel('Auditor').selectOption('Priya Nair');
  await dialog.getByLabel('Audit date').fill(dayFromNow(2));
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog.getByText(/future/)).toBeVisible();
  await shot('edit-error');
  await dialog.getByLabel('Audit date').fill(dayFromNow(-1));
  await dialog.getByLabel('Person in charge').selectOption('Joel Marsh');
  await shot('edit');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toBeHidden();
  await shot('edited');
  await page.goto(`/audits/${first}/report`);
  await expect(page.getByText(/^Details changed on /).first()).toBeVisible();
  await page.getByText(/^Details changed on /).first().scrollIntoViewIfNeeded();
  await shot('edited-report');

  await page.goto('/reports');
  const row = page.getByRole('row').filter({ has: page.locator(`a[href*="${first}"]`) });
  await row.getByRole('button', { name: /^More for/ }).click();
  await button('Archive').last().click();
  await expect(page.getByText('archived. Find it under Archived.', { exact: false })).toBeVisible();
  await shot('archive-said');
  await page.goto(`/audits/${first}/report`);
  await expect(page.getByRole('note', { name: 'Archived' })).toBeVisible();
  await shot('archived-report');
  await page.goto('/reports?archived=1');
  await expect(total('1 report')).toBeVisible();
  await shot('archived');
  await button(/^More for/).click();
  await button('Delete for good').click();
  await dialog.getByLabel(/^Type/).fill('Kitchen');
  await dialog.getByRole('button', { name: 'Delete for good' }).click();
  await expect(dialog.getByText('This is not the name of the checklist.', { exact: false })).toBeVisible();
  await shot('delete');

  // The jobs in each of their states, as the server would tell of them.
  const job = { what: '', total: 34, done: 34, leftOut: [], problem: '', name: '', size: 48_000_000, until: new Date(Date.now() + 86_400_000).toISOString(), createdAt: new Date().toISOString() };
  const jobs = [
    { ...job, id: newId(), kind: 'pdfs', status: 'waiting', done: 12 },
    { ...job, id: newId(), kind: 'export', what: 'answers', status: 'waiting', total: 1200, done: 0 },
    { ...job, id: newId(), kind: 'pdfs', status: 'ready', leftOut: [{ id: '1', name: 'Kitchen round, Mill Road, 27 Dec 2026', reason: 'The PDF could not be made.' }, { id: '2', name: '', reason: 'It is not there any more, or it is outside your access.' }] },
    { ...job, id: newId(), kind: 'export', what: 'summary', status: 'ready', total: 2000, size: 310_000 },
    { ...job, id: newId(), kind: 'export', what: 'answers', status: 'failed', total: 1800, problem: 'The export could not be made. Ask for it again.' },
  ] as Download[];
  await page.context().route('**/api/downloads', (route) => route.fulfill({ json: jobs }));
  await page.goto('/reports');
  await expect(page.getByText('Making 34 PDFs')).toBeVisible();
  await shot('jobs');
});

// On its own: PDFs are made one after the other, and above there are fourteen to make.
phoneTest('the PDF of a report whose details changed', async ({ phone }) => {
  const page = await phone.open('/reports');
  await signIn(page);
  await addChecklist(page, 'Kitchen round', contentOf(['Kitchen', ask('Is the fridge cold?'), ask('Is the floor dry?'), ask('Is the door shut?')]));
  const id = await giveReport(page, { checklist: 'Kitchen round', failed: [1, 3], comment: 'The door does not close.', photo: await fridge(page, '9.8 °C') });
  await page.goto('/reports');
  await page.getByRole('button', { name: 'More for Kitchen round, Harbour Street' }).click();
  await page.getByRole('button', { name: 'Edit details' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Auditor').selectOption('Priya Nair');
  await dialog.getByLabel('Audit date').fill(dayFromNow(-1));
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toBeHidden();
  await page.goto(`/audits/${id}/report`);
  await expect(page.getByText(/^Details changed on /).first()).toBeVisible();
  await expect.poll(async () => (await page.request.get(`/api/audits/${id}/report.pdf`)).status()).toBe(200);
  if (!isPhone(page)) writeFileSync('e2e/shots/reports-edited.pdf', (await sharePdf(page)).data);
});

phoneTest('pictures of extra fields and report tags', async ({ phone }) => {
  phoneTest.setTimeout(120_000);
  const page = await phone.open('/rules/fields');
  await signIn(page);
  const shot = (name: string) => shoot(page, `fields-${name}`);
  const button = (name: string | RegExp) => page.getByRole('button', { name, exact: true });
  const label = page.getByRole('textbox', { name: 'Label', exact: true });
  await expect(page.getByText('No extra fields yet.')).toBeVisible();
  await shot('empty');
  await button('Add extra field').click();
  await button('Save').click();
  await expect(page.getByText('Pick a checklist.')).toBeVisible();
  await shot('errors');

  const checklist = await addChecklist(page, 'Kitchen round', contentOf(['Kitchen', ask('Is the fridge cold?', { tags: ['FS'] }), ask('Is the floor dry?', { tags: ['CLEAN', 'FS'] })], ['Bar', ask('Is the ice clean?')]));
  const field = (label: string, part: Partial<ExtraFieldDetails> = {}) =>
    put(page, `/api/setup/fields/${newId()}`, { checklistId: '', departmentId: '', name: label, label, type: 'text', choices: [], inList: false, required: false, ...part } satisfies ExtraFieldDetails);
  await field('Shift', { type: 'list', choices: ['Early', 'Late', 'Night'], inList: true, required: true });
  await field('Covers served', { type: 'number', inList: true });
  await field('Manager on duty', { type: 'email', checklistId: checklist, required: true });
  await field('Anything the last shift told you about the kitchen, the cold rooms or the staff', { checklistId: checklist });
  await page.reload();
  await expect(page.getByRole('table', { name: 'Extra fields' })).toContainText('Covers served');
  await shot('list');
  await page.getByRole('button', { name: /^Shift/ }).click();
  await label.scrollIntoViewIfNeeded();
  await shot('edit');
  await page.getByRole('checkbox', { name: /^Required/ }).scrollIntoViewIfNeeded();
  await shot('edit-end');

  await page.goto('/rules/tags');
  for (const [code, description, checklistId] of [['FS', 'Food safety', ''], ['CLEAN', 'Cleaning and waste', ''], ['COLD', 'Cold chain, from the delivery to the plate', checklist]] as const) {
    await put(page, `/api/setup/report-tags/${newId()}`, { code, description, checklistId } satisfies ReportTagDetails);
  }
  await page.reload();
  await expect(page.getByRole('table', { name: 'Report tags' })).toContainText('Food safety');
  await shoot(page, 'report-tags');
  await button('Add report tag').click();
  await button('Save').click();
  await expect(page.getByText('Type a code.')).toBeVisible();
  await shoot(page, 'report-tags-errors');
  await page.goto(`/checklists/${checklist}`);
  await page.getByRole('region', { name: 'Questions', exact: true }).getByRole('button', { name: /^1(?!\d)/ }).click();
  await button(/^Group, tags and email/).click();
  await button('New tag').click();
  await button('Add tag').scrollIntoViewIfNeeded();
  await shoot(page, 'report-tags-builder');

  // An audit with all four.
  await page.goto('/');
  await page.getByRole('link', { name: 'Start audit' }).click();
  await button(/^Kitchen round/).click();
  await page.getByRole('group', { name: 'Site' }).getByRole('button', { name: 'Harbour Street' }).click();
  await button('Start audit').click();
  await expect(page.getByText('Choose one from the list.')).toBeVisible();
  await page.getByLabel(/^Anything the last shift/).scrollIntoViewIfNeeded();
  await shot('start-errors');
  await page.getByRole('combobox', { name: 'Shift' }).selectOption('Late');
  await page.getByLabel('Covers served').fill('112');
  await page.getByLabel('Manager on duty').fill('duty@northside.example');
  await shot('start');
  await button('Start audit').click();
  await answer(page, 1, 1, 'Fail');
  await answer(page, 2, 3, 'Pass');
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await page.getByRole('heading', { name: 'About this audit' }).scrollIntoViewIfNeeded();
  await shot('sign-off');
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  const another = await phone.another('/report-design');
  await another.getByRole('button', { name: 'Kitchen round', exact: true }).click();
  await another.getByRole('checkbox', { name: /^Tags/ }).check();
  await another.getByRole('button', { name: 'Save changes' }).click();
  await expect(another.getByText(/^Design saved for/)).toBeVisible();
  await another.close();
  await markFinished(page);
  await expect(page.getByText('Not filled in')).toBeVisible();
  await shot('report');
  await page.getByText('All answers').scrollIntoViewIfNeeded();
  await shot('report-tags');
  writeFileSync(`e2e/shots/fields-report-${phoneTest.info().project.name}.pdf`, (await sharePdf(page)).data);

  for (const [i, site] of ['Mill Road', 'Station Kiosk', 'Harbour Street'].entries()) await giveReport(page, { checklist: 'Kitchen round', site, days: i + 1, failed: i === 1 ? [1] : [] });
  await page.goto('/reports?days=30');
  await button('More filters').click();
  await expect(page.getByText('4 reports', { exact: true })).toBeVisible();
  await shot('reports');
  await page.goto('/audits');
  await expect(page.getByText('Shift: Late, Covers served: 112').filter({ visible: true })).toBeVisible();
  await shot('audits');
});

// The pages with figures, each as long as it is.
phoneTest.describe('figures', () => {
  phoneTest.use({ now: monday });

  const press = (page: Page | Locator, name: string | RegExp) => page.getByRole('button', { name, exact: true }).click();
  const whole = async (page: Page, name: string) => {
    await page.evaluate(() => document.fonts.ready);
    await expectNoSidewaysScroll(page);
    await page.screenshot({ path: `e2e/shots/${name}-${phoneTest.info().project.name}.png`, fullPage: true });
  };
  // Only the screen, for what lies over the page.
  const shotOf = async (page: Page, name: string) => {
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({ path: `e2e/shots/${name}-${phoneTest.info().project.name}.png` });
  };
  const paper = async (page: Page, name: string) => writeFileSync(`e2e/shots/${name}-${phoneTest.info().project.name}.pdf`, await page.pdf({ format: 'A4' }));
  const tables = async (page: Page) => {
    for (const table of await page.getByRole('button', { name: 'Table', exact: true }).all()) await table.click();
  };

  phoneTest('pictures of the trends', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    await page.goto('/trends');
    await expect(page.getByText('No audits were finished', { exact: false })).toBeVisible();
    await whole(page, 'trends-empty');
    await addChecklist(page, 'Fire doors', contentOf(['Doors', ask('Do all fire doors shut by themselves?')]));
    await giveReport(page, { checklist: 'Fire doors', on: '2027-01-18' });
    await page.reload();
    await expect(page.getByRole('list', { name: 'This period and the one before' })).toBeVisible();
    await whole(page, 'trends-one-audit');

    const { content } = await someRounds(page);
    await page.reload();
    await expect(page.getByText('Mill Road').filter({ visible: true }).first()).toBeVisible();
    await whole(page, 'trends');
    if (!isPhone(page)) await paper(page, 'trends');
    await tables(page);
    await press(page, 'Audits');
    await whole(page, 'trends-tables');
    if (!isPhone(page)) await paper(page, 'trends-tables');
    const [first] = content.sections[0]!.groups[0]!.questions;
    const again = structuredClone(content);
    again.sections[0]!.groups[0]!.questions[0]!.text = 'Is the fridge at 5 °C or colder?';
    const checklist = await idOfChecklist(page, 'Kitchen round');
    await change(page, checklist, again);
    await giveReport(page, { checklist: 'Kitchen round', site: 'Mill Road', on: '2027-01-15' });
    await page.goto(`/trends/questions/${checklist}/${first!.id}`);
    await expect(page.getByRole('heading', { name: 'How it was worded' })).toBeVisible();
    await whole(page, 'trends-question');
    if (!isPhone(page)) await paper(page, 'trends-question');

    await phone.context!.setOffline(true);
    await press(page, 'Week');
    await expect(page.getByText('The figures did not load')).toBeVisible();
    await whole(page, 'trends-offline');
    await phone.context!.setOffline(false);
  });

  phoneTest('pictures of the trends with much data and long names', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    const words = 'Are all of the walk-in fridges, the display cabinets and the drinks coolers at 5 °C or colder, and is each of their door seals clean and whole?';
    await addChecklist(page, longChecklist, contentOf(['Fridges, freezers and cold storage in the kitchen and behind the bar', ...Array.from({ length: 14 }, (_, i) => ask(i === 0 ? words : `Is point ${i + 1} of the cold chain in order?`))]));
    const names = [longSite, ...Array.from({ length: 39 }, (_, i) => `Restaurant and takeaway ${i + 1}`)];
    for (const [i, name] of names.entries()) {
      await put(page, `/api/sites/${newId()}`, { name, code: `RT${i}`, address: '14 Harbour Street' });
      await giveReport(page, { checklist: longChecklist, site: name, on: '2027-01-12', failed: Array.from({ length: i % 15 }, (_, n) => n + 1) });
      if (i % 3 !== 0) await giveReport(page, { checklist: longChecklist, site: name, on: '2026-12-08', failed: Array.from({ length: (i * 7) % 13 }, (_, n) => n + 1) });
    }
    await page.goto('/trends');
    await press(page, 'Show all 40');
    await expect(page.getByRole('list', { name: 'This period and the one before' }).getByRole('listitem')).toHaveCount(40);
    await press(page, 'Show all 14');
    await whole(page, 'trends-much');
    if (!isPhone(page)) await paper(page, 'trends-much');
    await tables(page);
    await whole(page, 'trends-much-tables');
    if (!isPhone(page)) await paper(page, 'trends-much-tables');
  });

  phoneTest('pictures of the overview', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    await page.goto('/overview');
    await expect(page.getByText('No audits were finished yet.', { exact: false })).toBeVisible();
    await whole(page, 'overview-empty');
    await addChecklist(page, 'Fire doors', contentOf(['Doors', ask('Do all fire doors shut by themselves?'), ask('Are the exits free?')]));
    await giveReport(page, { checklist: 'Fire doors', on: '2027-01-15', failed: [2], skipped: [1] });
    await page.reload();
    await expect(page.getByText('Fire doors').filter({ visible: true }).first()).toBeVisible();
    await whole(page, 'overview-one-audit');

    await someRounds(page);
    await giveReport(page, { checklist: 'Kitchen round', site: 'Mill Road', on: '2027-01-08', failed: [3] });
    await giveActions(page, [{ question: 'Is the grease trap empty?', due: -4 }, { question: 'Is the fly screen whole?', due: -1 }], 'Mill Road', { today: monday, checklist: 'Pest control' });
    await addSchedule(page, '2027-01-18', { checklist: 'Fire doors', title: 'Doors each day' });
    await expect.poll(async () => (await get<unknown[]>(page, '/api/schedule/next')).length).toBe(5);
    await page.reload();
    await expect(page.getByText('4 days late')).toBeVisible();
    await whole(page, 'overview');
    if (!isPhone(page)) await paper(page, 'overview');
    await phone.context!.setOffline(true);
    await page.getByRole('link', { name: 'See trends' }).click();
    await expect(page.getByText('The figures did not load')).toBeVisible();
    await page.goBack();
    await expect(page.getByText('The figures did not load')).toBeVisible();
    await whole(page, 'overview-offline');
    await phone.context!.setOffline(false);
  });

  phoneTest('pictures of the overview with much data and long names', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    const words = 'Are all of the walk-in fridges, the display cabinets and the drinks coolers at 5 °C or colder, and is each of their door seals clean and whole?';
    const names = [longChecklist, 'Food safety at the counter', 'Fire doors', 'Pest control', 'Opening', 'Closing', 'Deliveries and cold storage', 'Staff rooms'];
    for (const name of names) await addChecklist(page, name, contentOf(['Kitchen', ...Array.from({ length: 5 }, (_, i) => ask(i === 0 ? words : `Is point ${i + 1} in order?`))]));
    const sites = [longSite, ...Array.from({ length: 23 }, (_, i) => `Restaurant and takeaway ${i + 1}`)];
    for (const [i, site] of sites.entries()) {
      await put(page, `/api/sites/${newId()}`, { name: site, code: `RT${i}`, address: '14 Harbour Street' });
      for (const [n, checklist] of names.entries()) {
        if ((i + n) % 5 === 4) continue;
        const failed = Array.from({ length: (i * 3 + n) % 5 }, (_, q) => q + 1);
        await giveReport(page, { checklist, site, on: '2027-01-12', failed, skipped: n === 2 ? [5] : [] });
        if (n === 0 && i < 8) for (const on of ['2026-12-02', '2026-12-09', '2026-12-16']) await giveReport(page, { checklist, site, on, failed });
      }
    }
    await giveActions(page, Array.from({ length: 7 }, (_, i) => ({ question: i === 0 ? `This year, too: ${words}` : `Is part ${i} of the yearly work done?`, due: -20 + i })), longSite, { today: monday, checklist: 'Yearly' });
    await page.goto('/overview');
    await expect(page.getByRole('button', { name: '3 more checklists' })).toBeVisible();
    await whole(page, 'overview-much');
    if (!isPhone(page)) await paper(page, 'overview-much');
    await press(page, '3 more checklists');
    await expect(page.getByRole('dialog').getByRole('checkbox')).toHaveCount(9);
    await page.screenshot({ path: `e2e/shots/overview-checklists-${phoneTest.info().project.name}.png` });
    await page.goto('/overview/repeats');
    await expect(page.getByRole('table', { name: 'Repeat failures' })).toBeVisible();
    await whole(page, 'overview-repeats');
  });

  phoneTest('pictures of the insights', async ({ phone }) => {
    phoneTest.skip(phoneTest.info().project.name !== 'chromium-390', 'only on a phone');
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    // The page scrolls inside its frame: a long screen shows all of it.
    const long = async (name: string, height: number) => {
      await page.setViewportSize({ width: 390, height });
      await whole(page, name);
      await page.setViewportSize({ width: 390, height: 844 });
    };
    const heading = page.getByRole('heading', { name: 'Average score by site' });
    await page.goto('/insights');
    await expect(page.getByText('No audits were finished from', { exact: false })).toBeVisible();
    await whole(page, 'insights-empty');
    await addChecklist(page, 'Fire doors', contentOf(['Doors', ask('Do all fire doors shut by themselves?'), ask('Are the exits free?')]));
    await giveReport(page, { checklist: 'Fire doors', on: '2027-01-15', failed: [2] });
    await page.reload();
    await expect(heading).toBeVisible();
    await whole(page, 'insights-one-audit');

    await someRounds(page);
    await giveActions(page, [{ question: 'Is the grease trap empty?', due: -4 }, { question: 'Is the fly screen whole?', due: 3 }], 'Mill Road', { today: monday, checklist: 'Pest control' });
    await page.reload();
    await expect(page.getByRole('link', { name: 'Overdue actions' })).toBeVisible();
    await long('insights', 1200);
    await tables(page);
    await long('insights-table', 1200);
    await phone.context!.setOffline(true);
    await page.goto('/insights');
    await expect(page.getByText('These are the last figures that this phone loaded.', { exact: false })).toBeVisible();
    await whole(page, 'insights-offline');
    await phone.context!.setOffline(false);

    const words = 'Are all of the walk-in fridges, the display cabinets and the drinks coolers at 5 °C or colder, and is each of their door seals clean and whole?';
    await addChecklist(page, longChecklist, contentOf(['Kitchen', ...Array.from({ length: 8 }, (_, i) => ask(i === 0 ? words : `Is point ${i + 1} in order?`))]));
    for (const [i, name] of [longSite, ...Array.from({ length: 24 }, (_, i) => `Restaurant and takeaway ${i + 1}`)].entries()) {
      await put(page, `/api/sites/${newId()}`, { name, code: `RT${i}`, address: '14 Harbour Street' });
      await giveReport(page, { checklist: longChecklist, site: name, on: '2027-01-12', failed: Array.from({ length: 8 - (i % 9) }, (_, n) => n + 1) });
      if (i % 3 !== 0) await giveReport(page, { checklist: longChecklist, site: name, on: '2026-12-08', failed: Array.from({ length: (i * 7) % 8 }, (_, n) => n + 1) });
    }
    await page.goto('/insights');
    await expect(page.getByText(longSite)).toBeVisible();
    await long('insights-much', 1500);
    await page.getByRole('button', { name: /^Show all/ }).click();
    await expect(page.getByText('Restaurant and takeaway 24')).toBeVisible();
    await tables(page);
    await long('insights-much-table', 3400);
  });

  phoneTest('pictures of the photos', async ({ phone }) => {
    phoneTest.slow();
    const page = await phone.open();
    await signIn(page);
    const tiles = page.getByRole('main').getByRole('listitem').getByRole('button');
    const loaded = () => expect.poll(() => page.locator('main img, dialog img').evaluateAll((all) => all.every((image) => (image as HTMLImageElement).complete && (image as HTMLImageElement).naturalWidth > 0))).toBe(true);
    await page.goto('/photos');
    await expect(page.getByText('No photos yet.', { exact: false })).toBeVisible();
    await whole(page, 'photos-empty');
    await addChecklist(page, 'Kitchen round', contentOf(['Kitchen', ask('Is the fridge cold?'), ask('Is the floor dry?'), ask('Is the ice clean?')]));
    const [warm, cold] = [await fridge(page, '9 °C', 800, 600), await fridge(page, '3 °C', 800, 600)];
    await giveReport(page, {
      checklist: 'Kitchen round',
      on: '2027-01-18',
      failed: [1],
      comment: 'The door did not close, so the air in it was too warm.',
      photos: [
        { of: 1, photo: warm, marks: [{ kind: 'arrow', colour: 'red', points: [[620, 420], [430, 180]], text: '' }, { kind: 'text', colour: 'red', points: [[600, 480]], text: 'Too warm' }] },
        { of: 2, photo: cold },
      ],
    });
    await page.reload();
    await expect(tiles).toHaveCount(2);
    await loaded();
    await whole(page, 'photos-one-audit');
    for (const [site, on] of [['Mill Road', '2027-01-18'], ['Harbour Street', '2027-01-12'], ['Mill Road', '2027-01-05']] as const) {
      await giveReport(page, { checklist: 'Kitchen round', site, on, failed: [3], photo: warm, photos: [1, 1, 2].map((of) => ({ of, photo: cold })) });
    }
    await page.reload();
    // Only the ones near the screen are in the page.
    await expect(page.getByText('14 photos', { exact: true })).toBeVisible();
    await expect.poll(() => tiles.count()).toBeGreaterThan(5);
    await loaded();
    await whole(page, 'photos-page');
    for (const tick of (await page.getByRole('checkbox', { name: /^Select the photo/ }).all()).slice(0, 3)) await tick.check();
    await whole(page, 'photos-selected');
    await press(page, 'Download');
    await expect(page.getByText('3 photos in one file')).toBeVisible({ timeout: 30_000 });
    await whole(page, 'photos-file');
    await press(page.getByRole('region', { name: 'Your files' }), 'Remove');
    await tiles.first().click();
    await loaded();
    await shotOf(page, 'photos-opened');
    await press(page, 'Close');
    await phone.context!.setOffline(true);
    await page.getByRole('checkbox', { name: 'Failed only' }).click();
    await expect(page.getByText('These photos did not load.', { exact: false })).toBeVisible();
    await whole(page, 'photos-offline');
    await phone.context!.setOffline(false);
  });

  phoneTest('pictures of the photos with long names', async ({ phone }) => {
    const page = await phone.open();
    await signIn(page);
    const words = 'Are all of the walk-in fridges, the display cabinets and the drinks coolers at 5 °C or colder, and is each of their door seals clean and whole?';
    await addChecklist(page, longChecklist, contentOf(['Fridges, freezers and cold storage in the kitchen and behind the bar', ask(words), ask('Is it dry?')]));
    await put(page, `/api/sites/${newId()}`, { name: longSite, code: 'LONG', address: '14 Harbour Street' });
    const comment = 'The seal of the second fridge is torn on the hinge side. The team put the milk into the cold room and called the supplier, who comes on Tuesday morning between eight and ten.';
    await giveReport(page, { checklist: longChecklist, site: longSite, on: '2027-01-18', failed: [1], comment, photo: await fridge(page, '9 °C', 800, 600), photos: [{ of: 2, photo: await fridge(page, '3 °C', 800, 600) }] });
    await page.goto('/photos');
    const first = page.getByRole('button', { name: words }).first();
    await expect(first).toBeVisible();
    await expect.poll(() => first.locator('img').evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth)).toBeGreaterThan(0);
    await whole(page, 'photos-long');
    await first.click();
    await expect.poll(() => page.getByRole('dialog').locator('img').evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth)).toBe(800);
    await shotOf(page, 'photos-long-opened');
  });
});

phoneTest.describe('messages', () => {
  const day = '2027-01-18';
  phoneTest.use({ now: new Date(`${day}T09:30:00Z`) });

  const press = (page: Page | Locator, name: string | RegExp) => page.getByRole('button', { name, exact: true }).click();
  const whole = async (page: Page, name: string) => {
    await page.evaluate(() => document.fonts.ready);
    await expectNoSidewaysScroll(page);
    await page.screenshot({ path: `e2e/shots/messages-${name}-${phoneTest.info().project.name}.png`, fullPage: true });
  };
  const open = (page: Page, title: string) => page.getByRole('rowheader', { name: new RegExp(`^${title}`) }).getByRole('button').click();

  phoneTest('pictures of messages', async ({ server, phone, other }) => {
    phoneTest.slow();
    server.addPerson(ben);
    let page = await phone.open('/messages/write');
    await signIn(page);
    await expect(page.getByText('No messages yet.')).toBeVisible();
    await whole(page, 'empty');
    await press(page, 'New message');
    await page.getByLabel('Start date').fill('');
    await page.getByLabel('End date').fill('');
    await page.getByLabel('Start time').fill('');
    await press(page, 'Publish');
    await expect(page.getByText('Write the message.')).toBeVisible();
    await whole(page, 'errors');

    await page.getByLabel('Start date').fill(day);
    await page.getByLabel('End date').fill('2027-01-22');
    await page.getByLabel('Start time').fill('08:00');
    await page.getByRole('textbox', { name: 'Title' }).fill('Deliveries through the back door');
    await page.getByRole('textbox', { name: 'Message' }).fill('From today every delivery comes through the back door.\n\nCheck the seal and the temperature before you sign for it. Ask Amara when something is not clear.');
    await page.getByRole('group', { name: 'Send to' }).getByRole('button', { name: 'Sites' }).click();
    await pick(page, 'Sites', 'Mill Road').click();
    await expect(page.getByText('Goes to nobody')).toBeVisible();
    await whole(page, 'sites');
    await page.getByRole('group', { name: 'Send to' }).getByRole('button', { name: 'People' }).click();
    for (const name of ['Ben Hale', 'Tom Lindqvist', 'Priya Nair']) await pick(page, 'People', name).click();
    await page.getByRole('checkbox', { name: /^Must confirm/ }).check();
    await expect(page.getByText('Goes to 3 people')).toBeVisible();
    await whole(page, 'people');
    await press(page, 'Preview');
    await expect(page.getByRole('region', { name: 'Preview' })).toBeVisible();
    await whole(page, 'preview');
    await press(page, 'Save as draft');
    await expect(page.getByText('Draft saved.')).toBeVisible();
    await whole(page, 'draft-saved');
    await open(page, 'Deliveries');
    await expect(page.getByText('Goes to 3 people')).toBeVisible();
    await whole(page, 'draft');
    await press(page, 'Publish');
    await expect(page.getByText(/is published, to 3 people/)).toBeVisible();

    await tell(page, { to: ['Ben Hale', 'Amara Osei'], frequency: 'daily', title: 'Wash your hands', text: 'Before every shift, for 20 seconds.', startTime: '07:30', endOn: '2027-01-31' }, day);
    await tell(page, { to: ['Ben Hale'], title: 'New rota', text: 'The rota for February is on the board.', startTime: '09:15' }, day);
    await tell(page, { to: ['Ben Hale', 'Joel Marsh'], title: 'Kiosk closed on Friday', text: 'The kiosk stays shut this Friday.', startOn: '2027-01-20', startTime: '08:00' }, day);

    const theirs = await other.open();
    await signIn(theirs, ben);
    await expect(theirs.getByRole('link', { name: /^Please confirm/ })).toBeVisible();
    await whole(theirs, 'today');
    await theirs.goto('/messages');
    await expect(theirs.getByRole('button', { name: /^Unread: Deliveries/ })).toBeVisible();
    await whole(theirs, 'phone');
    await installed(theirs);
    await theirs.getByRole('button', { name: /New rota/ }).click();
    await theirs.getByRole('button', { name: /Wash your hands/ }).click();
    await theirs.getByRole('button', { name: /Deliveries/ }).click();
    await expect(theirs.getByRole('button', { name: 'I have read this' })).toBeVisible();
    await expect.poll(() => kept(theirs, 'outbox')).toEqual([0]);
    await whole(theirs, 'to-confirm');
    await other.context!.setOffline(true);
    await press(theirs, 'I have read this');
    await expect(theirs.getByText('It is saved here and sent when there is a signal.')).toBeVisible();
    await whole(theirs, 'confirmed-offline');
    await other.context!.setOffline(false);
    await signal(theirs);
    await expect.poll(() => kept(theirs, 'outbox')).toEqual([0]);

    await page.reload();
    await expect(page.getByRole('rowheader', { name: /^Deliveries/ })).toBeVisible();
    await whole(page, 'list');
    await open(page, 'Deliveries');
    await expect(page.getByText('Read by 1 of 3, confirmed by 1')).toBeVisible();
    await whole(page, 'running');
    await press(page, 'Remind 2 people');
    await expect(page.getByRole('dialog')).toBeVisible();
    await page.screenshot({ path: `e2e/shots/messages-remind-${phoneTest.info().project.name}.png` });
    await press(page, 'Cancel');
    await press(page, 'Stop it');
    await press(page, 'Stop message');
    await expect(page.getByText('The message is stopped.')).toBeVisible();
    await whole(page, 'stopped');

    await phone.close();
    await other.close();
    await server.stop();
    server.now = phone.now = new Date('2027-01-20T10:00:00Z');
    await server.start();
    page = await phone.open('/messages/write');
    await open(page, 'Wash your hands');
    await press(page, 'Earlier day');
    await press(page, 'Earlier day');
    await expect(page.getByText('Mon 18 January', { exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Read by 1 of 2', exact: true })).toBeVisible();
    await whole(page, 'daily');
  });

  phoneTest('pictures of emails that failed', async ({ server, phone, mail }) => {
    server.addPerson(ben);
    let page = await phone.open();
    await signIn(page);
    await put(page, '/api/connections/mail', mail.settings);
    const { people } = await get<Bootstrap>(page, '/api/bootstrap');
    await addSchedule(page, day, { title: 'Round at Mill Road', checklist: 'Opening checks', sites: ['Mill Road'], peopleIds: ['Amara Osei', 'Ben Hale'].map((name) => people.find((one) => one.name === name)!.id), finishBy: '12:00', warns: true, warnNumber: 1 });
    await planned(page, 15);
    await phone.close();
    await server.stop();
    mail.refuses.add(ownerEmail);
    mail.refuses.add(ben);
    server.now = phone.now = new Date(`${day}T11:00:10Z`);
    await server.start();
    page = await phone.open('/schedule');
    const failed = page.getByRole('region', { name: 'Emails that could not be sent' });
    await expect(async () => {
      await page.reload();
      await expect(failed).toContainText('2 reminder emails could not be sent', { timeout: 1000 });
    }).toPass();
    await whole(page, 'failed-schedule');
    await press(failed, 'Show');
    await expect(failed.getByRole('listitem')).toHaveCount(2);
    await whole(page, 'failed-open');
    await page.goto('/report-design?part=email');
    await expect(failed).toBeVisible();
    await whole(page, 'failed-delivery');
  });

  phoneTest('pictures of the tags of a person, and of text twice the size', async ({ phone }) => {
    const page = await phone.open('/people');
    await signIn(page);
    await put(page, `/api/setup/tags/${newId()}`, { name: 'Training', description: 'What people have learned', shownOn: 'people', active: true, tags: ['First aid', 'Fire safety'].map((name) => ({ id: newId(), name, archived: false })) });
    await page.reload();
    await press(page, 'Add person');
    await press(page, 'Change tags');
    await pick(page, 'Training', 'First aid').click();
    await whole(page, 'person-tags');
    await setText(page, 200);
    await page.goto('/messages/write');
    await expect(page.getByText('No messages yet.')).toBeVisible();
    await press(page, 'New message');
    await whole(page, 'large-text');
  });
});
