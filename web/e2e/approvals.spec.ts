import type { Page } from '@playwright/test';
import type { Approving, AuditList, DisablePerson, PeopleList } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, question, sharePdf, sign, signIn, startAudit } from './app';
import { approveLink, decide, finishAudit, rule } from './approving';
import { actionOf, addFixer, dayFromNow, get, giveActions, linkIn, mailsTo, put, subjectOf } from './given';
import { pdfText } from './pdf';
import { installed, kept, signal, test, type Phone } from './phone';
import { addPhotos, fridge } from './pictures';
import type { OwnServer } from './server';

// Rules about who approves, and audits and fixes that wait for a yes, each time with a server and browsers of its own.

const tom = 'tom@northside.example';
const priya = 'priya@northside.example';

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const choose = (page: Page, name: string, option: string) => page.getByRole('combobox', { name, exact: true }).selectOption({ label: option });
const pick = (page: Page, group: string, name: string) => page.getByRole('group', { name: group, exact: true }).getByRole('button', { name, exact: true }).click();
const row = (page: Page, name: string, where: string) => page.getByRole('row').filter({ has: page.getByRole('rowheader', { name: new RegExp(`^${name}`) }) }).filter({ hasText: where });

test('makes a rule for audits, and says when a more exact one counts instead', async ({ phone, server }) => {
  server.makeAdmin(tom);
  const page = await phone.open('/rules/audits');
  await signIn(page);
  await expect(page.getByText('No approval rules yet.')).toBeVisible();

  await button(page, 'Add approval rule').click();
  await expect(page.getByText('Choose who approves to see here what this rule does.')).toBeVisible();
  await button(page, 'Save').click();
  await expect(page.getByText('Choose who approves.', { exact: true })).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Approver', exact: true })).toBeFocused();

  await choose(page, 'Approver', 'Tom Lindqvist');
  await expect(page.getByText('Every audit at all sites needs Tom Lindqvist, and Amara Osei when Tom Lindqvist did the audit.')).toBeVisible();
  await pick(page, 'Checklists', 'Food safety');
  await pick(page, 'Sites', 'Harbour Street');
  await pick(page, 'Sites', 'Mill Road');
  await page.getByRole('checkbox', { name: /^Signature required/ }).check();
  await expect(page.getByText('Food safety at Harbour Street and Mill Road needs Tom Lindqvist, and Amara Osei when Tom Lindqvist did the audit. Whoever approves it signs.')).toBeVisible();
  await expectNoSidewaysScroll(page);
  await button(page, 'Save').click();
  await expect(page.getByText('The rule for Food safety at Harbour Street and Mill Road is saved.', { exact: true })).toBeVisible();
  await expect(row(page, 'Food safety', 'Harbour Street and Mill Road')).toContainText('Tom Lindqvist');

  // This one is for more, so the one before counts where both fit.
  await button(page, 'Add approval rule').click();
  await choose(page, 'Approver', 'Amara Osei, the owner');
  await expect(page.getByText(/^Where both fit, another rule counts instead of this one: Food safety at Harbour Street and Mill Road\./)).toBeVisible();
  await expect(page.getByText('Every audit at all sites needs Amara Osei, and somebody else who may approve there when Amara Osei did the audit.')).toBeVisible();
  await button(page, 'Save').click();
  await expect(page.getByText('The rule for Every checklist at all sites is saved.', { exact: true })).toBeVisible();

  // The same again is newer, and leaves nothing for the first.
  await button(page, 'Add approval rule').click();
  await choose(page, 'Approver', 'Amara Osei, the owner');
  await expect(page.getByText(/^Where both fit, another rule counts/)).toBeVisible();
  await button(page, 'Save').click();
  await expect(row(page, 'Every checklist', 'Every site')).toHaveCount(2);
  await row(page, 'Every checklist', 'Every site').last().getByRole('button').click();
  await expect(page.getByText(/^This rule does nothing as it is, because other rules count instead of it everywhere/)).toBeVisible();
  await button(page, 'Archive this rule').click();
  await page.getByRole('dialog').getByRole('button', { name: /^Archive/ }).click();
  await expect(page.getByText('The rule for Every checklist at all sites is archived.', { exact: true })).toBeVisible();
  await expect(row(page, 'Every checklist', 'Every site')).toHaveCount(1);

  // Rules for fixes stand on a page of their own.
  await page.getByRole('link', { name: 'Fixes', exact: true }).click();
  await expect(page.getByText('No approval rules yet.')).toBeVisible();
});

const emails = (page: Page) => page.getByRole('region', { name: 'Report by email' });
const pdfs = (folder: string) => ['tom', 'office'].flatMap((name) => mailsTo(folder, `${name}@northside.example`)).filter(({ pdf }) => pdf);

test('keeps a report back until somebody approves the audit from the email, with a signature', async ({ phone, other, server }) => {
  server.makeAdmin(tom);
  const page = await phone.open();
  await signIn(page);
  await rule(page, { signature: true }, 'Opening checks');
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answer(page, 1, 11, 'Pass');
  await answer(page, 12, 12, 'Fail');
  await finishAudit(page);
  await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();
  await expect(page.getByText('The report goes out when the audit is approved, not before.')).toBeVisible();
  await button(page, 'Send to 2 people once approved').click();
  await expect(emails(page)).toContainText('It goes out when the audit is approved.');
  await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Approve or send back' })).toHaveCount(0);
  // The words hang beside the icon, also those that go on in a second line.
  const status = page.getByRole('main').locator('dd').filter({ hasText: 'Waiting for approval by Tom Lindqvist' });
  const [icon, words] = [(await status.locator('svg').boundingBox())!, (await status.getByText('Waiting for approval').boundingBox())!];
  expect(words.x).toBeGreaterThanOrEqual(icon.x + icon.width);
  const waiting = pdfText((await sharePdf(page)).data);
  for (const text of waiting) expect(text).toContain('Waiting for approval');

  // The one who is asked gets a link for this audit, and nobody gets the report.
  await expect.poll(() => mailsTo(server.folder, tom).length).toBe(1);
  const [asked] = mailsTo(server.folder, tom);
  expect(subjectOf(asked!)).toMatch(/^Approve: Opening checks, Harbour Street/);
  expect(asked!.pdf).toBeNull();
  const link = approveLink(asked!);

  const theirs = await other.open(link);
  await expect(theirs.getByRole('heading', { level: 1, name: 'Approve audit' })).toBeVisible();
  await expect(theirs).toHaveURL(`${server.url}/approve/${id}`);
  await expect(theirs.getByText('From email')).toBeVisible();
  await expect(theirs.getByRole('link')).toHaveCount(0);
  await expect(button(theirs, 'Sign to approve')).toBeDisabled();
  await expectNoSidewaysScroll(theirs);
  // The whole report opens in the same page, and what was entered is still there after it.
  await sign(theirs);
  await expect(theirs.getByText('Next: the report goes to 2 people at once, and Amara Osei gets an email about it. An email cannot be taken back.')).toBeVisible();
  await button(theirs, 'Open the full report').click();
  await expect(theirs.getByRole('heading', { name: 'All answers' })).toBeVisible();
  await expectNoSidewaysScroll(theirs);
  await theirs.goBack();
  // The link opens nothing else.
  for (const path of ['/api/bootstrap', `/api/audits/${id}`, `/api/audits/${id}/report.pdf`, '/api/actions?tab=open&mine=0']) expect((await theirs.request.get(path)).status(), path).toBe(401);
  await button(theirs, 'Approve and send to 2 people').click();
  await expect(theirs.getByRole('status')).toHaveText('Approved and signed by you. The report is on its way to 2 people.');
  await expect.poll(() => pdfs(server.folder).length).toBeGreaterThan(0);
  const [sent] = pdfs(server.folder);
  const text = pdfText(sent!.pdf!).join(' ');
  expect(text).toContain('Approved by Tom Lindqvist');
  expect(text).not.toContain('Waiting for approval');
  expect(sent!.head).toMatch(/^To: <?tom@northside\.example>?$/m);
  await expect.poll(() => mailsTo(server.folder, 'owner@northside.example').map(subjectOf)).toEqual(['Approved: Opening checks, Harbour Street']);

  // The link has ended with that, also when it is opened again.
  await theirs.goto(link);
  await expect(theirs.getByText('This audit is decided')).toBeVisible();
  await expect(theirs.getByText(/^Tom Lindqvist approved this audit on /)).toBeVisible();
  await theirs.reload();
  await expect(theirs.getByText('This audit is decided')).toBeVisible();
  await page.reload();
  await expect(page.getByText(/^Approved by Tom Lindqvist, /)).toBeVisible();
  await expect(page.getByRole('img', { name: 'Signature of Tom Lindqvist' })).toBeVisible();
  await expect(emails(page)).toContainText('Saved as a file');
});

test('shows on the page of a link what was decided, and asks the server for nothing that has ended', async ({ phone, other, server }) => {
  server.makeAdmin(tom);
  const page = await phone.open();
  await signIn(page);
  await rule(page, {}, 'Opening checks');
  await startAudit(page, 'Opening checks');
  await question(page, 1).getByRole('button', { name: 'Fail', exact: true }).click();
  await addPhotos(page, 1, { name: 'Fridge.jpg', body: await fridge(page, '11 °C', 800, 600) });
  await answer(page, 2, 12, 'Pass');
  await finishAudit(page);
  await expect.poll(() => mailsTo(server.folder, tom).length).toBe(1);
  const link = approveLink(mailsTo(server.folder, tom)[0]!);

  // The same link in two windows, each of them back from the whole report.
  const first = await other.open(link);
  const second = await other.another(link);
  const refused: string[] = [];
  for (const theirs of [first, second]) {
    theirs.on('response', (response) => {
      if (response.status() >= 400) refused.push(`${response.request().method()} ${new URL(response.url()).pathname}`);
    });
    await button(theirs, 'Open the full report').click();
    await expect(theirs.getByRole('heading', { name: 'All answers' })).toBeVisible();
    await theirs.goBack();
    await theirs.getByRole('button', { name: 'Photo of question 1' }).click();
    await theirs.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
  }
  const over = async (theirs: Page, said: string | RegExp) => {
    await expect(theirs.getByRole('status')).toHaveText(said);
    await expect(theirs.getByRole('button')).toHaveCount(0);
    for (const move of ['goForward', 'goBack', 'goForward'] as const) {
      await theirs[move]();
      await expect(theirs).toHaveURL(move === 'goForward' ? /\?report$/ : /\/approve\/[\w-]+$/);
      await expect(theirs.getByRole('status')).toHaveText(said);
      await expect(theirs.getByRole('heading', { level: 1, name: 'Approve audit' })).toBeVisible();
      await expect(theirs.getByRole('heading', { name: 'All answers' })).toHaveCount(0);
    }
  };
  await button(first, 'Approve audit').click();
  await over(first, 'Approved by you.');
  expect(refused).toEqual([]);

  // The other window hears of it only when it decides, which is the one request that is refused.
  await button(second, 'Send back').click();
  await second.getByRole('textbox', { name: 'Comment' }).fill('Not yet.');
  await button(second, 'Send back to Amara Osei').click();
  await over(second, /^Tom Lindqvist approved this audit on .+\.$/);
  expect(refused).toEqual([expect.stringMatching(/^PUT .+\/approvals\/1$/)]);
  await first.reload();
  await expect(first.getByText('This audit is decided')).toBeVisible();
});

test('sends an audit back, which is corrected with no signal, finished again and approved in the app', async ({ phone, other, server }) => {
  server.makeAdmin(tom);
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  await rule(page, {}, 'Opening checks');
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await question(page, 1).getByRole('button', { name: 'Fail', exact: true }).click();
  await addPhotos(page, 1, { name: 'Fridge.jpg', body: await fridge(page, '11 °C', 800, 600) });
  await answer(page, 2, 12, 'Pass');
  await finishAudit(page);
  await button(page, 'Send to 2 people once approved').click();
  await expect(emails(page)).toContainText('It goes out when the audit is approved.');

  // Tom looks at it in the app and sends it back.
  const theirs = await other.open(`/audits/${id}/report`);
  await signIn(theirs, tom);
  await theirs.getByRole('link', { name: 'Approve or send back' }).click();
  await button(theirs, 'Send back').click();
  await expect(button(theirs, 'Write a comment first')).toBeDisabled();
  await theirs.getByRole('textbox', { name: 'Comment' }).fill('The fridge reads 4 °C now.\nPlease look again.');
  await expectNoSidewaysScroll(theirs);
  await button(theirs, 'Send back to Amara Osei').click();
  await expect(theirs.getByRole('status')).toHaveText('Sent back to Amara Osei with your comment.');
  await expect.poll(() => mailsTo(server.folder, 'owner@northside.example').map(subjectOf)).toEqual(['Sent back: Opening checks, Harbour Street']);

  // It stands first on Today, and once it was opened it is there with no signal too.
  await page.goto('/');
  const first = page.getByRole('main').getByRole('listitem').first();
  await expect(first).toContainText('Sent back');
  await expect(first).toContainText('Tom Lindqvist: The fridge reads 4 °C now.');
  await first.getByRole('link').click();
  await expect(page.getByRole('note', { name: 'Sent back' })).toContainText('Please look again.');
  await expect(question(page, 1).getByRole('button', { name: 'Fail', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await phone.close();
  await server.stop();
  page = await phone.open(`/audits/${id}`);
  await expect(page.getByRole('note', { name: 'Sent back' })).toContainText('Please look again.');
  await expect(question(page, 1).getByRole('button', { name: 'Fail', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await question(page, 1).getByRole('button', { name: 'Pass', exact: true }).click();
  await page.getByRole('button', { name: /^Front of house, 3 of 3 answered/ }).click();
  // The signature of the first time does not count for the second.
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await expect(button(page, 'Clear')).toBeDisabled();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await button(page, 'Mark as finished').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Send report' })).toBeVisible();
  await button(page, 'Send to 2 people').click();
  await expect(page).toHaveURL(/\/report$/);
  expect(pdfs(server.folder)).toEqual([]);

  await server.start();
  await signal(page);
  await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);

  // The version from before is there for who decides, as it was then.
  await theirs.goto('/audits?status=waiting');
  await theirs.getByRole('link', { name: /Opening checks/ }).first().click();
  await theirs.getByRole('link', { name: 'Earlier versions' }).click();
  const versions = theirs.getByRole('region', { name: 'Earlier versions' });
  await expect(versions).toContainText('Sent back by Tom Lindqvist');
  await expect(versions).toBeInViewport();
  await versions.getByRole('link', { name: 'Open this version' }).click();
  await expect(theirs.getByText('11 passed, 1 failed')).toBeVisible();
  await expect(theirs.getByRole('img', { name: 'Photo 1 of question 1', exact: true })).toBeVisible();
  await expect(theirs.getByRole('img', { name: 'Signature of Amara Osei' })).toBeVisible();
  await theirs.getByRole('link', { name: 'Back to the versions' }).click();
  await expect(theirs.getByText('12 passed, none failed')).toBeVisible();
  await button(theirs, 'Approve and send to 2 people').click();
  await expect(theirs.getByRole('status')).toHaveText('Approved by you. The report is on its way to 2 people.');

  // One email, with the second version.
  await expect.poll(() => pdfs(server.folder).length).toBeGreaterThan(0);
  const all = pdfs(server.folder);
  expect(new Set(all.map(({ raw }) => raw)).size).toBe(1);
  expect(pdfText(all[0]!.pdf!).join(' ')).toContain('12 passed, none failed');
  expect(all[0]!.text).toContain('The score is 100%.');
});

test('follows what was decided on phones that were away, and opens on another phone with everything in it', async ({ phone, other, server }) => {
  server.makeAdmin(tom);
  const page = await phone.open();
  await signIn(page);
  await installed(page);
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await question(page, 1).getByRole('button', { name: 'Fail', exact: true }).click();
  await addPhotos(page, 1, { name: 'Fridge.jpg', body: await fridge(page, '11 °C', 800, 600) });
  await answer(page, 2, 12, 'Pass');
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);

  // The rule is made while the phone has no signal and finishes the audit, so the phone knows nothing of it.
  await phone.context!.setOffline(true);
  const theirs = await other.open();
  await signIn(theirs, tom);
  await rule(theirs, {}, 'Opening checks');
  await finishAudit(page);
  await button(page, 'Send to 2 people').click();
  await expect(emails(page)).toContainText('Waiting to send');
  await phone.context!.setOffline(false);
  await signal(page);
  await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();
  await expect(emails(page)).toContainText('It goes out when the audit is approved.');

  // Sent back while the phone is away again, and corrected on a second one, which gets everything from the server.
  await phone.context!.setOffline(true);
  await decide(theirs, id, 1, { decision: 'sent_back', comment: 'The photo is blurred.' });
  await other.context!.clearCookies();
  await theirs.goto('/');
  await signIn(theirs);
  await theirs.getByRole('main').getByRole('listitem').first().getByRole('link').click();
  await expect(theirs.getByRole('note', { name: 'Sent back' })).toContainText('The photo is blurred.');
  await expect(question(theirs, 1).getByRole('button', { name: 'Fail', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await theirs.getByRole('button', { name: /^Photo 1 of question 1/ }).click();
  await button(theirs, 'Remove photo').click();
  await theirs.getByRole('dialog').getByRole('button', { name: 'Remove photo' }).click();
  await expect(theirs.getByRole('button', { name: /^Photo 1 of question 1/ })).toHaveCount(0);
  await addPhotos(theirs, 1, { name: 'Sharp.jpg', body: await fridge(theirs, '9 °C', 800, 600) }, { name: 'Door.jpg', body: await fridge(theirs, 'Door', 800, 600) });
  await theirs.getByRole('button', { name: /^Front of house, 3 of 3 answered/ }).click();
  await finishAudit(theirs);
  await expect(theirs.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();

  // The first phone takes that over, and has nothing left to send about its own copy.
  await phone.context!.setOffline(false);
  await page.goto('/');
  await expect.poll(() => kept(page, 'audits', 'outbox')).toEqual([0, 0]);
  await page.goto(`/audits/${id}/report`);
  await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();
  await expect(page.getByRole('img', { name: 'Photo 2 of question 1', exact: true })).toBeVisible();

  // Sent back a second time, it opens there again with the photos of the other phone.
  await other.context!.clearCookies();
  await theirs.goto('/');
  await signIn(theirs, tom);
  await decide(theirs, id, 2, { decision: 'sent_back', comment: 'Nearly.' });
  await expect.poll(() => mailsTo(server.folder, 'owner@northside.example').length).toBe(2);
  const told = mailsTo(server.folder, 'owner@northside.example').find(({ text }) => text.includes('Nearly.'))!;
  await page.goto(/https?:\/\/\S+\/audits\/[\w-]+\/report/.exec(told.text)![0]);
  await page.getByRole('link', { name: 'Correct this audit' }).click();
  await expect(page.getByRole('note', { name: 'Sent back' })).toContainText('Nearly.');
  await expect(page.getByRole('button', { name: /^Photo 2 of question 1/ })).toBeVisible();
  const { versions } = await get<Approving>(theirs, `/api/audits/${id}/approval`);
  expect(versions.map(({ round, comment }) => [round, comment])).toEqual([
    [2, 'Nearly.'],
    [1, 'The photo is blurred.'],
  ]);
  expect(pdfs(server.folder)).toEqual([]);
});

// Opening checks is finished and waits for Tom, who is signed in on the other phone then.
async function finishedForTom(page: Page, other: Phone, server: OwnServer): Promise<{ id: string; theirs: Page }> {
  server.makeAdmin(tom);
  await signIn(page);
  await rule(page, {}, 'Opening checks');
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answer(page, 1, 12, 'Pass');
  await finishAudit(page);
  await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();
  const theirs = await other.open();
  await signIn(theirs, tom);
  return { id, theirs };
}

const onToday = (page: Page) => page.getByRole('main').getByRole('listitem').filter({ hasText: 'Opening checks' });

test('shows at once after signing in again that an audit was sent back meanwhile', async ({ phone, other, server }) => {
  const page = await phone.open();
  const { id, theirs } = await finishedForTom(page, other, server);
  await page.goto('/settings');
  await button(page, 'Sign out').click();
  await expect(page).toHaveURL(/\/sign-in$/);
  await decide(theirs, id, 1, { decision: 'sent_back', comment: 'The fridge reads 4 °C now.' });

  await signIn(page);
  await expect(onToday(page)).toContainText('Sent back');
  await expect(onToday(page)).toContainText('Tom Lindqvist: The fridge reads 4 °C now.');
  await expect(onToday(page)).toHaveCount(1);
  await onToday(page).getByRole('link').click();
  await expect(page.getByRole('note', { name: 'Sent back' })).toContainText('The fridge reads 4 °C now.');
  await question(page, 1).getByRole('button', { name: 'Fail', exact: true }).click();
  await expect(question(page, 1).getByRole('button', { name: 'Fail', exact: true })).toHaveAttribute('aria-pressed', 'true');
});

test('shows at once after signing in again that an audit was approved meanwhile', async ({ phone, other, server }) => {
  const page = await phone.open();
  const { id, theirs } = await finishedForTom(page, other, server);
  await page.goto('/settings');
  await button(page, 'Sign out').click();
  await expect(page).toHaveURL(/\/sign-in$/);
  await decide(theirs, id, 1, { decision: 'approved', comment: '' });

  await signIn(page);
  await expect(onToday(page)).toContainText('Finished');
  await expect(onToday(page)).not.toContainText('Waiting');
  await expect(onToday(page)).toHaveCount(1);
});

test('keeps an audit that is corrected and not sent yet as it is when its auditor signs in again', async ({ phone, other, server }) => {
  const page = await phone.open();
  const { id, theirs } = await finishedForTom(page, other, server);
  await decide(theirs, id, 1, { decision: 'sent_back', comment: 'Please look again.' });
  await page.goto('/');
  await expect(onToday(page)).toContainText('Sent back');
  await onToday(page).getByRole('link').click();
  await question(page, 1).getByRole('button', { name: 'Fail', exact: true }).click();
  await page.getByRole('button', { name: /^Front of house, 3 of 3 answered/ }).click();

  // Each time the app opens it tries once, and hears nothing. All that time the server has the audit as sent back.
  const lost = () => server.next(/^PUT .+\/finish$/, 'stuck');
  let tried = lost();
  await finishAudit(page);
  await tried;
  tried = lost();
  await page.goto('/settings');
  await tried;
  tried = lost();
  await button(page, 'Sign out').click();
  await button(page, 'Sign out anyway').click();
  await expect(page).toHaveURL(/\/sign-in$/);
  await signIn(page);
  await tried;
  await expect(onToday(page)).toContainText('Waiting to send');
  await expect(onToday(page)).toContainText('11 passed, 1 failed');
  await expect(onToday(page)).toHaveCount(1);
  await expect(page.getByText('Sent back')).toHaveCount(0);

  await page.reload();
  await expect(onToday(page)).toContainText('Waiting for approval by Tom Lindqvist');
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
});

test('shows who was first when two people decide, and lets nobody decide about their own', async ({ phone, other, server }) => {
  server.makeAdmin(tom);
  server.makeAdmin(priya);
  const page = await phone.open();
  await signIn(page);
  await rule(page, {}, 'Opening checks');
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answer(page, 1, 12, 'Pass');
  await finishAudit(page);
  await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();

  const theirs = await other.open(`/audits/${id}/approve`);
  await signIn(theirs, priya);
  await expect(button(theirs, 'Approve audit')).toBeVisible();
  await expect.poll(() => mailsTo(server.folder, tom).length).toBe(1);
  // The link is not for whoever else is signed in here.
  const wrong = await other.another(approveLink(mailsTo(server.folder, tom)[0]!));
  await expect(wrong.getByText('This link is for somebody else than the person who is signed in here.', { exact: false })).toBeVisible();
  await wrong.close();

  await page.goto(`/audits/${id}/approve`);
  await expect(page.getByRole('status')).toHaveText('This is your own audit, so somebody else decides about it. Waiting for approval by Tom Lindqvist.');
  await expect(button(page, 'Approve')).toHaveCount(0);

  // Tom approves it by the link in a browser of nobody, while the page of Priya is still open.
  await page.context().clearCookies();
  await page.goto(approveLink(mailsTo(server.folder, tom)[0]!));
  await button(page, 'Approve audit').click();
  await expect(page.getByRole('status')).toHaveText('Approved by you.');
  await button(theirs, 'Send back').click();
  await theirs.getByRole('textbox', { name: 'Comment' }).fill('Not yet.');
  await button(theirs, 'Send back to Amara Osei').click();
  await expect(theirs.getByRole('status')).toHaveText(/^Tom Lindqvist approved this audit on .+\.$/);
  const { report } = await get<Approving>(theirs, `/api/audits/${id}/approval`);
  expect(report.status).toBe('finished');
  expect((await get<AuditList>(theirs, '/api/audits')).waiting).toBe(0);
});

test('asks the owner about their own audit once nobody else may approve it', async ({ phone, server }) => {
  server.makeAdmin(tom);
  const page = await phone.open();
  await signIn(page);
  await rule(page, {}, 'Opening checks');
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answer(page, 1, 12, 'Pass');
  await finishAudit(page);
  await expect(page.getByText('Waiting for approval by Tom Lindqvist')).toBeVisible();
  const [him] = (await get<PeopleList>(page, '/api/people?search=Lindqvist')).people;
  await put(page, `/api/people/${him!.id}/disabled`, { disabled: true, rev: him!.rev + 1 } satisfies DisablePerson);
  await expect.poll(() => mailsTo(server.folder, 'owner@northside.example').map(subjectOf)).toEqual(['Approve: Opening checks, Harbour Street']);

  await page.goto('/audits?status=waiting');
  await page.getByRole('link', { name: /Opening checks/ }).first().click();
  await expect(page.getByText('Waiting for approval by Amara Osei')).toBeVisible();
  await page.getByRole('link', { name: 'Approve or send back' }).click();
  await expect(button(page, 'Approve audit')).toBeVisible();
  await expect(page.getByText('your own audit', { exact: false })).toHaveCount(0);
  // In the app the whole report stays open to them after it.
  await button(page, 'Approve audit').click();
  await expect(page.getByRole('status')).toHaveText('Approved by you.');
  await button(page, 'Open the full report').click();
  await expect(page.getByRole('heading', { name: 'All answers' })).toBeVisible();
  await page.goto(`/audits/${id}/report`);
  await expect(page.getByText(/^Approved by Amara Osei, /)).toBeVisible();
});

test('has the approver of a rule check a fix', async ({ phone, other, server }) => {
  server.makeAdmin(tom);
  const page = await phone.open();
  await signIn(page);
  await addFixer(page, 'Repairs', 'repairs@northside.example');
  await rule(page, { kind: 'actions' });
  const [id] = await giveActions(page, [{ question: 'Does the door close?', text: 'Repair the lock.', to: 'repairs@northside.example' }]);
  await expect.poll(() => mailsTo(server.folder, 'repairs@northside.example').length).toBe(1);

  const fixing = await other.open(linkIn(mailsTo(server.folder, 'repairs@northside.example')[0]!));
  await button(fixing, 'Fixed').click();
  await fixing.getByLabel('Comments').fill('New lock.');
  await fixing.locator('input[type=file]').setInputFiles({ name: 'Lock.jpg', mimeType: 'image/jpeg', buffer: await fridge(fixing, 'Lock', 800, 600) });
  await fixing.getByRole('button', { name: 'Send for approval' }).click();
  await expect(fixing.getByText('Waiting for approval by', { exact: false })).toHaveCount(0);
  await expect.poll(async () => (await actionOf(page, id!)).status).toBe('waiting');
  await expect.poll(() => mailsTo(server.folder, tom).length).toBe(1);
  await page.goto(`/actions/${id}`);
  await expect(page.getByText('Waiting for approval by Tom Lindqvist, with Repairs')).toBeVisible();

  const [asked] = mailsTo(server.folder, tom);
  const address = /https?:\/\/\S+\/actions\/[\w-]+/.exec(asked!.text)![0];
  const theirs = await other.another(address);
  await signIn(theirs, tom);
  await button(theirs, 'Approve').click();
  await expect.poll(async () => (await actionOf(page, id!)).status).toBe('closed');
  expect(dayFromNow(0)).toBe((await actionOf(page, id!)).closedOn);
});
