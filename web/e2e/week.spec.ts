import type { Page } from '@playwright/test';
import type { Bootstrap } from '../src/api/types';
import { expect, expectNoSidewaysScroll, isPhone, signIn } from './app';
import { get, put } from './given';
import { test } from './phone';
import { addSchedule, planned } from './schedules';

// The week view, on a Monday morning.
test.use({ now: new Date('2027-01-18T09:00:00Z') });

const ben = 'ben@northside.example';
const week = (page: Page) => page.getByRole('main');

test('looks at a week, and keeps it in the address', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addSchedule(page, '2027-01-18', { title: 'Morning check', sites: ['Harbour Street', 'Mill Road'], finishBy: '12:00' });
  await addSchedule(page, '2027-01-19', { title: 'Evening check', finishBy: '20:00' });
  await planned(page, 44);
  await page.goto('/schedule');
  await expect(week(page)).toContainText('18 to 24 January 2027');
  await expect(week(page)).toContainText('Mon 18 January, today');
  await expect(week(page)).toContainText('Due 12:00');
  // Two of the same checklist on one day are told apart by their titles.
  await expect(week(page).getByText('Evening check')).toHaveCount(6);
  await expect(week(page).getByText('Food safety')).toHaveCount(8);
  await expect(page.getByRole('link', { name: 'This week' })).toHaveCount(0);
  await expectNoSidewaysScroll(page);

  await page.getByRole('link', { name: 'Next week' }).click();
  await expect(week(page)).toContainText('25 to 31 January 2027');
  await expect(week(page)).not.toContainText('today');
  await page.reload();
  await expect(week(page)).toContainText('25 to 31 January 2027');
  await page.getByRole('searchbox').fill('mill');
  await expect(week(page).getByText('Food safety')).toHaveCount(7);
  await expect(week(page).getByText('Harbour Street')).toHaveCount(0);
  await page.goBack();
  await expect(week(page)).toContainText('18 to 24 January 2027');
  await page.goForward();
  await expect(page.getByRole('searchbox')).toHaveValue('mill');
  await page.getByRole('link', { name: 'This week' }).click();
  await expect(week(page)).toContainText('Mon 18 January, today');
  await expect(page.getByRole('searchbox')).toHaveValue('mill');
  await page.getByLabel('State').selectOption('late');
  await expect(week(page)).toContainText('Nothing in this week matches.');

  // Further ahead than there are audits.
  await page.goto('/schedule?week=2027-06-07');
  await expect(week(page)).toContainText('Nothing is planned in this week.');
  await expect(week(page)).toContainText('for now until Fri 19 March 2027');
  await page.getByRole('link', { name: 'Schedules', exact: true }).click();
  await expect(page.getByRole('table', { name: 'Schedules' })).toContainText('Morning check');
  if (isPhone(page)) await expectNoSidewaysScroll(page);
});

const opened = (page: Page) => page.getByRole('dialog');
const press = (page: Page, name: string) => opened(page).getByRole('button', { name, exact: true }).click();

test('covers one day, skips another with a reason, and takes that back', async ({ server, phone, other }) => {
  server.addPerson(ben);
  const page = await phone.open();
  await signIn(page);
  await addSchedule(page, '2027-01-18', { title: 'Morning check', finishBy: '12:00' });
  await planned(page, 15);
  await page.goto('/schedule');
  const entries = week(page).getByRole('link', { name: 'Food safety' });

  await entries.first().click();
  await expect(opened(page)).toContainText('Mon 18 January 2027. By 12:00');
  await expect(opened(page).getByRole('link', { name: 'Start audit' })).toBeVisible();
  await press(page, 'Cover this day');
  await press(page, 'Cover this day');
  await expect(opened(page).getByLabel('Who does it')).toHaveAccessibleDescription('Pick a person.');
  await opened(page).getByLabel('Who does it').selectOption({ label: 'Ben Hale, not in this schedule' });
  await press(page, 'Cover this day');
  await expect(opened(page)).toContainText('Ben Hale does it on this day.');
  await expect(opened(page)).toContainText('For this day only, given by Amara Osei');
  await expectNoSidewaysScroll(page);
  // It is in the address: a reload keeps it open, and the way back closes it.
  await page.reload();
  await expect(opened(page)).toContainText('Ben Hale');
  await press(page, 'Close');
  await expect(opened(page)).toHaveCount(0);
  await expect(week(page).getByRole('listitem').filter({ hasText: 'Ben Hale' })).toHaveCount(1);

  // Ben has that one and none of the others, and sees nothing to set up.
  const theirs = await other.open();
  await signIn(theirs, ben);
  await theirs.goto('/schedule');
  await expect(week(theirs).getByRole('link', { name: 'Food safety' })).toHaveCount(1);
  await expect(week(theirs).getByRole('link', { name: 'Schedules', exact: true })).toHaveCount(0);
  await week(theirs).getByRole('link', { name: 'Food safety' }).click();
  await expect(opened(theirs).getByRole('link', { name: 'Start audit' })).toBeVisible();
  await expect(opened(theirs).getByRole('button')).toHaveText(['Close']);

  await entries.nth(1).click();
  await press(page, 'Skip this day');
  await press(page, 'Skip this day');
  await expect(opened(page).getByLabel('Reason')).toHaveAccessibleDescription('Type why it is skipped.');
  await opened(page).getByLabel('Reason').fill('Closed for repairs');
  await press(page, 'Skip this day');
  await expect(opened(page)).toContainText('Skipped by Amara Osei');
  await expect(opened(page)).toContainText('Closed for repairs');
  await page.goBack();
  await expect(opened(page)).toHaveCount(0);
  await expect(week(page).getByText('Skipped')).toBeVisible();
  await entries.nth(1).click();
  await press(page, 'Undo skip');
  await expect(opened(page)).toContainText('It is planned for everyone in the schedule.');
  await press(page, 'Close');
  await expect(week(page).getByText('Skipped')).toHaveCount(0);
});

test('two change the same day: the second is told, and sees what the first did', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addSchedule(page, '2027-01-18');
  await planned(page, 15);
  await page.goto('/schedule');
  await week(page).getByRole('link', { name: 'Food safety' }).first().click();
  await press(page, 'Skip this day');
  await opened(page).getByLabel('Reason').fill('Closed');

  const { occurrences, people } = await get<Bootstrap>(page, '/api/bootstrap');
  const tom = people.find(({ name }) => name === 'Tom Lindqvist')!;
  await put(page, `/api/occurrences/${occurrences[0]!.id}/person`, { personId: tom.id, rev: 1 });
  await press(page, 'Skip this day');
  await expect(opened(page)).toContainText('Somebody changed this audit in the meantime.');
  await expect(opened(page)).toContainText('Tom Lindqvist');
  await press(page, 'Give it back to everyone in the schedule');
  await expect(opened(page)).toContainText('It is planned for everyone in the schedule.');
});

test('keeps the week when loading it again fails, and only then', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addSchedule(page, '2027-01-18', { title: 'Morning check', finishBy: '12:00' });
  await planned(page, 15);
  await page.goto('/schedule');
  await expect(week(page).getByText('Food safety').first()).toBeVisible();

  const back = () => page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')) as unknown as void);
  const old = page.getByText('This week may be out of date, because it did not load again.');
  const again = server.next(/^GET \/api\/schedule\/week/, { status: 500, message: 'Something went wrong on the server.' });
  await back();
  await again;
  await expect(old).toBeVisible();
  await expect(week(page).getByText('Food safety').first()).toBeVisible();
  await expect(page.getByText('This week did not load')).toHaveCount(0);
  await page.getByRole('button', { name: 'Load again' }).click();
  await expect(old).toHaveCount(0);

  // Nothing is there to show of the next one. Its problem does not stay over this one.
  const next = server.next(/^GET \/api\/schedule\/week/, { status: 500, message: 'Something went wrong on the server.' });
  await page.getByRole('link', { name: 'Next week' }).click();
  await next;
  await expect(page.getByText('This week did not load')).toBeVisible();
  await page.getByRole('link', { name: 'Previous week' }).click();
  await expect(week(page).getByText('Food safety').first()).toBeVisible();
  await expect(page.getByText('This week did not load')).toHaveCount(0);
  await expect(old).toHaveCount(0);
});
