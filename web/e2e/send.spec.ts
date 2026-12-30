import { join } from 'node:path';
import type { Page } from '@playwright/test';
import type { SendList } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, isPhone, sign, signIn, startAudit, test } from './app';
import { mailFiles } from './mail';
import { pdfText } from './pdf';
import { test as ownTest } from './phone';

const emails = (page: Page) => page.getByRole('region', { name: 'Report by email' });
const person = (page: Page, name: string) => page.getByRole('checkbox', { name: new RegExp(`^${name}`) });

async function finish(page: Page, checklist = 'Opening checks', site = 'Harbour Street'): Promise<string> {
  await startAudit(page, checklist, site);
  const id = idOf(page);
  await answer(page, 1, checklist === 'Fire safety' ? 10 : 12, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await page.getByRole('button', { name: 'Mark as finished' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Send report' })).toBeVisible();
  return id;
}

// The server that these tests share keeps its emails in one folder.
const written = (subject: string) => mailFiles(join(process.env.E2E_DATA!, 'e2e')).filter(({ head }) => head.includes(`Subject: ${subject}\n`) || head.includes(`Subject: ${subject}\r`));

test('sends the report at the end of an audit, and again later', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  const id = await finish(page);
  await expectNoSidewaysScroll(page);
  await expect(page.getByLabel('Subject')).toHaveValue(/^Opening checks, Harbour Street, .+: 100%$/);
  await expect(page.getByText('Attached, with the signature')).toBeVisible();
  // Who usually gets it is chosen already.
  await expect(person(page, 'tom@northside.example')).toBeChecked();
  await expect(person(page, 'office@northside.example')).toBeChecked();
  await expect(person(page, 'Send me a copy')).not.toBeChecked();
  await person(page, 'office@northside.example').uncheck();
  await page.getByLabel('Add an email').fill('auditor@visitor.example');
  await page.getByLabel('Add an email').press('Enter');
  await expect(person(page, 'auditor@visitor.example')).toBeChecked();
  const subject = `Audit ${id.slice(-12)}`;
  await page.getByLabel('Subject').fill(subject);
  await page.getByLabel('Message').fill('Hello Tom,\nhere it is.');
  await page.getByRole('button', { name: 'Send to 2 people' }).click();

  await expect(page).toHaveURL(/\/report$/);
  await expect(emails(page)).toContainText('Saved as a file');
  await expect(emails(page)).toContainText('No mail server was set up, so nobody got this email. It is a file on the server.');
  await expect(emails(page).getByText('Sent', { exact: true })).toHaveCount(0);
  await expectNoSidewaysScroll(page);
  const [mail, ...more] = written(subject);
  expect(more).toEqual([]);
  expect(mail!.head).toMatch(/^To: <?tom@northside\.example>?, <?auditor@visitor\.example>?$/m);
  expect(mail!.raw).not.toContain('office@northside.example');
  expect(mail!.text.replaceAll('\r', '')).toContain('Hello Tom,\nhere it is.');
  expect(mail!.text).toContain('12 passed, 0 failed');
  expect(mail!.html).toContain('No critical failures');
  expect(mail!.pdfName).toMatch(/^Opening checks, Harbour Street, .+\.pdf$/);
  expect(pdfText(mail!.pdf!).join(' ')).toContain('12 passed, none failed');

  // Back does not lead to sending it once more, and the report can be sent to somebody else later.
  await page.getByRole('link', { name: 'Send by email' }).click();
  await person(page, 'tom@northside.example').uncheck();
  await person(page, 'office@northside.example').uncheck();
  await expect(page.getByRole('link', { name: 'Do not send' })).toBeVisible();
  await person(page, 'Send me a copy').check();
  await page.getByLabel('Subject').fill(`${subject} for me`);
  await page.getByRole('button', { name: 'Send to 1 person' }).click();
  await expect(emails(page).getByText('Saved as a file')).toHaveCount(2);
  expect(written(`${subject} for me`)).toHaveLength(1);
  const { sends } = (await (await page.request.get(`/api/audits/${id}/sends`)).json()) as SendList;
  expect(sends.map((send) => send.recipients.map(({ email }) => email))).toEqual([['owner@northside.example'], ['tom@northside.example', 'auditor@visitor.example']]);
});

test('asks for a subject, and names an email that is wrong or there already', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await finish(page);
  const sending: string[] = [];
  page.on('request', (request) => request.url().includes('/sends/') && sending.push(request.url()));
  const add = page.getByLabel('Add an email');
  await add.fill('tom@northside');
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await expect(page.getByText('Type a full email, like name@example.com.')).toBeVisible();
  await add.fill('TOM@northside.example');
  await add.press('Enter');
  await expect(page.getByText('That email is already in the list.')).toBeVisible();
  await expectNoSidewaysScroll(page);

  // An email that was typed and not added is not left out without a word.
  await add.fill('late@visitor.example');
  await page.getByRole('button', { name: /^Send to/ }).click();
  await expect(page.getByText('Add this email to the list, or clear it.')).toBeVisible();
  await add.fill('');
  await page.getByLabel('Subject').fill('  ');
  await page.getByRole('button', { name: /^Send to/ }).click();
  await expect(page.getByText('Write a subject.')).toBeVisible();
  await expect(page.getByLabel('Subject')).toHaveAttribute('aria-invalid', 'true');
  await expect(page).toHaveURL(/\/send$/);
  expect(sending).toEqual([]);

  // The audit is finished whether or not the report is sent.
  await person(page, 'tom@northside.example').uncheck();
  await person(page, 'office@northside.example').uncheck();
  await page.getByRole('link', { name: 'Finish without sending' }).click();
  await expect(page.getByText(/^Finished /)).toBeVisible();
  await expect(emails(page)).toHaveCount(0);
  expect(sending).toEqual([]);
});

ownTest('sets up the mail server, tests it and sends through it', async ({ server, phone, mail }) => {
  const page = await phone.open('/connections');
  await signIn(page);
  await expect(page.getByText('No mail server is set up')).toBeVisible();
  await expectNoSidewaysScroll(page);
  const field = (name: string) => page.getByRole('region', { name: 'Mail server' }).getByLabel(new RegExp(`^${name}`));
  const save = page.getByRole('button', { name: 'Save changes' });
  const trial = page.getByRole('region', { name: 'Send a test email' });

  await trial.getByLabel('Send it to').fill('amara');
  await trial.getByRole('button', { name: 'Send a test' }).click();
  await expect(trial).toContainText('Type a full email, like name@example.com.');
  await trial.getByLabel('Send it to').fill('amara@northside.example');
  await trial.getByRole('button', { name: 'Send a test' }).click();
  await expect(trial).toContainText('Saved as a file on the server. No mail server is set up, so nothing was sent.');
  expect(mailFiles(server.folder)).toHaveLength(1);

  await field('Server').fill('127.0.0.1');
  await field('Encryption').selectOption('none');
  await field('User name').fill('audit');
  await field('From email').fill('not an email');
  await save.click();
  // Each field says what is wrong with it, and the note below does not say it again.
  await expect(page.getByText('Type the password.')).toHaveCount(1);
  await expect(page.getByText('Look at the marked fields.')).toBeVisible();
  await field('From email').fill('reports@northside.example');
  await field('From name').fill('Northside audits');
  // Nobody answers at the first one.
  const { port } = mail;
  await field('Port').fill('1');
  await field('Password').fill('a test password');
  await save.click();
  await expect(page.getByRole('main').getByText('Set up', { exact: true })).toBeVisible();
  await expect(field('Password')).toHaveValue('');
  await trial.getByRole('button', { name: 'Send a test' }).click();
  await expect(trial).toContainText('The mail server could not be reached.');

  // The password goes to no other server or port without being typed again.
  await field('Port').fill(String(port));
  await expect(trial.getByRole('button', { name: 'Send a test' })).toBeDisabled();
  await save.click();
  await expect(page.getByText('Type the password again, because the server, the port or the user name has changed.')).toHaveCount(1);
  await expect(page.getByText('Look at the marked field.')).toBeVisible();
  await field('Password').fill('a test password');
  await save.click();
  await expect(page.getByText('Saved. Reports that are sent from now on go through this mail server.')).toBeVisible();
  await trial.getByRole('button', { name: 'Send a test' }).click();
  await expect.poll(() => mail.took.map(({ to }) => to)).toEqual([['amara@northside.example']]);
  expect(mail.signedIn).toEqual(['audit a test password']);
  await page.reload();
  await expect(page.getByText('A password is saved. Leave this empty to keep it. It is never shown again.')).toBeVisible();
  expect(await (await page.request.get('/api/connections/mail')).text()).not.toContain('a test password');

  await page.goto('/');
  await finish(page);
  await page.getByRole('button', { name: 'Send to 2 people' }).click();
  await expect(emails(page).getByText('Sent', { exact: true })).toBeVisible();
  expect(mail.took.map(({ to }) => to)).toEqual([['amara@northside.example'], ['tom@northside.example', 'office@northside.example']]);
  expect(mail.took[1]!.mail.head).toMatch(/^From: "?Northside audits"? <reports@northside\.example>$/m);
  expect(pdfText(mail.took[1]!.mail.pdf!).join(' ')).toContain('Opening checks');
  expect(mailFiles(server.folder)).toHaveLength(1);
});

ownTest('removes the mail server, and says so of an email that was still waiting', async ({ server, phone, mail }) => {
  const page = await phone.open('/connections');
  await signIn(page);
  const remove = page.getByRole('button', { name: 'Remove this mail server' });
  await expect(page.getByText('No mail server is set up')).toBeVisible();
  await expect(remove).toHaveCount(0);
  await page.request.put('/api/connections/mail', { data: { ...mail.settings, userName: 'audit', password: 'a test password' }, headers: { Origin: server.url } });
  mail.later.add('office@northside.example');
  await page.goto('/');
  await finish(page);
  const report = page.url().replace(/send$/, 'report');
  await page.getByRole('button', { name: 'Send to 2 people' }).click();
  await expect(emails(page)).toContainText('It is tried again');

  await page.goto('/connections');
  await remove.click();
  const dialog = page.getByRole('dialog', { name: 'Remove this mail server?' });
  await expect(dialog).toContainText('Its password is deleted. Reports sent after this are saved as files on the server until you add a mail server again.');
  await expectNoSidewaysScroll(page);
  await dialog.getByRole('button', { name: 'Keep it' }).click();
  await expect(dialog).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole('main').getByText('Set up', { exact: true })).toBeVisible();
  await remove.click();
  await dialog.getByRole('button', { name: 'Remove mail server' }).click();
  await expect(page.getByText('The mail server and its password are removed.')).toBeVisible();
  await expect(page.getByText('No mail server is set up')).toBeVisible();
  await expect(remove).toHaveCount(0);
  await expect(page.getByRole('region', { name: 'Mail server' }).getByLabel(/^Server/)).toHaveValue('');
  await page.reload();
  await expect(page.getByText('No mail server is set up')).toBeVisible();

  server.hurry();
  await page.goto(report);
  await page.getByRole('link', { name: 'Send by email' }).click();
  await page.getByRole('button', { name: 'Send to 2 people' }).click();
  const [latest, first] = [0, 1].map((i) => emails(page).locator('> div > ul > li').nth(i));
  await expect(latest!).toContainText('No mail server was set up, so nobody got this email. It is a file on the server.');
  await expect(first!).toContainText('No mail server was set up at the last try, so the email was saved as a file on the server.');
  await expect(first!).toContainText('tom@northside.example, sent');
  await expect(first!).toContainText('office@northside.example, copy, saved as a file');
  await expect(emails(page).getByText('Sent', { exact: true })).toHaveCount(0);
  expect(mail.took.map(({ to }) => to)).toEqual([['tom@northside.example']]);
  expect(mailFiles(server.folder)).toHaveLength(2);
});

ownTest('says on Connections when the app is behind another server', async ({ server, phone }) => {
  const page = await phone.open('/connections');
  await signIn(page);
  const notice = page.getByText('This app is behind another server, a proxy,');
  await expect(page.getByText('No mail server is set up')).toBeVisible();
  await expect(notice).toHaveCount(0);
  await page.request.get('/api/health', { headers: { 'X-Forwarded-For': '198.51.100.7' } });
  await page.reload();
  await expect(notice).toBeVisible();
  await expectNoSidewaysScroll(page);
  // It is about the server that runs now.
  await server.stop();
  await server.start();
  await page.reload();
  await expect(page.getByText('No mail server is set up')).toBeVisible();
  await expect(notice).toHaveCount(0);
});

ownTest('shows the connections to the owner only', async ({ server, phone }) => {
  server.addPerson('ben@northside.example');
  const page = await phone.open();
  await signIn(page, 'ben@northside.example');
  await page.goto('/checklists');
  if (isPhone(page)) await page.getByRole('button', { name: 'Menu' }).click();
  await expect(page.getByRole('link', { name: 'Settings' })).toBeVisible();
  for (const name of ['Sites', 'Report design', 'Branding', 'Connections']) await expect(page.getByRole('link', { name })).toHaveCount(0);
  await page.goto('/connections');
  await expect(page.getByText('You have no access to this page')).toBeVisible();
  expect((await page.request.get('/api/connections/mail')).status()).toBe(403);
});

ownTest('sends the reports of a checklist as they are set up for it', async ({ server, phone, mail }) => {
  const page = await phone.open('/report-design');
  await signIn(page);
  await page.request.put('/api/connections/mail', { data: mail.settings, headers: { Origin: server.url } });
  await page.getByRole('button', { name: 'Fire safety' }).click();
  await page.getByRole('button', { name: 'Email delivery' }).click();
  await page.getByLabel('Also to').fill('fire@council.example');
  await page.getByRole('textbox', { name: 'Bcc' }).fill('archive@northside.example, nobody');
  await page.getByLabel('Subject').fill('[site]: [checklist] [score]');
  await page.getByLabel('Message').fill('Done by [person].');
  await page.getByRole('checkbox', { name: /^One combined email/ }).uncheck();
  await page.getByRole('checkbox', { name: /^Include report highlights/ }).uncheck();
  const preview = page.getByRole('region', { name: 'Preview of the email' });
  await expect(preview).toContainText('A separate email to each person');
  await expect(preview).toContainText('Harbour Street: Fire safety 87%');
  await expect(preview).toContainText('Done by Amara Osei.');
  await expect(preview).not.toContainText('13 passed');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Type a full email, like name@example.com.')).toBeVisible();
  await page.getByRole('textbox', { name: 'Bcc' }).fill('archive@northside.example');
  // Looking at another checklist loses nothing.
  await page.getByRole('button', { name: 'Food safety' }).click();
  await expect(page.getByLabel('Also to')).toHaveValue('');
  await page.getByRole('button', { name: 'Fire safety' }).click();
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Saved for Fire safety. Reports that are sent from now on use it.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Save changes' })).toHaveCount(0);
  await expectNoSidewaysScroll(page);

  await page.goto('/');
  await finish(page, 'Fire safety');
  await expect(person(page, 'archive@northside.example')).toBeChecked();
  await expect(page.getByText('Usual blind copy, the others do not see it')).toBeVisible();
  await expect(page.getByLabel('Subject')).toHaveValue('Harbour Street: Fire safety 100%');
  await page.getByRole('button', { name: 'Send to 4 people' }).click();
  await expect(emails(page).getByText('Sent', { exact: true })).toBeVisible();
  // One each, and nobody reads of the others.
  expect(mail.took.map(({ to }) => to)).toEqual([['tom@northside.example'], ['fire@council.example'], ['office@northside.example'], ['archive@northside.example']]);
  for (const { to, mail: { raw, text } } of mail.took) {
    for (const other of mail.took.flatMap(({ to }) => to)) if (other !== to[0]) expect(raw).not.toContain(other);
    expect(raw).not.toMatch(/^Bcc:/im);
    expect(text).toContain('Done by Amara Osei.');
    expect(text).not.toContain('10 passed');
  }
});
