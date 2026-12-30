import type { Page } from '@playwright/test';
import { newId } from '../src/ids';
import { expect, expectNoSidewaysScroll, expectTableFits, isPhone, signIn } from './app';
import { ben, mailsTo, messageOf, put, subjectOf, tell } from './given';
import { test } from './phone';

// Messages from whoever manages people, from a Monday morning on, with a server for each test.
const monday = '2027-01-18';
test.use({ now: new Date(`${monday}T09:30:00Z`) });

const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const pick = (page: Page, group: string, name: string) => page.getByRole('group', { name: group, exact: true }).getByRole('button', { name, exact: true });
const row = (page: Page, title: string) => page.getByRole('rowheader', { name: new RegExp(`^${title}`) });
const panel = (page: Page) => page.getByRole('complementary').or(page.getByRole('main'));

async function toMessages(page: Page) {
  await page.goto('/messages/write');
  await expect(page.getByRole('heading', { level: 1, name: 'Messages' })).toBeVisible();
}

test('writes a message, says what is missing at each field, and shows who gets it', async ({ server, phone }) => {
  server.addPerson(ben);
  const page = await phone.open('/messages/write');
  await signIn(page);
  await put(page, `/api/setup/departments/${newId()}`, { name: 'Kitchens', shortName: '', usualStart: '', usualFinish: '', extraTimeBy: 'admin', logoId: '', fixerIds: [] });
  await page.reload();
  await expect(page.getByText('No messages yet.')).toBeVisible();
  await expect(page.getByText('A message shows in the app. An email goes out only when you remind people.')).toBeVisible();
  await button(page, 'New message').click();
  await page.getByLabel('Start date').fill('2027-01-17');
  await page.getByLabel('End date').fill('');
  await page.getByLabel('Start time').fill('');
  await button(page, 'Publish').click();
  for (const text of ['Choose a company.', 'Give the message a title.', 'Write the message.', 'Pick today or a later date.', 'Pick an end date.', 'Pick a start time.']) await expect(page.getByText(text, { exact: true })).toBeVisible();
  await expect(page.getByLabel('Company or department')).toBeFocused();
  await expectNoSidewaysScroll(page);

  await page.getByLabel('Company or department').selectOption({ label: 'All companies' });
  await button(page, 'Publish').click();
  await expect(page.getByText('Pick at least one person.')).toBeVisible();
  // Nobody runs Mill Road, so nobody would get it.
  await pick(page, 'Send to', 'Sites').click();
  await pick(page, 'Sites', 'Mill Road').click();
  await expect(page.getByText('Goes to nobody')).toBeVisible();
  await expect(page.getByText('Nobody runs Mill Road yet.', { exact: true })).toBeVisible();
  await expect(page.getByText('Somebody who starts to run one of these sites while the message is running gets it too.')).toBeVisible();
  await field(page, 'Title').fill('Fridge doors');
  await field(page, 'Message').fill('Keep them shut.\nSee https://example.com/doors for why.');
  await page.getByLabel('Start date').fill(monday);
  await page.getByLabel('End date').fill('2027-01-20');
  await page.getByLabel('Start time').fill('09:00');
  await button(page, 'Publish').click();
  await expect(page.getByText('Nobody runs Mill Road yet. Pick another site, or pick people by name.')).toBeVisible();

  await pick(page, 'Send to', 'People').click();
  await pick(page, 'People', 'Ben Hale').click();
  await pick(page, 'People', 'Amara Osei').click();
  await expect(page.getByText('Goes to 2 people')).toBeVisible();
  await expect(page.getByText('Somebody you add to the team later does not get it.')).toBeVisible();
  await page.getByRole('checkbox', { name: /^Must confirm/ }).check();
  await button(page, 'Preview').click();
  const preview = page.getByRole('region', { name: 'Preview' });
  await expect(preview).toContainText('Amara Osei, today 09:00');
  await expect(preview).toContainText('I have read this');
  await expect(preview.getByRole('link')).toHaveCount(0);
  await expectNoSidewaysScroll(page);

  // A draft is for nobody yet. It is changed later, and goes out then.
  await button(page, 'Save as draft').click();
  await expect(page.getByText('Draft saved.')).toBeVisible();
  await expect(button(page, 'New message')).toBeFocused();
  await expect(page.getByRole('link', { name: /^Messages, / })).toHaveCount(0);
  await expectTableFits(page, 'Messages');
  await pick(page, 'Which messages', 'Published').click();
  await expect(page.getByText('No messages match.')).toBeVisible();
  await pick(page, 'Which messages', 'Drafts').click();
  await page.reload();
  await row(page, 'Fridge doors').getByRole('button').click();
  await expect(field(page, 'Message')).toHaveValue('Keep them shut.\nSee https://example.com/doors for why.');
  await expect(page.getByText('Goes to 2 people')).toBeVisible();
  await field(page, 'Title').fill('Fridge and freezer doors');
  await button(page, 'Publish').click();
  await expect(page.getByText('"Fridge and freezer doors" is published, to 2 people.')).toBeVisible();
  await pick(page, 'Which messages', 'All').click();
  await expect(row(page, 'Fridge and freezer doors')).toBeVisible();
  await row(page, 'Fridge and freezer doors').getByRole('button').click();
  await expect(page.getByText('Read by 0 of 2, confirmed by 0')).toBeVisible();
  await expect(button(page, 'Publish')).toHaveCount(0);
  expect(mailsTo(server.folder, ben)).toEqual([]);
});

test('loses nothing by accident, and deletes a draft only when asked twice', async ({ phone }) => {
  const page = await phone.open('/messages/write');
  await signIn(page);
  await button(page, 'New message').click();
  await field(page, 'Title').fill('Not needed');
  await button(page, 'Save as draft').click();
  await row(page, 'Not needed').getByRole('button').click();
  await button(page, 'Delete this draft').click();
  await button(page, 'Keep it').click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await button(page, 'Delete this draft').click();
  await button(page, 'Delete draft').click();
  await expect(page.getByText('Draft deleted.')).toBeVisible();
  await expect(page.getByText('No messages yet.')).toBeVisible();
});

test('says who read it, reminds the others once a day, copies it and stops it', async ({ server, phone, other }) => {
  server.addPerson(ben);
  const page = await phone.open();
  await signIn(page);
  const id = await tell(page, { to: ['Ben Hale', 'Tom Lindqvist', 'Amara Osei'], mustConfirm: true }, monday);
  const theirs = await other.open();
  await signIn(theirs, ben);
  // One line on Today, and it does not stand in the way of an audit.
  const line = theirs.getByRole('link', { name: 'Please confirm that you have read "Fridge doors"' });
  await expect(line).toBeVisible();
  await expect(theirs.getByRole('link', { name: 'Start audit' }).first()).toBeVisible();
  await line.click();
  await expect(theirs.getByText('Please keep the fridge doors shut.')).toBeVisible();
  await expect.poll(async () => (await messageOf(page, id)).read).toBe(1);

  await toMessages(page);
  await row(page, 'Fridge doors').getByRole('button').click();
  await expect(page.getByText('Read by 1 of 3, confirmed by 0')).toBeVisible();
  await expect(page.getByRole('listitem').filter({ hasText: 'Ben Hale' })).toContainText('Read, not confirmed');
  await theirs.getByRole('button', { name: 'I have read this' }).click();
  await expect(theirs.getByText(/^You confirmed this today at /)).toBeVisible();
  await expect.poll(async () => (await messageOf(page, id)).confirmed).toBe(1);

  await page.reload();
  await row(page, 'Fridge doors').getByRole('button').click();
  await button(page, 'Remind 2 people').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('2 people have not confirmed it yet. Each gets an email of their own, without the names of the others.');
  await expect(dialog).toContainText('Amara Osei, Tom Lindqvist');
  // The answer of the first press is lost. The second one is the same reminder.
  const lost = server.next(/^PUT .*\/reminders\//, 'no reply');
  void button(page, 'Send 2 emails').click();
  await lost;
  await page.reload();
  await row(page, 'Fridge doors').getByRole('button').click();
  await expect(page.getByText(/^A reminder went out today at .* The next one can go tomorrow\.$/)).toBeVisible();
  await expect(button(page, /^Remind/)).toHaveCount(0);
  const tom = 'tom@northside.example';
  await expect.poll(() => mailsTo(server.folder, tom).length).toBe(1);
  await expect.poll(() => mailsTo(server.folder, 'owner@northside.example').length).toBe(1);
  expect(mailsTo(server.folder, ben)).toEqual([]);
  const [mail] = mailsTo(server.folder, tom);
  expect(subjectOf(mail!)).toContain('Fridge doors');
  expect(mail!.raw).not.toMatch(/Ben|Hale/);

  await button(page, 'Copy to a new message').click();
  await expect(field(page, 'Title')).toHaveValue('Fridge doors');
  await expect(page.getByText('Goes to 3 people')).toBeVisible();
  await button(page, 'Cancel').click();

  await row(page, 'Fridge doors').getByRole('button').click();
  await button(page, 'Stop it').click();
  await button(page, 'Stop message').click();
  await expect(page.getByText('The message is stopped.')).toBeVisible();
  await expect(button(page, 'Stop it')).toHaveCount(0);
  await expect(page.getByText('Read by 1 of 3, confirmed by 1')).toBeVisible();
  await theirs.reload();
  await expect(theirs.getByText('No messages')).toBeVisible();
});

test('counts a daily one for each day', async ({ server, phone, other }) => {
  server.addPerson(ben);
  let page = await phone.open();
  await signIn(page);
  const id = await tell(page, { to: ['Ben Hale'], frequency: 'daily', title: 'Wash your hands', endOn: '2027-01-20' }, monday);
  let theirs = await other.open('/messages');
  await signIn(theirs, ben);
  await theirs.goto('/messages');
  await theirs.getByRole('button', { name: /Wash your hands/ }).click();
  await expect.poll(async () => (await messageOf(page, id)).read).toBe(1);
  await phone.close();
  await other.close();
  await server.stop();

  server.now = phone.now = other.now = new Date('2027-01-19T09:30:00Z');
  await server.start();
  page = await phone.open('/messages/write');
  await row(page, 'Wash your hands').getByRole('button').click();
  await expect(page.getByRole('heading', { name: 'Read by 0 of 1', exact: true })).toBeVisible();
  await expect(button(page, 'Later day')).toBeDisabled();
  await button(page, 'Earlier day').click();
  await expect(page.getByText('Mon 18 January', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Read by 1 of 1', exact: true })).toBeVisible();
  await expect(button(page, 'Earlier day')).toBeDisabled();
  // The one who has not read it today can be reminded there, not next to the count of another day.
  await expect(button(page, 'Remind Ben Hale')).toHaveCount(0);
  await button(page, 'Later day').click();
  await expect(button(page, 'Remind Ben Hale')).toBeVisible();
  await expectNoSidewaysScroll(page);
  // It is unread anew.
  theirs = await other.open('/messages');
  await expect(theirs.getByRole('button', { name: /^Unread: Wash your hands/ })).toBeVisible();
  await expect(theirs.getByRole('button', { name: /Wash your hands/ })).toHaveCount(1);
});

test('leads from your messages to writing one, for whoever may', async ({ phone, other }) => {
  const write = (page: Page) => page.getByRole('link', { name: 'Write a message', exact: true });
  const page = await phone.open('/messages');
  await signIn(page);
  await expect(page.getByText('No messages', { exact: true })).toBeVisible();
  const theirs = await other.open('/messages');
  await signIn(theirs, 'priya@northside.example');
  await expect(theirs.getByText('No messages', { exact: true })).toBeVisible();
  await expect(write(theirs)).toHaveCount(0);
  // The phone app has no way to what is set up, as everywhere else.
  if (isPhone(page)) return expect(write(page)).toHaveCount(0);
  await write(page).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Messages' })).toBeVisible();
  await expect(button(page, 'New message')).toBeVisible();
});

test('is not there for somebody who only does audits, by the menu or by its address', async ({ server, phone }) => {
  server.addPerson(ben);
  const page = await phone.open();
  await signIn(page, ben);
  if (isPhone(page)) await page.goto('/reports');
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(page.locator('a[href="/messages/write"]')).toHaveCount(0);
  await page.goto('/messages/write');
  await expect(panel(page).first()).toContainText('Messages');
  await expect(button(page, 'New message')).toHaveCount(0);
  for (const path of ['', '/places', '/places/all']) expect((await page.request.get(`/api/messages${path}`)).status(), path).toBe(403);
  expect((await page.request.get('/api/emails/failed')).status()).toBe(403);
});

test('says that reminders did not arrive, and sends them again', async ({ server, phone, mail }) => {
  server.addPerson(ben);
  const page = await phone.open();
  await signIn(page);
  expect((await page.request.put('/api/connections/mail', { data: mail.settings, headers: { Origin: server.url } })).ok()).toBe(true);
  const id = await tell(page, { to: ['Ben Hale', 'Tom Lindqvist'] }, monday);
  await toMessages(page);
  await expect(page.getByText(/could not be sent/)).toHaveCount(0);
  mail.refuses.add(ben).add('tom@northside.example');
  await row(page, 'Fridge doors').getByRole('button').click();
  await button(page, 'Remind 2 people').click();
  await button(page, 'Send 2 emails').click();
  await expect(page.getByText('The reminder is on its way to 2 people.')).toBeVisible();
  await expect.poll(async () => ((await (await page.request.get('/api/emails/failed')).json()) as { total: number }).total).toBe(2);

  await toMessages(page);
  const failed = page.getByRole('region', { name: 'Emails that could not be sent' });
  await expect(failed).toContainText('2 reminder emails could not be sent');
  await button(page, 'Show').click();
  await expect(failed.getByRole('listitem')).toHaveCount(2);
  await expect(failed).toContainText('Ben Hale');
  await expect(failed).toContainText('Reminder of a message: Fridge doors');
  await expectNoSidewaysScroll(page);
  mail.refuses.delete(ben);
  await failed.getByRole('button', { name: 'Try again: Ben Hale' }).click();
  await expect(page.getByText('1 email will be tried again now. What fails once more comes back here.')).toBeVisible();
  await expect(failed).toContainText('1 reminder email could not be sent');
  await expect.poll(() => mail.took.filter(({ to }) => to.includes(ben)).length).toBe(1);
  expect((await messageOf(page, id)).reminder.today).toBe(true);

  // Email delivery has the same list. Nothing about it is on the page of the schedule, whose emails all went out.
  await page.goto('/report-design?part=email');
  await expect(failed).toContainText('1 email could not be sent');
  await page.goto('/schedule');
  await expect(page.getByRole('heading', { level: 1, name: 'Schedule' })).toBeVisible();
  await expect(failed).toHaveCount(0);
});
