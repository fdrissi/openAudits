import type { Page } from '@playwright/test';
import type { FailedEmails } from '../src/api/types';
import { expect, expectNoSidewaysScroll, isPhone, question, signIn } from './app';
import { get, mailsTo, put, subjectOf } from './given';
import { test } from './phone';
import { addSchedule, planned } from './schedules';

// The emails that go out by themselves, from a Monday morning on.
const monday = '2027-01-18';
test.use({ now: new Date(`${monday}T09:00:00Z`) });

const amara = 'owner@northside.example';

test('a reminder comes in time, and its link opens the audit after signing in', async ({ server, phone, other }) => {
  let page = await phone.open();
  await signIn(page);
  for (const [checklist, site] of [['Opening checks', 'Mill Road'], ['Food safety', 'Harbour Street']] as const) {
    await addSchedule(page, monday, { title: `Round at ${site}`, checklist, sites: [site], finishBy: '12:00', warns: true, warnNumber: 1 });
  }
  await planned(page, 30);
  expect(mailsTo(server.folder, amara)).toHaveLength(0);
  await phone.close();
  await server.stop();
  server.now = other.now = new Date(`${monday}T11:00:10Z`);
  await server.start();

  // Both of them are in one email.
  await expect.poll(() => mailsTo(server.folder, amara).map(subjectOf)).toEqual(['2 audits due soon']);
  const [reminder] = mailsTo(server.folder, amara);
  expect(reminder!.text).toContain('Due: Monday 18 January 2027, 12:00');
  const links = reminder!.text.match(/https?:\/\/\S+\/start\/[\w-]+/g)!;
  expect(links).toHaveLength(2);
  const which = reminder!.text.indexOf('Mill Road') < reminder!.text.indexOf('Harbour Street') ? 0 : 1;

  page = await other.open(links[which]);
  await expect(page).toHaveURL(/\/sign-in\?back=/);
  await signIn(page);
  await expect(page).toHaveURL(links[which]!);
  await expect(page.getByRole('heading', { name: 'Round at Mill Road' })).toBeVisible();
  await page.getByRole('button', { name: 'Start audit' }).click();
  await expect(question(page, 1)).toBeVisible();
});

test('the weekly email is off until it is switched on in Rules', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await page.goto('/rules');
  const tabs = page.getByRole('navigation', { name: 'Parts of the company' });
  await tabs.getByRole('link', { name: 'Reminders' }).click();
  const box = (on: Page) => on.getByRole('checkbox', { name: /^Weekly email about open actions/ });
  await expect(box(page)).not.toBeChecked();
  await expect(page.getByText('on Monday at 08:00, Europe/London time')).toBeVisible();
  await expectNoSidewaysScroll(page);
  await box(page).click();
  await expect(box(page)).toBeChecked();
  await page.reload();
  await expect(box(page)).toBeChecked();

  // It is ticked only once the server has it.
  await phone.context!.setOffline(true);
  await box(page).click();
  await expect(page.getByRole('main').getByText(/connection/i)).toBeVisible();
  await expect(box(page)).toBeChecked();
  await phone.context!.setOffline(false);
  await box(page).click();
  await expect(box(page)).not.toBeChecked();
  if (isPhone(page)) await page.getByRole('button', { name: 'Menu' }).click();
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Rules' })).toHaveAttribute('aria-current', 'page');
});

test('the page of the schedule says which reminders could not be sent, and sends them again', async ({ server, phone, mail }) => {
  let page = await phone.open();
  await signIn(page);
  await put(page, '/api/connections/mail', mail.settings);
  await addSchedule(page, monday, { title: 'Round at Mill Road', checklist: 'Opening checks', sites: ['Mill Road'], finishBy: '12:00', warns: true, warnNumber: 1 });
  await planned(page, 15);
  await phone.close();
  await server.stop();
  mail.refuses.add(amara);
  server.now = phone.now = new Date(`${monday}T11:00:10Z`);
  await server.start();
  page = await phone.open();
  await expect.poll(async () => (await get<FailedEmails>(page, '/api/emails/failed')).total).toBe(1);

  await page.goto('/schedule');
  const failed = page.getByRole('region', { name: 'Emails that could not be sent' });
  await expect(failed).toContainText('1 reminder email could not be sent');
  await failed.getByRole('button', { name: 'Show' }).click();
  await expect(failed).toContainText('Amara Osei');
  await expect(failed).toContainText('Reminder of an audit that is due soon: Opening checks, Mill Road, Monday 18 January 2027');
  await expectNoSidewaysScroll(page);
  mail.refuses.delete(amara);
  await failed.getByRole('button', { name: 'Try again: Amara Osei' }).click();
  await expect(failed).toHaveCount(0);
  await expect.poll(() => mail.took.map(({ mail }) => subjectOf(mail))).toEqual(['Due Monday 18 January 2027, 12:00: Opening checks, Mill Road']);
});
