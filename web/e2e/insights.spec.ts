import type { Page } from '@playwright/test';
import type { Bootstrap, PeopleList, SaveRole, SaveRule } from '../src/api/types';
import { newId } from '../src/ids';
import { expect, expectNoSidewaysScroll, isPhone, signIn } from './app';
import { cellsOf, monday, someRounds, wordsOf } from './figures';
import { get, giveActions, giveReport, put } from './given';
import { installed, kept, signal, test } from './phone';

test.use({ now: monday });

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const tab = (page: Page) => page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Insights' });
const bySite = 'Average score by site';

test('shows how the period went, and leads to the actions and the trends', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  if (!isPhone(page)) {
    // There Trends has the same.
    await page.goto('/insights?period=week');
    await expect(page).toHaveURL(/\/trends\?period=week$/);
    await expect(page.getByText('18 January 2027, compared with 11 January 2027')).toBeVisible();
    return;
  }
  await tab(page).click();
  await expect(page.getByText('No audits were finished from 1 to 18 January 2027.')).toBeVisible();
  await expect(page.getByRole('heading', { name: bySite })).toHaveCount(0);
  await someRounds(page);
  await page.reload();
  const main = page.getByRole('main');
  await expect(main).toContainText('75%13 points lowerAverage score of 3 audits, 1 to 18 January 202788% from 1 to 18 December 2026');
  await expect(main).toContainText('The month is not over, so it is compared with the same days of the one before.');
  expect(await wordsOf(page, bySite)).toEqual(['Harbour Street 63% was 100%', 'Mill Road 100% was 75%']);
  expect(await wordsOf(page, 'Most failed questions')).toEqual(['Is the fridge cold? Kitchen round 2 of 3 audits', 'Is the floor dry? Kitchen round 1 of 3 audits']);
  await button(page, 'Table').click();
  expect(await cellsOf(page.getByRole('table', { name: bySite }))).toEqual([
    ['Harbour Street 37 points lower', '63%', '100%'],
    ['Mill Road 25 points higher', '100%', '75%'],
  ]);
  await expectNoSidewaysScroll(page);

  await button(page, 'Week').click();
  await expect(page).toHaveURL(/period=week/);
  await expect(main).toContainText('75%25 points higherAverage score of 1 audit, 18 January 202750% from 11 January 2027');
  await button(page, 'Quarter').click();
  await expect(main).toContainText('Average score of 3 audits, 1 to 18 January 2027');

  await page.getByRole('link', { name: 'See trends, print or export' }).click();
  await expect(page).toHaveURL(/\/trends\?period=quarter$/);
  await page.goBack();
  await expect(button(page, 'Quarter')).toHaveAttribute('aria-pressed', 'true');

  await giveActions(page, [{ question: 'Is the mop dry?', due: -2 }, { question: 'Is the broom there?', due: 3 }], 'Harbour Street', { today: monday });
  await page.reload();
  await expect(page.getByRole('link', { name: 'Open actions 2' })).toBeVisible();
  await page.getByRole('link', { name: 'Overdue actions 1' }).click();
  await expect(page.getByText('Is the mop dry?')).toBeVisible();
  await expect(page.getByText('Is the broom there?')).toHaveCount(0);
});

test('shows a few sites until all of them are asked for', async ({ phone, viewport }) => {
  test.skip(viewport!.width >= 768, 'only on a phone');
  const page = await phone.open();
  await signIn(page);
  await someRounds(page);
  for (const n of [1, 2, 3, 4, 5]) {
    await put(page, `/api/sites/${newId()}`, { name: `Kiosk ${n}`, code: `K${n}`, address: '14 Harbour Street' });
    await giveReport(page, { checklist: 'Kitchen round', site: `Kiosk ${n}`, on: '2027-01-12' });
  }
  await tab(page).click();
  const sites = page.getByRole('list', { name: bySite }).getByRole('listitem');
  await expect(sites).toHaveCount(5);
  await button(page, 'Show all 7').click();
  await expect(sites).toHaveCount(7);
  await button(page, 'Week').click();
  await expect(sites).toHaveCount(1);
});

test('shows the last figures of a period without a connection, with their time', async ({ phone, server, viewport }) => {
  test.skip(viewport!.width >= 768, 'only on a phone');
  const first = await phone.open();
  await signIn(first);
  await someRounds(first);
  await tab(first).click();
  await expect(first.getByRole('main')).toContainText('Average score of 3 audits');
  await expect.poll(() => kept(first, 'insights')).toEqual([1]);
  await installed(first);
  await phone.close();

  phone.now = new Date('2027-01-19T07:30:00Z');
  await server.stop();
  const page = await phone.open('/insights');
  await expect(page.getByRole('main')).toContainText('Average score of 3 audits, 1 to 18 January 2027');
  await expect(page.getByText('These are the last figures that this phone loaded.', { exact: false })).toBeVisible();
  await expect(page.getByRole('banner')).toContainText('Mon 18 January, 09:0');
  await button(page, 'Week').click();
  await expect(page.getByText('The figures did not load')).toBeVisible();

  server.now = phone.now;
  await server.start();
  await signal(page);
  await expect(page.getByRole('main')).toContainText('Average score of 1 audit, 18 to 19 January 2027');
  await expect(page.getByRole('banner')).toContainText('Tue 19 January, 07:3');
  await expect(page.getByText('These are the last figures', { exact: false })).toHaveCount(0);
});

test('gives somebody with one site that site only, and takes the figures away with the right to them', async ({ phone, other, viewport }) => {
  test.skip(viewport!.width >= 768, 'only on a phone');
  const page = await phone.open();
  await signIn(page);
  await someRounds(page);
  const { people } = await get<PeopleList>(page, '/api/people?search=tom');
  const { sites } = await get<Bootstrap>(page, '/api/bootstrap');
  const [tom] = people;
  const save = (rev: number, part: object) => put(page, `/api/people/${tom!.id}`, { ...tom!.details!, ...part, rev, password: '', welcome: false });
  await save(tom!.rev + 1, { siteIds: [sites.find(({ name }) => name === 'Harbour Street')!.id] });
  const theirs = await other.open();
  await signIn(theirs, 'tom@northside.example');
  await tab(theirs).click();
  await expect(theirs.getByText('Only the sites and checklists that you may see.', { exact: false })).toBeVisible();
  expect(await wordsOf(theirs, bySite)).toEqual(['Harbour Street 63% was 100%']);
  await expect.poll(() => kept(theirs, 'insights')).toEqual([1]);

  const [partsId, mayId, roleId] = [newId(), newId(), newId()];
  const rule = { permissions: [], parts: [], departmentIds: [], siteIds: [], checklistIds: [], rev: 1 };
  await put(page, `/api/access-rules/${partsId}`, { ...rule, name: 'App and web', kind: 'parts', parts: ['app', 'web'] } satisfies SaveRule);
  await put(page, `/api/access-rules/${mayId}`, { ...rule, name: 'Only audits', kind: 'permissions', permissions: ['do_audits'] } satisfies SaveRule);
  await put(page, `/api/roles/${roleId}`, { name: 'Only audits', type: 'auditor', description: '', ruleIds: [partsId, mayId], rev: 1 } satisfies SaveRole);
  await save(tom!.rev + 2, { roleId });
  await theirs.goto('/insights');
  await expect(theirs.getByText('You have no access to this page')).toBeVisible();
  await expect.poll(() => kept(theirs, 'insights')).toEqual([0]);
  await theirs.goto('/');
  await expect(theirs.getByRole('navigation', { name: 'Main' }).getByRole('link')).toHaveText(['Today', 'Audits', 'Actions']);
});
