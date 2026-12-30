import { mkdtempSync } from 'node:fs';
import { join } from 'node:path';
import type { Page } from '@playwright/test';
import { answer, expect, expectNoSidewaysScroll, isPhone, question, sign, signIn } from './app';
import { approveLink } from './approving';
import { linkIn, subjectOf } from './given';
import { MailServer, mailFiles, type Mail } from './mail';
import { Phone } from './phone';
import { pdfText } from './pdf';
import { addPhotos, fridge, logo } from './pictures';
import { OwnServer } from './server';
import { pick, section } from './schedules';
import { sheetRows } from './zip';
import { test } from '@playwright/test';

// The seven journeys, one after the other, each from where the one before it ended. At the start there is only the
// owner, and everything after that is done by hand in the pages.
test.describe.configure({ mode: 'serial' });

const monday = '2027-01-18';
const now = new Date(`${monday}T09:00:00Z`);
const [amara, nora, tom, fixer] = ['amara@harvest.example', 'nora@harvest.example', 'tom@harvest.example', 'sam@repairs.example'] as const;
const passwords = { [amara]: 'nine wet stones by the quay', [nora]: 'four slow trains in the rain', [tom]: 'two green doors and a bell' };

let server: OwnServer;
let mail: MailServer;
const phones: Phone[] = [];

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const link = (page: Page, name: string | RegExp) => page.getByRole('link', { name, exact: true });
const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const title = (page: Page, name: string) => page.getByRole('heading', { level: 1, name, exact: true });
const choice = (page: Page, name: string) => page.getByRole('combobox', { name, exact: true });
const step = (page: Page, name: string) => page.getByRole('list', { name: 'Steps' }).getByRole('listitem').filter({ has: page.getByRole('heading', { name, exact: true }) });
// An audit in the list, which is a table where there is room for one.
const rowOf = (page: Page, site: string) => page.getByRole('main').locator('li, tr').filter({ hasText: site, visible: true }).first();

test.beforeAll(async ({}, { parallelIndex }) => {
  server = new OwnServer(8100 + parallelIndex * 2, mkdtempSync(join(process.env.E2E_DATA!, 'own-')));
  server.now = now;
  await server.addOwner(amara, 'Amara', 'Osei', passwords[amara], passwords[amara]);
  await server.start();
  mail = new MailServer();
  await mail.start();
});

// Each browser is looked at after each journey: nothing went to another address, and nothing went wrong in it.
test.afterEach(async () => {
  for (const phone of phones.splice(0)) {
    await phone.close();
    expect(phone.outside, 'requests to other addresses').toEqual([]);
    expect(phone.errors, 'errors in the console').toEqual([]);
  }
});

test.afterAll(async () => {
  await server.stop();
  await mail.stop();
});

type Browser = Parameters<Parameters<typeof test>[2]>[0]['playwright'];

// The device of one more person.
async function device(playwright: Browser, path: string, as?: keyof typeof passwords): Promise<Page> {
  const { viewport, userAgent, hasTouch, isMobile, deviceScaleFactor, browserName } = test.info().project.use;
  const phone = new Phone(playwright[browserName ?? (test.info().project.name.startsWith('webkit') ? 'webkit' : 'chromium')], { baseURL: server.url, viewport, userAgent, hasTouch, isMobile, deviceScaleFactor, locale: 'en-GB' });
  phone.now = now;
  phones.push(phone);
  const page = await phone.open(path);
  // A step that does not come fails by its own name, and not as a journey that took too long.
  page.setDefaultTimeout(10_000);
  if (as) await signIn(page, as, passwords[as]);
  return page;
}

async function menu(page: Page, name: string, heading = name) {
  if (isPhone(page)) await button(page, 'Menu').click();
  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name, exact: true }).click();
  await expect(title(page, heading)).toBeVisible();
}

async function save(page: Page, says: string) {
  await button(page, 'Save').click();
  await expect(page.getByText(says, { exact: true })).toBeVisible();
}

// The newest email to somebody, by the start of its subject.
async function mailTo(address: string, subject: string): Promise<Mail> {
  const found = () => mail.took.findLast(({ to, mail }) => to.includes(address) && subjectOf(mail).startsWith(subject))?.mail;
  await expect.poll(found, { message: `an email "${subject}" to ${address}` }).toBeTruthy();
  return found()!;
}

test('A. sets up: company, site, checklist, report design, people, email delivery and a fixer', async ({ playwright }) => {
  test.setTimeout(60_000);
  const page = await device(playwright, '/get-started', amara);
  const progress = (count: string) => expect(page.getByText(count, { exact: true })).toBeVisible();
  const take = async (name: string) => {
    await expect(step(page, name)).toContainText('Next');
    await link(page, `Start ${name.toLowerCase()}`).click();
  };
  await expect(page.getByRole('list', { name: 'Steps' }).getByRole('heading')).toHaveText(['Company', 'Sites', 'Checklist', 'Report design', 'People', 'Email delivery', 'Fixers']);
  await progress('0 of 7 steps done');

  await take('Company');
  await field(page, 'Company name').fill('Harvest Kitchens');
  await page.locator('input[type=file]').setInputFiles({ name: 'Harvest.png', mimeType: 'image/png', buffer: await logo(page, 'Harvest', '#2C4A3E') });
  await button(page, 'Dark green').click();
  await button(page, 'Save branding').click();
  await expect(page.getByText(/^Saved\. /)).toBeVisible();

  await menu(page, 'Get started');
  await progress('1 of 7 steps done');
  await take('Sites');
  await button(page, 'Add site').click();
  await field(page, 'Name').fill('Quay Street');
  await field(page, 'Code').fill('QS');
  await field(page, 'Address').fill('1 Quay Street');
  await button(page, 'Change time zone').click();
  await page.getByLabel('Search a city or region').fill('London');
  await page.getByRole('group', { name: 'Time zone' }).getByRole('button', { name: /^Europe\/London/ }).click();
  await save(page, 'Quay Street saved.');

  await menu(page, 'Get started');
  await take('Checklist');
  await button(page, 'New checklist').click();
  await page.getByRole('group', { name: 'Starter' }).getByRole('button', { name: 'Cleaning' }).click();
  await button(page, 'Use this starter').click();
  await expect(title(page, 'Cleaning')).toBeVisible();
  await button(page, 'Publish changes').click();
  await expect(page.getByText(/^Published as version 1\./)).toBeVisible();

  await menu(page, 'Get started');
  await take('Report design');
  await button(page, 'Cleaning').click();
  await field(page, 'Title').fill('Cleaning round');
  await button(page, 'Save changes').click();
  await expect(page.getByText(/^Design saved for Cleaning\./)).toBeVisible();

  await menu(page, 'Get started');
  await take('People');
  for (const [first, last, email, role] of [['Nora', 'Marsh', nora, 'Auditor'], ['Tom', 'Lind', tom, 'Admin']] as const) {
    await button(page, 'Add person').click();
    await field(page, 'First name').fill(first);
    await field(page, 'Last name').fill(last);
    await field(page, 'Email').fill(email);
    await choice(page, 'Role').selectOption({ label: role });
    await save(page, `${first} ${last} saved. The welcome email is on its way.`);
  }

  await menu(page, 'Get started');
  await take('Email delivery');
  const server_ = page.getByRole('region', { name: 'Mail server' });
  await server_.getByLabel(/^Server/).fill('127.0.0.1');
  await server_.getByLabel(/^Encryption/).selectOption('none');
  await server_.getByLabel(/^Port/).fill(String(mail.port));
  await server_.getByLabel(/^From name/).fill('Harvest Kitchens');
  await server_.getByLabel(/^From email/).fill('audits@harvest.example');
  await button(page, 'Save changes').click();
  await expect(page.getByText(/^Saved\. Reports that are sent from now on/)).toBeVisible();
  await menu(page, 'Get started');
  await expect(step(page, 'Email delivery')).toContainText('The mail server is set. Choose who gets the reports.');
  await take('Email delivery');
  await field(page, 'Also to').fill('office@harvest.example');
  await button(page, 'Save changes').click();
  await expect(page.getByText(/^Saved for Cleaning\./)).toBeVisible();

  await menu(page, 'Get started');
  await take('Fixers');
  await button(page, 'Add fixer').click();
  await field(page, 'Full name').fill('Sam Repair');
  await field(page, 'Email').fill(fixer);
  await page.getByLabel('Approval required').check();
  await page.getByLabel('Default fixer').check();
  await save(page, 'Sam Repair saved.');
  await menu(page, 'Get started');
  await progress('All 7 steps are done');
  await expect(link(page, 'Start an audit')).toBeVisible();

  // The two who were added choose their own passwords, from the emails that were kept as files until then.
  for (const email of [nora, tom] as const) {
    const [welcome] = mailFiles(server.folder).filter(({ head }) => head.includes(email));
    const theirs = await device(playwright, /http:\/\/\S+\/password#\S+/.exec(welcome!.text)![0]);
    await expect(title(theirs, 'Choose your password')).toBeVisible();
    await field(theirs, 'New password').fill(passwords[email]);
    await button(theirs, 'Save password').click();
    await signIn(theirs, email, passwords[email]);
    await expect(title(theirs, 'Today')).toBeVisible();
  }
});

test('B. builds a checklist from nothing, tries it and publishes it', async ({ playwright }) => {
  const page = await device(playwright, '/checklists', amara);
  const toQuestions = async () => {
    if (isPhone(page)) await button(page, 'Back to the questions').click();
  };
  await button(page, 'New checklist').click();
  await button(page, 'Blank').click();
  await field(page, 'Name').fill('Kitchen checks');
  await button(page, 'Create draft').click();
  await button(page, 'Add section').click();
  await field(page, 'Section name').fill('Cold storage');
  await button(page, 'Add group to Cold storage').click();
  await field(page, 'Group name').fill('Fridges');
  await page.getByRole('button', { name: /^1 No question text/ }).click();
  await field(page, 'Question').fill('Is the fridge at 5 °C or colder?');
  await button(page, /^Automatic action/).click();
  await page.getByRole('checkbox', { name: /^Create an action/ }).check();
  await page.getByRole('checkbox', { name: /^Action is required/ }).check();
  await field(page, 'Default text').fill('Repair the fridge.');
  await toQuestions();
  await button(page, 'Add question to Cold storage').click();
  await field(page, 'Question').fill('Is raw meat below ready food?');
  await toQuestions();
  await button(page, 'Add section').click();
  await field(page, 'Section name').fill('Records');
  await button(page, 'Add question to Records').click();
  await field(page, 'Question').fill('Is the cleaning record signed?');
  await expect(page.locator('header').getByText(/(^|\. )Saved$/)).toBeVisible();

  await toQuestions();
  await button(page, 'Try it').click();
  await expect(page.getByText('Practice, nothing is saved')).toBeVisible();
  await question(page, 1).getByRole('button', { name: 'Fail', exact: true }).click();
  await expect(question(page, 1).getByRole('button', { name: 'Fail', exact: true })).toHaveAttribute('aria-pressed', 'true');
  const asks = page.getByRole('dialog', { name: 'This answer needs an action' });
  await asks.getByRole('button', { name: 'Carry on' }).click();
  await expect(asks).toHaveCount(0);
  await link(page, 'Close the practice').click();
  await button(page, 'Publish changes').click();
  await expect(page.getByText(/^Published as version 1\./)).toBeVisible();
});

test('C. plans it every day for the auditor, who sees it on Today', async ({ playwright }) => {
  const page = await device(playwright, '/checklists', amara);
  await menu(page, 'Schedule');
  await link(page, 'New schedule').click();
  await expect(page.getByRole('main').getByRole('heading', { level: 2 })).toHaveText(['Details', 'What', 'Where', 'Who', 'When', 'Settings', 'Summary']);
  await page.getByLabel('Title').fill('Morning kitchen round');
  await page.getByLabel('Description').fill('Before the first delivery.');
  await page.getByLabel('Checklist').selectOption({ label: 'Kitchen checks' });
  await pick(page, 'Sites', 'Quay Street').click();
  await pick(page, 'People', 'Nora Marsh').click();
  await pick(page, 'How often', 'Daily').click();
  await page.getByLabel('Start date').fill(monday);
  await page.getByLabel('Finish by').fill('15:00');
  await expect(section(page, 'Summary')).toContainText('Kitchen checks at Quay Street, every day by 15:00');
  await button(page, 'Create schedule').click();
  await expect(page.getByText('Morning kitchen round is planned.')).toBeVisible();

  const theirs = await device(playwright, '/', nora);
  const planned = theirs.getByRole('link', { name: /Kitchen checks/ }).first();
  await expect(async () => {
    await theirs.reload();
    await expect(planned).toContainText('Quay Street, due by 15:00', { timeout: 1000 });
  }).toPass();
});

test('D. does the planned audit and one at a new site, with a photo, a comment, an action and a signature, and sends it', async ({ playwright }) => {
  test.setTimeout(60_000);
  // Audits of this checklist need a yes from here on.
  const page = await device(playwright, '/checklists', amara);
  await menu(page, 'Rules');
  await page.getByRole('main').getByRole('link', { name: 'Audits', exact: true }).click();
  await button(page, 'Add approval rule').click();
  await choice(page, 'Approver').selectOption({ label: 'Tom Lind' });
  await pick(page, 'Checklists', 'Kitchen checks').click();
  await button(page, 'Save').click();
  await expect(page.getByText(/^The rule for Kitchen checks .* is saved\.$/)).toBeVisible();

  const theirs = await device(playwright, '/', nora);
  await theirs.getByRole('link', { name: /Kitchen checks/ }).first().click();
  await expect(theirs.getByText('Before the first delivery.')).toBeVisible();
  await button(theirs, 'Start audit').click();
  await answer(theirs, 1, 1, 'Pass');
  // This one asks for no action, but can have one.
  await answer(theirs, 2, 2, 'Fail');
  await link(theirs, 'Create action for question 2').click();
  await field(theirs, 'What needs doing').fill('Put a label on each shelf.');
  await theirs.getByRole('group', { name: 'Priority' }).getByRole('button', { name: 'Low' }).click();
  await button(theirs, 'Create action').click();
  await answer(theirs, 3, 3, 'Pass');
  await link(theirs, 'Go to sign off').click();
  await sign(theirs);
  await link(theirs, 'Continue to review').click();
  await button(theirs, 'Mark as finished').click();
  await expect(title(theirs, 'Send report')).toBeVisible();
  await theirs.getByRole('link', { name: 'To the report' }).click();
  await link(theirs, 'Back to audits').click();
  await expect(rowOf(theirs, 'Quay Street')).toContainText('Waiting for approval');

  await theirs.goto('/');
  await link(theirs, 'Start audit').click();
  await theirs.getByRole('group', { name: 'Checklist' }).getByRole('button', { name: 'Kitchen checks' }).click();
  await button(theirs, 'Add a site').click();
  const added = theirs.getByRole('form', { name: 'Add a site' });
  await added.getByLabel('Site name').fill('Mill Lane');
  await added.getByLabel('Short code').fill('ML');
  await added.getByLabel('Address').fill('4 Mill Lane');
  await added.getByRole('button', { name: 'Save site' }).click();
  await expect(theirs.getByRole('group', { name: 'Site' }).getByRole('button', { name: /^Mill Lane/ })).toHaveAttribute('aria-pressed', 'true');
  await expect(theirs.getByLabel('Audit date')).toHaveValue(monday);
  await expect(choice(theirs, 'Auditor').locator('option:checked')).toHaveText('Nora Marsh');
  await button(theirs, 'Start audit').click();

  await question(theirs, 1).getByRole('button', { name: 'Fail', exact: true }).click();
  // The failing answer asks for its action at once. It can wait until the photo is made.
  const asks = theirs.getByRole('dialog', { name: 'This answer needs an action' });
  await asks.getByRole('button', { name: 'Carry on' }).click();
  await expect(asks).toHaveCount(0);
  await question(theirs, 1).getByRole('textbox', { name: 'Comment' }).fill('It reads 9 °C.');
  await addPhotos(theirs, 1, { name: 'Fridge.jpg', body: await fridge(theirs, '9.0 °C', 800, 600) });
  await link(theirs, 'Create action for question 1').click();
  await expect(field(theirs, 'What needs doing')).toHaveValue('Repair the fridge.');
  await expect(theirs.getByLabel('Their email')).toHaveValue(fixer);
  await theirs.getByRole('group', { name: 'Priority' }).getByRole('button', { name: 'High' }).click();
  await expect(theirs.getByLabel('Due date')).not.toHaveValue('');
  await button(theirs, 'Create action').click();
  await answer(theirs, 3, 3, 'Pass');
  await link(theirs, 'Sign off, 1 unanswered').click();
  await field(theirs, 'Summary note').fill('One fridge is too warm.');
  await sign(theirs);
  await link(theirs, 'Continue to review').click();

  // The review names what is missing, and leads back to it.
  await expect(button(theirs, 'Mark as finished')).toHaveCount(0);
  await link(theirs, 'Answer question 2').click();
  await question(theirs, 2).getByRole('button', { name: 'Pass', exact: true }).click();
  await button(theirs, 'Next: Records').click();
  await link(theirs, 'Go to sign off').click();
  await link(theirs, 'Continue to review').click();
  await button(theirs, 'Mark as finished').click();
  await expect(title(theirs, 'Send report')).toBeVisible();
  await theirs.getByLabel('Add an email').fill('client@visitor.example');
  await theirs.getByLabel('Add an email').press('Enter');
  await button(theirs, /^Send to \d (person|people) once approved$/).click();
  await expect(theirs.getByText('Waiting for approval by Tom Lind')).toBeVisible();
  await expect(theirs.getByRole('region', { name: 'Report by email' })).toContainText('It goes out when the audit is approved.');
  await expectNoSidewaysScroll(theirs);
  await link(theirs, 'Back to audits').click();
  await expect(rowOf(theirs, 'Mill Lane')).toContainText('Waiting for approval');
});

test('E. sends the audit back from the email, and approves it when it is corrected', async ({ playwright }) => {
  test.setTimeout(60_000);
  const asked = await mailTo(tom, 'Approve: Kitchen checks, Mill Lane');
  const toms = await device(playwright, approveLink(asked));
  await expect(title(toms, 'Approve audit')).toBeVisible();
  await expect(toms.getByRole('navigation')).toHaveCount(0);
  await button(toms, 'Send back').click();
  await expect(button(toms, 'Write a comment first')).toBeDisabled();
  await field(toms, 'Comment').fill('Was the food thrown away?');
  await button(toms, 'Send back to Nora Marsh').click();
  await expect(toms.getByRole('status')).toHaveText('Sent back to Nora Marsh with your comment.');

  const noras = await device(playwright, '/', nora);
  const back = noras.getByRole('main').getByRole('listitem').first();
  await expect(back).toContainText('Tom Lind: Was the food thrown away?');
  await noras.goto('/audits');
  await expect(rowOf(noras, 'Mill Lane')).toContainText('Sent back');
  await rowOf(noras, 'Mill Lane').getByRole('link').first().click();
  await link(noras, 'Correct this audit').click();
  await question(noras, 1).getByRole('textbox', { name: 'Comment' }).fill('It reads 9 °C. All of it was thrown away.');
  await button(noras, 'Next: Records').click();
  await link(noras, 'Go to sign off').click();
  await sign(noras);
  await link(noras, 'Continue to review').click();
  await button(noras, 'Mark as finished').click();
  await noras.getByRole('link', { name: 'To the report' }).click();
  await expect(noras.getByText('Waiting for approval by Tom Lind')).toBeVisible();

  await expect.poll(() => mail.took.filter(({ to, mail }) => to.includes(tom) && subjectOf(mail).startsWith('Approve: Kitchen checks, Mill Lane')).length).toBe(2);
  await toms.goto(approveLink(await mailTo(tom, 'Approve: Kitchen checks, Mill Lane')));
  await expect(toms.getByText('All of it was thrown away.').first()).toBeVisible();
  await button(toms, 'Approve and send to 1 person').click();
  await expect(toms.getByRole('status')).toContainText('Approved by you. The report is on its way');
  const report = await mailTo('client@visitor.example', 'Kitchen checks, Mill Lane');
  expect(pdfText(report.pdf!).join(' ')).toContain('Approved by Tom Lind');
  await noras.goto('/audits');
  await expect(rowOf(noras, 'Mill Lane')).toContainText('Finished');
  await expect(rowOf(noras, 'Quay Street')).toContainText('Waiting for approval');

  await toms.goto(approveLink(await mailTo(tom, 'Approve: Kitchen checks, Quay Street')));
  await button(toms, 'Approve audit').click();
  await expect(toms.getByRole('status')).toContainText('Approved by you.');
});

test('F. closes the fix: more time, then the photo and the day, and a yes to it', async ({ playwright }) => {
  test.setTimeout(60_000);
  const sams = await device(playwright, linkIn(await mailTo(fixer, 'Action for you')));
  await expect(title(sams, 'Fix action')).toBeVisible();
  await expect(sams.getByRole('navigation')).toHaveCount(0);
  await expect(sams.getByText('Repair the fridge.')).toBeVisible();
  await button(sams, 'Ask for more time').click();
  await sams.getByLabel('New due date').fill('2027-01-29');
  await sams.getByLabel('Why').fill('The part has to come first.');
  await button(sams, 'Send request').click();
  await expect(sams.getByText('You asked for more time')).toBeVisible();

  const page = await device(playwright, '/actions', amara);
  await page.getByRole('button', { name: /^Open/ }).click();
  await page.getByRole('link', { name: /^Is the fridge/ }).click();
  await button(page, 'Give until Fri 29 January').click();
  await expect(page.getByText('The part has to come first.').first()).toBeVisible();

  await sams.goto(linkIn(await mailTo(fixer, 'More time')));
  await button(sams, 'Fixed').click();
  await sams.getByLabel('Comments').fill('New thermostat, it reads 3 °C.');
  await sams.locator('input[type=file]').setInputFiles({ name: 'Fridge.jpg', mimeType: 'image/jpeg', buffer: await fridge(sams, '3.0 °C', 800, 600) });
  await expect(sams.getByRole('img', { name: 'New photo 1', exact: true })).toBeVisible();
  await button(sams, 'Send for approval').click();
  await expect(sams.getByRole('heading', { name: 'Status: Waiting for approval' })).toBeVisible();

  await page.goto('/actions?show=waiting');
  await page.getByRole('link', { name: /^Is the fridge/ }).click();
  await expect(page.getByText('New thermostat, it reads 3 °C.')).toBeVisible();
  await button(page, 'Approve').click();
  await expect(page.getByText(/^Closed, with Sam Repair/)).toBeVisible();
  await mailTo(fixer, 'Closed');
});

test('G. reviews the results: reports, overview, trends, actions and an export', async ({ playwright }, info) => {
  const page = await device(playwright, '/reports', amara);
  for (const site of ['Mill Lane', 'Quay Street']) await expect(page.getByText(site).filter({ visible: true }).first()).toBeVisible();
  await page.getByRole('link', { name: /Kitchen checks/ }).filter({ visible: true }).first().click();
  await expect(page.getByText('Is the fridge at 5 °C or colder?').first()).toBeVisible();
  await page.goBack();
  await menu(page, 'Overview');
  for (const site of ['Mill Lane', 'Quay Street']) await expect(page.getByRole('main').getByText(site).filter({ visible: true }).first()).toBeVisible();
  await expect(page.getByRole('main')).toContainText('67%');

  await menu(page, 'Trends');
  await page.getByRole('main').getByLabel('Checklist', { exact: true }).selectOption('Kitchen checks');
  await expect(page).toHaveURL(/checklist=/);
  await expect(page.getByRole('main')).toContainText('67%');
  const arriving = page.waitForEvent('download');
  await button(page, 'Export').click();
  const path = info.outputPath('trends.xlsx');
  await (await arriving).saveAs(path);
  const [average] = sheetRows(path).filter(([name]) => name === 'Average score');
  expect(average![1]).toBe(0.67);

  // One fix is still open, and its fixer hears of it.
  await menu(page, 'Actions');
  await page.getByRole('button', { name: /^Open/ }).click();
  await page.getByRole('link', { name: /^Is raw meat/ }).filter({ visible: true }).first().click();
  await button(page, 'Send reminder').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Send to 1 person' }).click();
  await expect(page.getByRole('heading', { name: 'Reminder on its way' })).toBeVisible();
  await mailTo(fixer, 'Reminder: Is raw meat');
});
