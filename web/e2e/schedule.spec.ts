import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import type { SiteDetails } from '../src/api/types';
import { newId } from '../src/ids';
import { expect, expectNoSidewaysScroll, isPhone, signIn } from './app';
import { test } from './phone';
import { put } from './given';
import { addSchedule, fillForm, pick, section, weekOf } from './schedules';

// A schedule from its form on, each time with a server and a browser of its own, on a Monday morning.
test.use({ now: new Date('2027-01-18T09:00:00Z') });

const summary = (page: Page) => section(page, 'Summary');

test('makes a schedule from the form, and changes, stops and copies it', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await page.goto('/checklists');
  if (isPhone(page)) await page.getByRole('button', { name: 'Menu' }).click();
  await page.getByRole('link', { name: 'Schedule', exact: true }).click();
  await expect(page.getByText('Nothing is planned in this week.')).toBeVisible();
  await page.getByRole('link', { name: 'Schedules', exact: true }).click();
  await expect(page.getByText('No schedules yet.')).toBeVisible();
  await page.getByRole('link', { name: 'New schedule' }).click();

  // An empty one is not saved, and says what is missing beside each field.
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(page.getByLabel('Title')).toBeFocused();
  await expect(section(page, 'Details')).toContainText('Type a title.');
  await expect(section(page, 'What')).toContainText('Pick a checklist');
  await expect(section(page, 'Where')).toContainText('Pick at least one site');
  await expect(section(page, 'Who')).toContainText('Pick at least one person');
  await expect(section(page, 'When')).toContainText('Pick how often');
  await expect(summary(page)).toContainText('5 things to put right on the form.');

  await page.getByLabel('Title').fill('Weekly food check');
  await page.getByLabel('Checklist', { exact: false }).selectOption({ label: 'Food safety' });
  await pick(page, 'Sites', 'Harbour Street').click();
  await page.getByRole('searchbox', { name: 'Search sites' }).fill('MR');
  await expect(pick(page, 'Sites', 'Station Kiosk')).toHaveCount(0);
  await pick(page, 'Sites', 'Mill Road').click();
  await pick(page, 'People', 'Amara Osei').click();
  await pick(page, 'How often', 'Weekly').click();
  await expect(pick(page, 'On these days', 'Tuesday')).toHaveAttribute('aria-pressed', 'true');
  await page.getByLabel('Finish by').fill('15:00');
  await expect(summary(page)).toContainText('Food safety at 2 sites, every Tuesday by 15:00, starting 19 January');
  await expect(summary(page)).toContainText('106 audits in the first 12 months');
  await expect(summary(page)).not.toContainText('put right');
  await expectNoSidewaysScroll(page);
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(page.getByText('Weekly food check is planned.')).toBeVisible();
  const list = page.getByRole('table', { name: 'Schedules' });
  await expect(list).toContainText('Every Tuesday by 15:00');
  await expect(list).toContainText('Tue 19 January');

  // Changed from next week on.
  await list.getByRole('link', { name: 'Weekly food check' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Change schedule' })).toBeVisible();
  await pick(page, 'On these days', 'Tuesday').click();
  await pick(page, 'On these days', 'Friday').click();
  await page.getByLabel('The change counts from').fill('2027-01-25');
  await expect(summary(page)).toContainText('every Friday by 15:00, starting 29 January');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Weekly food check is changed.')).toBeVisible();
  // Tomorrow is before the change.
  await expect(list).toContainText('Tue 19 January');

  await list.getByRole('link', { name: 'Weekly food check' }).click();
  await page.getByRole('button', { name: 'Stop this schedule' }).click();
  const sheet = page.getByRole('dialog');
  await sheet.getByLabel('First day without audits').fill('2027-01-19');
  await sheet.getByRole('button', { name: 'Stop schedule' }).click();
  await expect(page.getByText('Weekly food check stops.')).toBeVisible();
  await expect(page.getByText('No schedules yet.')).toBeVisible();
  await page.getByLabel('Which schedules').selectOption('stopped');
  await expect(list).toContainText('Tue 19 January 2027');
  await list.getByRole('link', { name: 'Weekly food check' }).click();
  await expect(page.getByText('Stopped: no audits from Tue 19 January 2027 on.')).toBeVisible();

  await page.getByRole('link', { name: 'Copy' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'New schedule' })).toBeVisible();
  await expect(page.getByLabel('Title')).toHaveValue('Weekly food check');
  await expect(pick(page, 'On these days', 'Friday')).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(list).toContainText('Every Friday by 15:00');
});

test('names the days another schedule has already before it saves', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await fillForm(page, { title: 'Weekly food check' });
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(page.getByText('Weekly food check is planned.')).toBeVisible();

  // Saved at once, before the note could come by itself: it is held once.
  await fillForm(page, { title: 'Another check' });
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(summary(page)).toContainText('Harbour Street already has Weekly food check on Tue 19 January.');
  await expect(summary(page)).toContainText('Read what is new above, then save again.');
  await expect(page).toHaveURL(/\/schedule\/new$/);
  // What goes wrong after that is not hidden behind it.
  await page.context().setOffline(true);
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(summary(page)).toContainText('The server cannot be reached.');
  await expect(summary(page)).not.toContainText('Read what is new');
  await page.context().setOffline(false);
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(page.getByText('Another check is planned.')).toBeVisible();
});

test('refuses a rule that gives no day and says why', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await page.goto('/schedule/new');
  await pick(page, 'How often', 'Weekly').click();
  await pick(page, 'On these days', 'Tuesday').click();
  await pick(page, 'On these days', 'Friday').click();
  await page.getByLabel('Ends').selectOption('date');
  await page.getByLabel('Last date').fill('2027-01-20');
  await expect(summary(page)).toContainText('No dates yet.');
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(section(page, 'When')).toContainText('no day');
});

test('does not promise a day that is over, and the server plans nothing for it', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  // It is Monday evening there.
  await put(page, `/api/setup/sites/${newId()}`, { name: 'Queens Wharf', departmentId: '', code: 'QW', address: '', postcode: '', timeZone: 'Pacific/Auckland', latitude: null, longitude: null, to: [], cc: [], bcc: [], tagIds: [], usualFixerId: '' } satisfies SiteDetails);
  const all = ['Harbour Street', 'Queens Wharf'];
  await fillForm(page, { title: 'Daily check', often: 'Daily', sites: all });
  await expect(summary(page)).toContainText('starting 19 January');
  await expect(summary(page)).not.toContainText('Today is over');
  await page.getByLabel('Start date').fill('2027-01-18');
  await page.getByLabel('Finish by').fill('17:00');
  const some = 'Today is over at 1 of the 2 sites. That site starts on Tuesday 19 January.';
  await expect(summary(page)).toContainText(some);
  await expect(summary(page)).toContainText('starting 18 January');
  await expect(summary(page)).toContainText('729 audits in the first 12 months');
  await pick(page, 'Sites', 'Queens Wharf').click();
  await expect(summary(page)).toContainText('365 audits in the first 12 months');
  await expect(summary(page)).not.toContainText('Today is over');
  await pick(page, 'Sites', 'Queens Wharf').click();

  // The form stays open until the evening.
  await page.clock.fastForward('08:01:00');
  await expect(summary(page)).toContainText('Today is over at 17:00, so the first audit is on Tuesday 19 January.');
  await expect(summary(page)).toContainText('starting 19 January');
  await expect(summary(page)).not.toContainText('18 January');
  await expect(summary(page)).toContainText('730 audits in the first 12 months');
  await expectNoSidewaysScroll(page);
  await page.getByLabel('Finish by').fill('23:00');
  await expect(summary(page)).toContainText(some);

  // At the server it is still the morning, and this time is over there too.
  await page.getByLabel('Finish by').fill('08:00');
  await expect(summary(page)).toContainText('Today is over at 08:00, so the first audit is on Tuesday 19 January.');
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(page.getByText('Daily check is planned.')).toBeVisible();
  await addSchedule(page, '2027-01-18', { title: 'Evening check', checklist: 'Opening checks', sites: all });
  const firstDays = async () => {
    const week = await weekOf(page, '2027-01-18');
    return ['Daily check', 'Evening check'].map((title) => all.map((site) => week.filter((one) => one.title === title && one.site === site).map(({ day }) => day).sort()[0]));
  };
  await expect.poll(firstDays).toEqual([['2027-01-19', '2027-01-19'], ['2027-01-18', '2027-01-19']]);
});

test('imports schedules from a file, one of them wrong and one planned twice', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addSchedule(page, '2027-01-18', { title: 'Daily check' });
  await page.goto('/schedule/all');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const heading = (name: string) => page.getByRole('heading', { name, exact: true });
  await button('Import').click();
  await expect(heading('Import schedules')).toBeFocused();
  for (const [name, type] of [['Excel template', 'xlsx'], ['CSV template', 'csv']] as const) {
    const download = page.waitForEvent('download');
    await button(name).click();
    expect((await download).suggestedFilename()).toBe(`Schedules template.${type}`);
  }
  const choose = (rows: string[]) =>
    page.getByLabel('Choose the file with the schedules').setInputFiles({ name: 'Schedules.csv', mimeType: 'text/csv', buffer: Buffer.from(rows.join('\r\n')) });
  const count = (name: string) => page.locator('dl > div').filter({ has: page.getByText(name, { exact: true }) }).locator('dd');
  const rows = (name: string) => page.getByRole('region', { name, exact: true }).last();

  await choose(['Title;Checklist', 'Round;Food safety']);
  await expect(page.getByText('This file has no columns with these headings: Sites, People, How often, Start date, Finish by. Use the headings of the template.')).toBeVisible();

  const file = [
    'Title;Checklist;Sites;People;How often;Weekdays;Start date;Finish by;Lock after the due date',
    'Friday round;Food safety;HS, MR;Amara Osei;weekly;Friday;2027-01-18;15:00;',
    'Kitchen;Opening checks;"MR; SK";Amara Osei;weekly;Monday, Thursday;2027-01-18;11:30;yes',
    'Opening;Food safety;HS;owner@northside.example;daily;;2027-01-19;08:30;',
  ];
  await choose(file);
  await expect(heading('What this file does')).toBeFocused();
  await expect(count('New')).toHaveText('2');
  await expect(count('To correct')).toHaveText('1');
  await expect(rows('To correct')).toContainText('Row 2');
  await expect(rows('To correct')).toContainText('Sites: There is no site with the code or name HS, MR. Put a semicolon between two of them.');
  await expect(rows('New')).toContainText('Opening checks at 2 sites, every Monday and Thursday by 11:30, starting 18 January.');
  await expect(rows('New')).toContainText('For Amara Osei. At Mill Road, Station Kiosk.');
  await expect(rows('New, with an audit that is planned twice')).toContainText('Harbour Street already has Daily check, first on Tue 19 January.');
  await expectNoSidewaysScroll(page);

  const download = page.waitForEvent('download');
  await button('Download the rows to correct').click();
  const wrong = await download;
  expect(wrong.suggestedFilename()).toBe('Schedules to correct.csv');
  const text = readFileSync(await wrong.path(), 'utf8');
  expect(text).toContain('Friday round');
  expect(text).not.toContain('Kitchen');

  // The answer is lost once. Trying again adds nothing twice.
  const lost = server.next(/^POST .*\/import\?plan=/, 'no reply');
  await button('Add 2 schedules').click();
  await lost;
  await server.stop();
  await server.start();
  await expect(page.getByText('The server cannot be reached. Check your connection and try again.')).toBeVisible();
  await button('Add 2 schedules').click();
  await expect(page.getByText('Something changed since this file was checked, so nothing was saved this time. This is what it would do now.')).toBeVisible();
  await expect(count('There already')).toHaveText('2');
  await expect(button('Add 2 schedules')).toHaveCount(0);
  await button('Cancel').click();
  await expect(button('Import')).toBeFocused();
  await expect(page.getByText('3 schedules', { exact: true })).toBeVisible();

  // The row that was wrong comes in once it is right.
  await button('Import').click();
  await choose([file[0]!, file[1]!.replace('HS, MR', '"HS; MR"')]);
  await button('Add 1 schedule').click();
  await expect(page.getByText('1 schedule added.', { exact: true })).toBeVisible();
  const list = page.getByRole('table', { name: 'Schedules' });
  await expect(list).toContainText('Friday round');
  await expect(list).toContainText('Every Friday by 15:00');
  await page.getByRole('link', { name: 'Week', exact: true }).click();
  await expect(page.getByRole('main')).toContainText('Opening checks');
});
