import type { Browser } from '@playwright/test';
import type { ActionList, SetUp } from '../src/api/types';
import { newId } from '../src/ids';
import { answer, expect, expected, expectNoSidewaysScroll, isPhone, markFinished, question, sharePdf, sign, signIn, startAudit } from './app';
import { actionOf, addFixer, dayFromNow, fix, get, giveActions, linkIn, mailsTo, put, step, subjectOf } from './given';
import { mailFiles } from './mail';
import { pdfText } from './pdf';
import { test } from './phone';
import { addPhotos, fridge } from './pictures';

// An action from the failed answer until it is closed, by somebody with a login and by somebody who has only the
// link in their email. Each test has a server of its own, which keeps its emails as files.

const tom = 'tom@fixers.example';

// A window of somebody else on another device. It notes every address it asks and every error.
async function elsewhere(browser: Browser, baseURL: string) {
  const { viewport, userAgent, hasTouch, isMobile } = test.info().project.use;
  const context = await browser.newContext({ baseURL, locale: 'en-GB', viewport: viewport ?? null, ...(userAgent && { userAgent }), hasTouch: hasTouch ?? false, ...(isMobile && { isMobile }) });
  const page = await context.newPage();
  const asked: { url: string; referrer: string }[] = [];
  const errors: string[] = [];
  page.on('request', (request) => asked.push({ url: request.url(), referrer: request.headers().referer ?? '' }));
  page.on('pageerror', (error) => errors.push(String(error)));
  page.on('console', (message) => message.type() === 'error' && !expected.test(message.text()) && errors.push(message.text()));
  return { context, page, asked, errors };
}

const newest = (folder: string, subject: string) => mailsTo(folder, tom).findLast((mail) => subjectOf(mail).startsWith(subject));

async function linkFrom(folder: string, subject: string): Promise<string> {
  await expect.poll(() => newest(folder, subject), { message: `an email "${subject}"` }).toBeTruthy();
  return linkIn(newest(folder, subject)!);
}

test('an action goes from the failed answer to closed, with a fixer who has only the link', async ({ server, phone, browser }) => {
  test.setTimeout(60_000);
  const owner = await phone.open();
  await signIn(owner);
  await addFixer(owner, 'Tom Lindqvist Refrigeration', tom, true);
  await owner.goto('/');

  await startAudit(owner, 'Opening checks');
  await answer(owner, 1, 1, 'Pass');
  await answer(owner, 2, 2, 'Fail');
  await question(owner, 2).getByLabel('Comment').fill('Only for the report.');
  await addPhotos(owner, 2, { name: 'Door.jpg', body: await fridge(owner, 'Door', 800, 600) });
  await question(owner, 2).getByRole('link', { name: 'Create action' }).click();
  await owner.getByLabel('What needs doing').fill('Put a new lock on the back door.');
  await owner.getByRole('button', { name: 'Outside the team' }).click();
  await owner.getByLabel('Their email').fill(tom);
  await expect(owner.getByText('Tom Lindqvist Refrigeration')).toBeVisible();
  await owner.getByRole('button', { name: 'High' }).click();
  await owner.getByLabel('Due date').fill(dayFromNow(2));
  await owner.getByRole('button', { name: 'Create action' }).click();
  await answer(owner, 3, 12, 'Pass');
  // Nothing of an audit that is not finished.
  expect(((await (await owner.request.get('/api/actions?tab=open')).json()) as ActionList).counts.open).toBe(0);
  expect(mailFiles(server.folder)).toEqual([]);
  await owner.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(owner);
  await owner.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(owner);

  // The fixer, from their email.
  const link = await linkFrom(server.folder, 'Action for you');
  const { page, asked, errors, context } = await elsewhere(browser, server.url);
  await page.goto(link);
  await expect(page.getByRole('heading', { level: 1, name: 'Fix action' })).toBeVisible();
  await expect(page).toHaveURL(/\/fix\/[\w-]+$/);
  await expect(page.getByText('Put a new lock on the back door.')).toBeVisible();
  await expect(page.getByRole('region', { name: 'What is wrong' }).getByRole('img')).toBeVisible();
  await expect(page.locator('body')).not.toContainText(/Only for the report|92|Opening checks|Northside/);
  await expectNoSidewaysScroll(page);

  await page.getByRole('button', { name: 'Ask for more time' }).click();
  await page.getByLabel('New due date').fill(dayFromNow(9));
  await page.getByLabel('Why').fill('The lock has to be ordered.');
  await page.getByRole('button', { name: 'Send request' }).click();
  await expect(page.getByText('You asked for more time')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Ask for more time' })).toHaveCount(0);

  await page.getByRole('button', { name: 'In progress' }).click();
  await page.getByLabel('Comments').fill('The lock is ordered.');
  await page.getByRole('button', { name: 'Save progress' }).click();
  await expect(page.getByRole('heading', { name: 'Status: In progress' })).toBeVisible();
  // Twice at the same place is nothing: the form is empty again.
  await expect(page.getByLabel('Comments')).toHaveValue('');

  // The owner gives another date.
  await owner.goto('/');
  await owner.getByRole('link', { name: 'Actions', exact: true }).click();
  await owner.getByRole('button', { name: /^Open/ }).click();
  await expect(owner.getByText(/Asks for more time/)).toBeVisible();
  await owner.getByRole('link', { name: /^Lights working in every room/ }).click();
  await expect(owner.getByText('The lock has to be ordered.').first()).toBeVisible();
  await owner.getByRole('button', { name: 'Another date' }).click();
  await owner.getByRole('dialog').getByLabel('New due date').fill(dayFromNow(5));
  await owner.getByRole('dialog').getByLabel('Comment').fill('Not longer than that, please.');
  await owner.getByRole('dialog').getByRole('button', { name: 'Give this date' }).click();
  await expect(owner.getByRole('dialog')).toHaveCount(0);

  // The link in the next email opens the same action. The earlier one still works.
  const second = await linkFrom(server.folder, 'New due date');
  expect(second).not.toBe(link);
  await page.goto(second);
  await expect(page.getByText('Not longer than that, please.').first()).toBeVisible();

  // Fixed, with a photo and the day.
  await page.getByRole('button', { name: 'Fixed', exact: true }).click();
  await expect(page.getByLabel('Date fixed')).toHaveValue(dayFromNow(0));
  await page.getByLabel('Comments').fill('New lock is on.');
  await expect(page.getByRole('button', { name: /photo/i }).last()).toBeDisabled();
  await page.locator('input[type=file]').setInputFiles({ name: 'Lock.jpg', mimeType: 'image/jpeg', buffer: await fridge(page, 'Lock', 800, 600) });
  await expect(page.getByRole('img', { name: 'New photo 1', exact: true })).toBeVisible();
  // What is in the form is there after a reload.
  await page.reload();
  await expect(page.getByLabel('Comments')).toHaveValue('New lock is on.');
  await expect(page.getByRole('img', { name: 'New photo 1', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByRole('heading', { name: 'Status: Waiting for approval' })).toBeVisible();
  // Nobody approves their own fix.
  await expect(page.getByRole('button', { name: /Approve|Send back|Open again/ })).toHaveCount(0);

  // Sent back from the list, with what still needs doing. A wide screen has it beside the list.
  await owner.getByRole('link', { name: isPhone(owner) ? 'Back to the actions' : 'Close', exact: true }).click();
  await owner.getByRole('button', { name: /^Waiting/ }).click();
  if (!isPhone(owner)) await owner.getByRole('link', { name: /^Lights working in every room/ }).click();
  await owner.getByRole('button', { name: 'Send back' }).click();
  await owner.getByRole('dialog').getByLabel('What still needs doing').fill('The key is missing.');
  await owner.getByRole('dialog').getByRole('button', { name: 'Send back' }).click();
  if (isPhone(owner)) await expect(owner.getByText(/^Sent back: /)).toBeVisible();
  await expect(owner.getByText('Nothing here right now.')).toBeVisible();

  await page.goto(await linkFrom(server.folder, 'Not done yet'));
  await expect(page.getByRole('region', { name: 'Last answer' })).toContainText('The key is missing.');
  await page.getByRole('button', { name: 'Fixed', exact: true }).click();
  await page.getByLabel('Comments').fill('The key is with the manager.');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByRole('heading', { name: 'Status: Waiting for approval' })).toBeVisible();

  await owner.goto('/actions?show=waiting');
  await owner.getByRole('link', { name: /^Lights working in every room/ }).click();
  await expect(owner.getByText('The key is with the manager.')).toBeVisible();
  await expect(owner.getByRole('img', { name: /Photo of the fix/ }).first()).toBeVisible();
  await owner.getByRole('button', { name: 'Approve' }).click();
  await expect(owner.getByText(/^Closed, with Tom/)).toBeVisible();
  await expect.poll(() => newest(server.folder, 'Closed')).toBeTruthy();

  await page.reload();
  await expect(page.getByText('Closed', { exact: true }).first()).toBeVisible();
  await expect(page.getByLabel('Comments')).toHaveCount(0);

  // The token was in no address, and the page asked for nothing of the app or of another address.
  for (const { url, referrer } of asked) {
    expect(new URL(url).origin).toBe(server.url);
    expect(url.replace(/#.*/, '')).not.toContain(link.split('#')[1]!);
    // A font says which style sheet asked for it. Nothing says which page.
    expect(referrer).not.toContain('/fix');
  }
  const scripts = new Set(asked.flatMap(({ url }) => /assets\/([\w]+)-[\w-]+\.js$/.exec(url)?.[1] ?? []));
  for (const name of ['index', 'steps', 'Builder']) expect([...scripts]).not.toContain(name);
  expect(asked.filter(({ url }) => /\/sw\.js/.test(url))).toEqual([]);
  expect(errors).toEqual([]);
  await context.close();
});

test('a link beside a login, with long names, until somebody else gets the action', async ({ server, phone }) => {
  const site = 'Llanfairpwllgwyngyll Harbour Street Central Kitchen and Conference Rooms';
  const question = 'Is the emergency exit beside the walk-in refrigerator free of boxes, trolleys, cleaning materials and anything else that somebody could fall over?';
  const owner = await phone.open();
  await signIn(owner);
  await put(owner, `/api/sites/${newId()}`, { name: site, code: 'LHS', address: '1 Station Road' });
  await addFixer(owner, 'Wolfeschlegelsteinhausenbergerdorff Refrigeration and Air Conditioning Services', tom);
  const [id] = await giveActions(owner, [{ question, text: `${'Clear the way to the exit. '.repeat(8)}See https://example.com/${'long'.repeat(20)}`, to: tom }], site);
  const link = await linkFrom(server.folder, 'Action for you');
  const openOfTom = async () => (await get<SetUp>(owner, '/api/setup')).fixers.find(({ shownEmail }) => shownEmail === tom)!.openActions;
  expect(await openOfTom()).toBe(1);

  for (const show of ['open', 'overdue']) {
    await owner.goto(`/actions?show=${show}`);
    await expect(owner.getByRole('button', { name: /^Open/ })).toContainText('1');
    await expectNoSidewaysScroll(owner);
  }
  await owner.goto(`/actions/${id}`);
  await expect(owner.getByRole('heading', { name: question })).toBeVisible();
  await expectNoSidewaysScroll(owner);

  // In the browser of somebody who is signed in, who stays so.
  const page = await phone.another(link);
  await expect(page.getByRole('heading', { name: question })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Give it to somebody else' })).toHaveCount(0);
  await expectNoSidewaysScroll(page);
  await owner.reload();
  await expect(owner.getByRole('button', { name: 'Give it to somebody else' })).toBeVisible();

  // Somebody was faster: the page says so, shows how it is now, and keeps what was typed.
  await page.getByRole('button', { name: 'In progress' }).click();
  await page.getByLabel('Comments').fill('Half of the boxes are gone.');
  await step(owner, id!, { step: 'comment', text: 'The boxes belong in the cellar.' });
  await page.getByRole('button', { name: 'Save progress' }).click();
  await expect(page.getByText(/^Somebody changed this action in the meantime/)).toBeInViewport();
  await expect(page.getByText('The boxes belong in the cellar.')).toBeVisible();
  await expect(page.getByLabel('Comments')).toHaveValue('Half of the boxes are gone.');

  // The link ends with it, also in a window that shows the action.
  await step(owner, id!, { step: 'fixer', fixerEmail: 'other@fixers.example' });
  await page.getByRole('button', { name: 'Save progress' }).click();
  await expect(page.getByText(/^This link does not work any more/)).toBeInViewport();
  expect((await actionOf(owner, id!)).status).toBe('open');
  expect(await openOfTom()).toBe(0);
  for (const wrong of [link, `${server.url}/fix#${'x'.repeat(43)}`, `${server.url}/fix`]) {
    await page.goto('about:blank');
    await page.goto(wrong);
    await expect(page.getByText('This link cannot be opened')).toBeVisible();
    await expect(page.getByText('This link does not work any more. Ask the person who gave you the action for a new one.')).toBeVisible();
    await expect(page).toHaveURL(`${server.url}/fix`);
  }
  await expectNoSidewaysScroll(page);
});

test('a step whose answer is lost counts once, and leaves the form of the link', async ({ server, phone, browser }) => {
  const owner = await phone.open();
  await signIn(owner);
  await addFixer(owner, 'Tom Lindqvist Refrigeration', tom, true);
  const [id] = await giveActions(owner, [{ question: 'Fridge 2 at or below 5 °C', to: tom }]);
  const { page, errors, context } = await elsewhere(browser, server.url);
  await page.goto(await linkFrom(server.folder, 'Action for you'));

  // The server gets the change, and the page never hears of it.
  const loseAnswer = () =>
    page.route(
      '**/changes/*',
      async (route) => {
        expect((await route.fetch()).ok()).toBe(true);
        await route.abort('connectionreset');
      },
      { times: 1 },
    );
  const notReached = page.getByText(/^The server cannot be reached/);
  await loseAnswer();
  await page.getByRole('button', { name: 'In progress' }).click();
  await page.getByLabel('Comments').fill('The part is ordered.');
  await page.getByRole('button', { name: 'Save progress' }).click();
  await expect(notReached).toBeInViewport();
  await expect(page.getByLabel('Comments')).toHaveValue('The part is ordered.');
  // Back in the window.
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(page.getByRole('heading', { name: 'Status: In progress' })).toBeVisible();
  await expect(page.getByLabel('Comments')).toHaveValue('');
  await expect(notReached).toHaveCount(0);
  expect((await actionOf(owner, id!)).events.map(({ what }) => what)).toEqual(['given', 'start']);

  // The same when the phone closes the page before it hears, with a photo and what was typed after it.
  await page.getByLabel('Comments').fill('The part is in.');
  await page.locator('input[type=file]').setInputFiles({ name: 'Part.jpg', mimeType: 'image/jpeg', buffer: await fridge(page, 'Part', 800, 600) });
  await expect(page.getByRole('img', { name: 'New photo 1', exact: true })).toBeVisible();
  await loseAnswer();
  await page.getByRole('button', { name: 'Save progress' }).click();
  await expect(notReached).toBeInViewport();
  await page.getByLabel('Comments').fill('The part is in. It still leaks.');
  await page.reload();
  await expect(page.getByRole('img', { name: /Photo of the fix/ })).toBeVisible();
  await expect(page.getByRole('img', { name: 'New photo 1', exact: true })).toHaveCount(0);
  await expect(page.getByLabel('Comments')).toHaveValue('The part is in. It still leaks.');
  await page.getByRole('button', { name: 'Save progress' }).click();
  await expect(page.getByRole('heading', { name: 'Status: In progress' })).toBeVisible();
  expect((await actionOf(owner, id!)).events.map(({ what, text }) => [what, text]).slice(2)).toEqual([
    ['comment', 'The part is in.'],
    ['comment', 'The part is in. It still leaks.'],
  ]);
  expect(errors).toEqual([]);
  await context.close();
});

test('the page of a report has what was fixed since, and the PDF stays as it was signed', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  const [door, floor, sink] = await giveActions(page, [{ question: 'Back door locks' }, { question: 'Floor is dry' }, { question: 'Sinks have soap' }]);
  const { auditId } = await actionOf(page, door!);
  const report = `/audits/${auditId}/report`;
  await page.goto(report);
  await expect(page.getByRole('heading', { name: 'All answers' })).toBeVisible();
  await expect(page.getByText(/^Fixed/)).toHaveCount(0);
  const signed = pdfText((await sharePdf(page)).data);

  for (const id of [door, floor, sink]) await fix(page, id!, 'It is done.', await fridge(page, 'Done', 800, 600));
  await step(page, floor!, { step: 'open_again', text: 'It is wet again.' });
  await page.reload();
  await expect(page.getByText('2 actions were fixed after this audit was signed. That shows only here: the PDF stays as it was signed.')).toBeVisible();
  // Not the one that was opened again.
  await expect(page.getByText(/^Fixed \w{3} \d/)).toHaveCount(2);
  await page.getByRole('button', { name: 'Photo of the fix' }).first().click();
  await expect(page.getByRole('dialog').getByRole('img', { name: 'Photo of the fix' })).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
  await expectNoSidewaysScroll(page);
  expect(pdfText((await sharePdf(page)).data)).toEqual(signed);
});
