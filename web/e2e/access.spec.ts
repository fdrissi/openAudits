import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import type { AuditReport } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, expectTableFits, finish, idOf, question, signIn, startAudit } from './app';
import { addChecklist, ask, contentOf } from './checklists';
import { mailFiles, type Mail } from './mail';
import { installed, signal, test } from './phone';

// Coming in, losing access and getting it back, for somebody else than the owner. phone is the owner's.

const given = 'nine wet stones by the quay';
const own = 'four slow trains in the rain';

const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const heading = (page: Page, name: string) => page.getByRole('heading', { level: 1, name, exact: true });
const row = (page: Page, name: string) => page.getByRole('rowheader', { name: new RegExp(`^${name}`) }).getByRole('button');
const pickSite = (page: Page, name: string) => page.getByRole('group', { name: 'Sites', exact: true }).getByRole('button', { name }).click();
const choices = (page: Page, group: string) => page.getByRole('group', { name: group }).getByRole('button');
const linkIn = ({ text }: Mail) => /http:\/\/\S+\/password#\S+/.exec(text)![0];
const report = async (page: Page, id: string) => (await (await page.request.get(`/api/audits/${id}`)).json()) as AuditReport;

async function choose(page: Page, password: string) {
  await field(page, 'New password').fill(password);
  await button(page, 'Save password').click();
}

async function openPerson(page: Page, name: string) {
  await page.goto('/people');
  await row(page, name).click();
}

// A short checklist, made by the owner.
const checklist = (page: Page) => addChecklist(page, 'Kitchen checks', contentOf(['Kitchen', ask('Is the sink clean?'), ask('Is the floor clean?')]));

test('a new person comes in by the welcome email, sees only their site and does an audit', async ({ phone, other, server }) => {
  const page = await phone.open('/people');
  await signIn(page);
  await expect(row(page, 'Tom Lindqvist')).toBeVisible();
  await checklist(page);
  await button(page, 'Add person').click();
  await field(page, 'First name').fill('Nora');
  await field(page, 'Last name').fill('Marsh');
  await field(page, 'Email').fill('nora@northside.example');
  await page.getByRole('combobox', { name: 'Role', exact: true }).selectOption({ label: 'Auditor' });
  await button(page, 'Change sites and checklists').click();
  await pickSite(page, 'Mill Road');
  await button(page, 'Save').click();
  await expect(page.getByText('Nora Marsh saved. The welcome email is on its way.')).toBeVisible();

  await expect.poll(() => mailFiles(server.folder).length).toBe(1);
  const [mail] = mailFiles(server.folder);
  expect(mail!.head).toContain('Choose your password for the audit app of Northside');
  expect(mail!.head).toContain('nora@northside.example');
  await openPerson(page, 'Nora Marsh');
  await expect(page.getByText(/^The welcome email was sent on /)).toBeVisible();

  // Looking at the link does not use it up, and it does not stay in the address.
  let theirs = await other.open(linkIn(mail!));
  await expect(heading(theirs, 'Choose your password')).toBeVisible();
  await expect(theirs).toHaveURL('/password');
  await theirs.goto('/');
  await theirs.goto(linkIn(mail!));
  await expect(theirs.getByText('Nora Marsh, Northside')).toBeVisible();
  await expect(theirs.getByText('nora@northside.example')).toBeVisible();
  await expectNoSidewaysScroll(theirs);
  await choose(theirs, 'short');
  await expect(theirs.getByText(/12/).last()).toBeVisible();
  await choose(theirs, 'nora@northside');
  await expect(theirs.getByText(/^This password is mostly a name/)).toBeVisible();
  await choose(theirs, own);
  await expect(heading(theirs, 'Sign in')).toBeVisible();
  await expect(theirs.getByText('Your password is saved. Sign in with it now.')).toBeVisible();
  await expect(theirs.getByLabel('Email')).toHaveValue('nora@northside.example');
  await signIn(theirs, 'nora@northside.example', own);
  await expect(heading(theirs, 'Today')).toBeVisible();

  await theirs.getByRole('link', { name: 'Start audit' }).click();
  await expect(choices(theirs, 'Site')).toHaveText([/^Mill Road/]);
  await theirs.goto('/');
  await startAudit(theirs, 'Kitchen checks', 'Mill Road');
  const id = idOf(theirs);
  await answer(theirs, 1, 2, 'Pass');
  await finish(theirs);
  await expect.poll(async () => (await report(page, id)).status).toBe('finished');
  await page.goto('/reports');
  await expect(page.getByText('Nora Marsh').filter({ visible: true }).first()).toBeVisible();

  // Nothing of setting up is there for them, not in the menu and not by its address. The checklists are there to read.
  await theirs.goto('/checklists');
  await expect(theirs.getByRole('rowheader', { name: /^Kitchen checks/ })).toBeVisible();
  await expectTableFits(theirs, 'Checklists');
  await theirs.goto('/people');
  await expect(theirs.getByText('You have no access to this page')).toBeVisible();
  // The link worked once.
  await theirs.goto('/');
  await theirs.goto(linkIn(mail!));
  await expect(theirs.getByText('This link cannot be opened')).toBeVisible();
  await expect(theirs.getByText(/^This link does not work any more/)).toBeVisible();
});

test('a password that somebody else set has to be changed first, and one changed in Settings ends the other sessions', async ({ phone, other }) => {
  const page = await phone.open('/people');
  await signIn(page);
  await row(page, 'Tom Lindqvist').click();
  await button(page, 'Change password').click();
  await field(page, 'Password').fill(given);
  await button(page, 'Save').click();
  await expect(page.getByText('Tom Lindqvist saved.', { exact: true })).toBeVisible();

  const theirs = await other.open('/actions');
  await signIn(theirs, 'tom@northside.example', given);
  await expect(heading(theirs, 'Choose your own password')).toBeVisible();
  await expect(theirs.getByText('Tom Lindqvist')).toBeVisible();
  await theirs.goto('/actions');
  await expect(heading(theirs, 'Choose your own password')).toBeVisible();
  await theirs.goto('/sign-in?back=%2Factions');
  await signIn(theirs, 'tom@northside.example', given);
  await choose(theirs, given);
  await expect(theirs.getByText(/^Choose another password than the one you have now/)).toBeVisible();
  await choose(theirs, own);
  await expect(theirs).toHaveURL('/actions');

  // The same person at another computer. Only the one where the password is changed stays signed in.
  await page.context().clearCookies();
  await page.goto('/sign-in');
  await signIn(page, 'tom@northside.example', own);
  await expect(heading(page, 'Today')).toBeVisible();
  await theirs.goto('/settings');
  await button(theirs, 'Change password').click();
  await field(theirs, 'Password you have now').fill('not this one at all');
  await choose(theirs, 'six green doors on a hill');
  await expect(theirs.getByText('This is not your password. Check it and try again.')).toBeVisible();
  await expectNoSidewaysScroll(theirs);
  await field(theirs, 'Password you have now').fill(own);
  await button(theirs, 'Save password').click();
  await expect(theirs.getByText(/^Your password is changed\./)).toBeVisible();
  await theirs.goto('/actions');
  await expect(heading(theirs, 'Actions')).toBeVisible();
  await page.goto('/actions');
  await expect(heading(page, 'Sign in')).toBeVisible();
  await expect(page.getByLabel('Email')).toHaveValue('tom@northside.example');
});

test('a forgotten password is changed by a link, and nobody learns who has an account', async ({ phone, other, server, mail }) => {
  const page = await phone.open('/connections');
  await signIn(page);
  expect((await page.request.put('/api/connections/mail', { data: mail.settings, headers: { Origin: server.url } })).ok()).toBe(true);

  const theirs = await other.open('/sign-in');
  async function askFor(email: string) {
    await theirs.goto('/sign-in');
    await theirs.getByLabel('Email').fill(email);
    await theirs.getByRole('link', { name: 'Forgotten password?' }).click();
    await expect(theirs.getByLabel('Email')).toHaveValue(email);
    await expect(theirs).toHaveURL('/forgotten');
    await button(theirs, 'Send the link').click();
    await expect(heading(theirs, 'Look in your email')).toBeVisible();
    return (await theirs.getByRole('main').innerText()).replace(email, '');
  }
  const unknown = await askFor('nobody@northside.example');
  expect(await askFor('tom@northside.example')).toBe(unknown);
  await expectNoSidewaysScroll(theirs);
  await expect.poll(() => mail.took.length).toBe(1);
  expect(mail.took[0]!.to).toEqual(['tom@northside.example']);

  // A newer link ends the one before it.
  await askFor('tom@northside.example');
  await expect.poll(() => mail.took.length).toBe(2);
  await theirs.goto(linkIn(mail.took[0]!.mail));
  await expect(theirs.getByText('This link cannot be opened')).toBeVisible();
  await theirs.goto('/');
  await theirs.goto(linkIn(mail.took[1]!.mail));
  await expect(heading(theirs, 'Choose a new password')).toBeVisible();
  await choose(theirs, own);
  await expect(heading(theirs, 'Sign in')).toBeVisible();
  // The one from before does not work any more.
  await theirs.getByRole('textbox', { name: 'Password' }).fill(process.env.E2E_PASSWORD!);
  await button(theirs, 'Sign in').click();
  await expect(theirs.getByText('That email and password do not match. Check them and try again.')).toBeVisible();
  await signIn(theirs, 'tom@northside.example', own);
  await expect(heading(theirs, 'Today')).toBeVisible();
});

test('work from before access was taken away still arrives, and new work is refused in words', async ({ phone, other }) => {
  const page = await phone.open('/people');
  await signIn(page);
  await expect(row(page, 'Tom Lindqvist')).toBeVisible();
  await checklist(page);

  const theirs = await other.open();
  await signIn(theirs, 'tom@northside.example');
  await expect(heading(theirs, 'Today')).toBeVisible();
  await installed(theirs);
  await theirs.context().setOffline(true);
  await startAudit(theirs, 'Kitchen checks', 'Harbour Street');
  const before = idOf(theirs);
  await answer(theirs, 1, 1, 'Pass');

  await row(page, 'Tom Lindqvist').click();
  await button(page, 'Change sites and checklists').click();
  await pickSite(page, 'Mill Road');
  await button(page, 'Save').click();
  await expect(page.getByText('Tom Lindqvist saved.', { exact: true })).toBeVisible();

  await theirs.goto('/');
  await startAudit(theirs, 'Kitchen checks', 'Harbour Street');
  const refused = idOf(theirs);
  await answer(theirs, 1, 1, 'Fail');
  await theirs.goto('/');
  await startAudit(theirs, 'Kitchen checks', 'Mill Road');
  const covered = idOf(theirs);
  await answer(theirs, 1, 1, 'Pass');

  await theirs.context().setOffline(false);
  await signal(theirs);
  await expect.poll(async () => (await page.request.get(`/api/audits/${covered}`)).status()).toBe(200);
  await expect.poll(async () => (await report(page, before)).answers.length).toBe(1);
  expect((await page.request.get(`/api/audits/${refused}`)).status()).toBe(404);

  // The site left their choices, and the audit that they had begun there is still whole.
  await theirs.goto('/start');
  await expect(choices(theirs, 'Site')).toHaveText([/^Mill Road/]);
  await theirs.goto(`/audits/${before}`);
  await expect(question(theirs, 1).getByRole('button', { name: 'Pass', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await answer(theirs, 2, 2, 'Pass');
  await finish(theirs);
  await expect.poll(async () => (await report(page, before)).status).toBe('finished');

  await theirs.goto(`/audits/${refused}`);
  const notice = theirs.getByRole('region', { name: 'Could not be sent' });
  await expect(notice).toContainText('Kitchen checks, Harbour Street. It is still on this phone.');
  await expect(notice).toContainText('You do not have access to this site.');
  await expectNoSidewaysScroll(theirs);

  // Given back, it goes through.
  await openPerson(page, 'Tom Lindqvist');
  await button(page, 'Change sites and checklists').click();
  await pickSite(page, 'Mill Road');
  await button(page, 'Save').click();
  await expect(page.getByText('Tom Lindqvist saved.', { exact: true })).toBeVisible();
  await notice.getByRole('button', { name: 'Try again' }).click();
  await expect(notice).toHaveCount(0);
  await expect.poll(async () => (await page.request.get(`/api/audits/${refused}`)).status()).toBe(200);
});

test('somebody who is disabled while offline keeps their work, and it goes out when they are back', async ({ phone, other }) => {
  const page = await phone.open('/people');
  await signIn(page);
  await expect(row(page, 'Tom Lindqvist')).toBeVisible();
  await checklist(page);
  const theirs = await other.open();
  await signIn(theirs, 'tom@northside.example');
  await expect(heading(theirs, 'Today')).toBeVisible();
  await installed(theirs);
  await theirs.context().setOffline(true);
  await startAudit(theirs, 'Kitchen checks', 'Harbour Street');
  const id = idOf(theirs);
  await answer(theirs, 1, 1, 'Pass');

  await row(page, 'Tom Lindqvist').click();
  await button(page, 'Disable this person').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Disable Tom' }).click();
  await expect(page.getByText('Tom Lindqvist is disabled.', { exact: true })).toBeVisible();

  await theirs.context().setOffline(false);
  await signal(theirs);
  await theirs.getByRole('link', { name: 'Sign in to send it' }).click();
  await field(theirs, 'Password').fill('not my password');
  await button(theirs, 'Sign in').click();
  await expect(theirs.getByText('That email and password do not match. Check them and try again.')).toBeVisible();
  await expect(button(theirs, 'Save a copy of unsent work')).toHaveCount(0);
  await field(theirs, 'Password').fill(process.env.E2E_PASSWORD!);
  await button(theirs, 'Sign in').click();
  await expect(theirs.getByText(/^Your access to this app has ended\./)).toBeVisible();
  await expect(theirs.getByText(/^Not sent yet: 1 audit\./)).toBeVisible();
  await expectNoSidewaysScroll(theirs);
  const download = theirs.waitForEvent('download');
  await button(theirs, 'Save a copy of unsent work').click();
  const copy = await download;
  expect(copy.suggestedFilename()).toMatch(/^Unsent work .*\.zip$/);
  expect(readFileSync(await copy.path()).includes(Buffer.from(id))).toBe(true);
  expect((await page.request.get(`/api/audits/${id}`)).status()).toBe(404);

  // Somebody else at this phone sees nothing of it, not even at the address where it was.
  await signIn(theirs, 'priya@northside.example');
  await expect(heading(theirs, 'This audit is no longer there')).toBeVisible();
  await theirs.goto('/');
  await expect(heading(theirs, 'Today')).toBeVisible();
  await expect(theirs.getByText('Kitchen checks')).toHaveCount(0);

  await page.getByRole('combobox', { name: 'Which people' }).selectOption('disabled');
  await row(page, 'Tom Lindqvist').click();
  await button(page, 'Enable again').click();
  await expect(page.getByText('Tom Lindqvist can sign in again.', { exact: true })).toBeVisible();
  await theirs.context().clearCookies();
  await theirs.goto('/audits');
  await expect(heading(theirs, 'Sign in')).toBeVisible();
  await signIn(theirs, 'tom@northside.example');
  await expect.poll(async () => (await page.request.get(`/api/audits/${id}`)).status()).toBe(200);
  await expect.poll(async () => (await report(page, id)).answers.length).toBe(1);
});

test('the owner hands over the app and becomes an admin', async ({ phone, other }) => {
  const page = await phone.open('/people');
  await signIn(page);
  await row(page, 'Amara Osei').click();
  await button(page, 'Hand over the app').click();
  const dialog = page.getByRole('dialog', { name: 'Hand over the app' });
  await dialog.getByRole('combobox', { name: 'New owner' }).selectOption({ label: 'Tom Lindqvist' });
  await dialog.getByRole('textbox', { name: 'Your password' }).fill('not my password');
  await dialog.getByRole('button', { name: 'Hand over to Tom Lindqvist' }).click();
  await expect(dialog.getByText('This is not your password. Check it and try again.')).toBeVisible();
  await expectNoSidewaysScroll(page);
  await dialog.getByRole('textbox', { name: 'Your password' }).fill(process.env.E2E_PASSWORD!);
  await dialog.getByRole('button', { name: 'Hand over to Tom Lindqvist' }).click();
  await expect(page.getByText('Tom Lindqvist is the owner of the app now.', { exact: true })).toBeVisible();
  await expect(page.getByRole('row', { name: /^Amara Osei/ })).toContainText('Admin');
  await expect(page.getByRole('row', { name: /^Tom Lindqvist/ })).toContainText('Owner');
  await row(page, 'Tom Lindqvist').click();
  await expect(page.getByRole('region', { name: 'Tom Lindqvist' }).getByRole('textbox')).toHaveCount(0);
  await page.goto('/connections');
  await expect(page.getByText('You have no access to this page')).toBeVisible();

  const theirs = await other.open('/connections');
  await signIn(theirs, 'tom@northside.example');
  await expect(heading(theirs, 'Connections')).toBeVisible();
  await theirs.goto('/people');
  await expect(row(theirs, 'Amara Osei')).toBeVisible();
});
