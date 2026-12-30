import type { Locator, Page } from '@playwright/test';
import type { Bootstrap, PeopleList } from '../src/api/types';
import { newId } from '../src/ids';
import { expect, expectNoSidewaysScroll, expectTableFits, isPhone, signIn } from './app';
import { addChecklist, ask, contentOf, idOfChecklist } from './checklists';
import { cellsOf, monday, someRounds } from './figures';
import { get, giveActions, giveReport, put } from './given';
import { pdfPages } from './pdf';
import { test } from './phone';
import { addSchedule } from './schedules';
import { openZip, sheetRows } from './zip';

// Each test has a server and a browser of its own.
test.use({ now: monday });

const button = (page: Page | Locator, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const part = (page: Page, name: string) => page.locator('section').filter({ has: page.getByRole('heading', { level: 2, name, exact: true }) });
const table = (page: Page, name: string) => page.getByRole('table', { name, exact: true });

// The words of each site, from the table or from the list that a phone has instead.
async function sitesOn(page: Page): Promise<string[]> {
  if (!isPhone(page)) return (await cellsOf(table(page, 'Score by site'))).map((cells) => cells.join(' '));
  const items = part(page, 'Score by site').locator('ul > li').filter({ has: page.getByRole('heading', { level: 3 }) });
  return (await items.allInnerTexts()).map((text) => text.replace(/\s+/g, ' ').trim());
}

// The kitchen rounds, a second checklist at one of the two sites, and one question that failed twice.
async function someWork(page: Page): Promise<void> {
  await someRounds(page);
  await addChecklist(page, 'Fire doors', contentOf(['Doors', ask('Do all fire doors shut?'), ask('Are the exits free?')]));
  await giveReport(page, { checklist: 'Fire doors', on: '2027-01-15', failed: [2], skipped: [1] });
  await giveReport(page, { checklist: 'Kitchen round', site: 'Mill Road', on: '2027-01-08', failed: [3] });
}

test('shows how each site stands, what fails again and again, and what comes next', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await someWork(page);
  await giveActions(page, [{ question: 'Is the grease trap empty?', due: -4 }, { question: 'Is the fly screen whole?', due: 3 }], 'Mill Road', { today: monday, checklist: 'Pest control' });
  await addSchedule(page, '2027-01-18', { checklist: 'Fire doors', title: 'Doors each day' });
  await expect.poll(async () => (await get<unknown[]>(page, '/api/schedule/next')).length).toBe(5);
  await page.goto('/');
  if (isPhone(page)) await page.goto('/overview');
  else await page.getByRole('link', { name: 'Overview', exact: true }).click();
  await expect(page.getByText('Mon 18 January 2027, 09:0', { exact: false })).toBeVisible();
  // (0 + 75) / 2 is 37.5, and (75 + 0) / 2 as well.
  await expect
    .poll(() => sitesOn(page))
    .toEqual(
      isPhone(page)
        ? ['Harbour Street Fire doors 0% 1 failed, 1 N/A, Fri 15 Jan Kitchen round 75% 1 failed, Today Average of these 38%', 'Mill Road Kitchen round 75% 1 failed, Fri 8 Jan Pest control 0% 2 failed, Wed 13 Jan Average of these 38%']
        : ['Harbour Street 0% 1 failed, 1 N/A Fri 15 Jan 75% 1 failed Today 38%', 'Mill Road 75% 1 failed Fri 8 Jan 0% 2 failed Wed 13 Jan 38%'],
    );
  // At Harbour Street the last three were on 10 December, 11 and 18 January, at Mill Road on 3 and 29 December, 5 and 8 January.
  const repeats = (await cellsOf(table(page, 'Repeat failures'))).map((cells) => cells.join(' '));
  expect(repeats).toEqual(
    isPhone(page)
      ? ['Is the fridge cold? Harbour Street, Kitchen round Pass Fail Fail 2 of 3', 'Is the ice clean? Mill Road, Kitchen round Pass Fail Pass Fail 2 of 4']
      : ['Is the fridge cold? Harbour Street, Kitchen round Pass Fail Fail 2 of 3', 'Is the ice clean? Mill Road, Kitchen round Pass Fail Pass Fail 2 of 4'],
  );
  await expect(part(page, 'Overdue actions').getByRole('listitem')).toHaveText([/Is the grease trap empty\?Mill Road, Amara Osei\s*4 days late/]);
  await expect(part(page, 'Upcoming audits').getByRole('listitem')).toHaveText([/^Today 17:00Fire doors, Harbour StreetAmara Osei$/, /^Tue 19 Jan/, /^Wed 20 Jan/, /^Thu 21 Jan/, /^Fri 22 Jan/]);
  await expectNoSidewaysScroll(page);
  await expectTableFits(page, 'Repeat failures');
  if (!isPhone(page)) await expectTableFits(page, 'Score by site');

  // The question with the days of these audits and the site.
  await table(page, 'Repeat failures').getByRole('link', { name: 'Is the fridge cold?' }).click();
  await expect(page.getByText('10 December 2026 to 18 January 2027, compared with 31 October to 9 December 2026')).toBeVisible();
  await expect(page.getByText('Filters: Site: Harbour Street.')).toBeVisible();
  await expect(table(page, 'Audits in which it failed').getByRole('link')).toHaveCount(2);
  await page.goBack();
  await part(page, 'Upcoming audits').getByRole('link', { name: 'Fire doors, Harbour Street' }).first().click();
  await expect(page.getByRole('dialog').getByText('Fire doors').first()).toBeVisible();
  await page.goBack();
  await part(page, 'Overdue actions').getByRole('link', { name: 'See all actions' }).click();
  await expect(page).toHaveURL(/\/actions\?show=overdue/);
  await expect(page.getByText('Is the grease trap empty?').filter({ visible: true }).first()).toBeVisible();
});

test('exports and prints what is on screen', async ({ phone, browserName }, info) => {
  const page = await phone.open();
  await signIn(page);
  await someWork(page);
  await page.goto('/overview');
  await expect(table(page, 'Repeat failures')).toBeVisible();
  const arriving = page.waitForEvent('download');
  await button(page, 'Export').click();
  const file = await arriving;
  expect(file.suggestedFilename()).toBe('Overview 2027-01-18.xlsx');
  const path = info.outputPath('overview.xlsx');
  await file.saveAs(path);
  expect([...openZip(path).read('xl/workbook.xml').toString().matchAll(/<sheet name="([^"]*)"/g)].map(([, name]) => name)).toEqual(['Score by site', 'Latest audits', 'Repeat failures']);
  const [scores, latest, repeats] = [1, 2, 3].map((n) => sheetRows(path, n));
  expect(scores).toEqual([
    ['Site', 'Fire doors', 'Kitchen round', 'Average of these'],
    ['Harbour Street', 0, 0.75, 0.38],
    ['Mill Road', '', 0.75, 0.75],
  ]);
  const shown = await sitesOn(page);
  for (const [i, [site, ...cells]] of scores!.slice(1).entries()) {
    expect(shown[i]).toContain(String(site));
    for (const cell of cells) if (cell !== '') expect(shown[i]).toContain(`${Math.round(Number(cell) * 100)}%`);
  }
  expect(latest!.slice(1).map(([site, checklist, , ...rest]) => [site, checklist, ...rest])).toEqual([
    ['Harbour Street', 'Fire doors', 'Amara Osei', 0, 1, 1, 0],
    ['Harbour Street', 'Kitchen round', 'Amara Osei', 0.75, 1, 0, 1],
    ['Mill Road', 'Kitchen round', 'Amara Osei', 0.75, 1, 0, 0],
  ]);
  // The file has the newest first, and the screen has it at the end.
  const rows = repeats!.slice(1).map(([question, site, checklist, failed, of, ...how]) => [question, `${site}, ${checklist}`, how.filter(Boolean).reverse().join(' '), `${failed} of ${of}`].join(' '));
  expect(rows).toEqual((await cellsOf(table(page, 'Repeat failures'))).map((cells) => cells.join(' ')));

  if (browserName !== 'chromium') return;
  const pages = pdfPages(await page.pdf({ format: 'A4' }));
  const text = pages.map(({ text }) => text).join(' ');
  expect(text).toContain('Mill Road');
  expect(text).toContain('Average of these');
  expect(text).toMatch(/Pass Fail Pass Fail 2 of 4/);
  expect(text).not.toMatch(/Sign out|Export|See all|See trends|Open the schedule/);
  expect(pages.every(({ text }) => text.includes('Northside. Overview, Mon 18 January 2027'))).toBe(true);
});

test('pages through the sites, and shows the checklists that were chosen', async ({ phone }) => {
  test.slow();
  const page = await phone.open();
  await signIn(page);
  for (const n of [1, 2, 3, 4, 5, 6, 7, 8]) {
    await addChecklist(page, `Round ${n}`, contentOf(['Part', ask(`Is point ${n} right?`)]));
    // The last two are used less than the others.
    for (const on of ['2027-01-11', ...(n < 7 ? ['2027-01-12'] : [])]) await giveReport(page, { checklist: `Round ${n}`, on });
  }
  for (let n = 1; n <= 20; n++) {
    await put(page, `/api/sites/${newId()}`, { name: `Kiosk ${String(n).padStart(2, '0')}`, code: `K${n}`, address: '14 Harbour Street' });
    await giveReport(page, { checklist: 'Round 1', site: `Kiosk ${String(n).padStart(2, '0')}`, on: '2027-01-12' });
  }
  // A phone shows a few sites first.
  await page.goto('/overview');
  if (isPhone(page)) await button(page, 'Show all 20').click();
  await expect(page.getByText('1 to 20 of 21 sites')).toBeVisible();
  const first = async () => (await sitesOn(page))[0] ?? '';
  expect((await first()).match(/100%/g)).toHaveLength(7);
  await button(page, '2 more checklists').click();
  const sheet = page.getByRole('dialog');
  await sheet.getByRole('checkbox', { name: 'Round 8' }).check();
  await expect(sheet.getByText('Pick no more than 6.')).toBeVisible();
  await expect(button(sheet, 'Show these')).toBeDisabled();
  for (const n of [1, 2, 3, 4, 5]) await sheet.getByRole('checkbox', { name: `Round ${n}` }).uncheck();
  await button(sheet, 'Show these').click();
  await expect(page).toHaveURL(/columns=/);
  await expect.poll(async () => (await first()).match(/100%/g)).toHaveLength(3);
  await page.getByRole('link', { name: 'Next sites' }).click();
  await expect(page.getByText('21 to 21 of 21 sites')).toBeVisible();
  // None of the chosen ones is used at this site, so it shows what there is.
  expect(await first()).toContain('Kiosk 20');
  await page.goBack();
  await expect(page.getByText('1 to 20 of 21 sites')).toBeVisible();
  await expect.poll(async () => (await first()).match(/100%/g)).toHaveLength(3);
  await page.reload();
  await expect.poll(async () => (await first()).match(/100%/g)).toHaveLength(3);
  await button(page, '6 more checklists').click();
  await button(page.getByRole('dialog'), 'Show the ones used most').click();
  await expect.poll(async () => (await first()).match(/100%/g)).toHaveLength(7);
});

test('has a page of its own for many repeat failures', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  const count = 53;
  await addChecklist(page, 'Long round', contentOf(['Part', ...Array.from({ length: count }, (_, i) => ask(`Is point ${i + 1} right?`))]));
  const failed = Array.from({ length: count }, (_, i) => i + 1);
  for (const on of ['2027-01-11', '2027-01-12']) await giveReport(page, { checklist: 'Long round', on, failed });
  await giveReport(page, { checklist: 'Long round', on: '2027-01-13', failed: [7] });
  await page.goto('/overview');
  await expect(table(page, 'Repeat failures').getByRole('link')).toHaveCount(10);
  // The one that failed most stands first.
  await expect(table(page, 'Repeat failures').getByRole('link').first()).toHaveText('Is point 7 right?');
  await page.getByRole('link', { name: 'See all 53 repeat failures' }).click();
  await expect(page.getByText('1 to 50 of 53 questions')).toBeVisible();
  await page.getByRole('link', { name: 'Next questions' }).click();
  await expect(page.getByText('51 to 53 of 53 questions')).toBeVisible();
  await expect(table(page, 'Repeat failures').getByRole('link')).toHaveCount(3);
  await expectNoSidewaysScroll(page);
  await expectTableFits(page, 'Repeat failures');
  await page.getByRole('main').getByRole('link', { name: 'Overview' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeVisible();
});

test('shows somebody with one site only that one', async ({ phone, other }) => {
  const page = await phone.open();
  await signIn(page);
  await someWork(page);
  await giveActions(page, [{ question: 'Is the grease trap empty?', due: -4 }], 'Mill Road', { today: monday });
  const { people } = await get<PeopleList>(page, '/api/people?search=tom');
  const { sites } = await get<Bootstrap>(page, '/api/bootstrap');
  const [tom] = people;
  await put(page, `/api/people/${tom!.id}`, { ...tom!.details!, siteIds: [sites.find(({ name }) => name === 'Harbour Street')!.id], rev: tom!.rev + 1, password: '', welcome: false });
  const kitchen = await idOfChecklist(page, 'Kitchen round');
  const theirs = await other.open();
  await signIn(theirs, 'tom@northside.example');
  await theirs.goto(`/overview?columns=${kitchen}`);
  await expect(theirs.getByText('Only the sites and checklists that you may see.')).toBeVisible();
  await expect.poll(async () => (await sitesOn(theirs)).map((text) => text.split(' ').slice(0, 2).join(' '))).toEqual(['Harbour Street']);
  await expect(theirs.getByRole('main')).not.toContainText('Mill Road');
  await expect(part(theirs, 'Overdue actions')).toContainText('No action is over its date.');
});

test('is empty in words, and says which part did not load', async ({ phone, browserName }) => {
  const page = await phone.open();
  await signIn(page);
  await page.goto('/overview');
  await expect(page.getByText('No audits were finished yet.', { exact: false })).toBeVisible();
  await expect(page.getByText('No question failed more than once', { exact: false })).toBeVisible();
  await expect(page.getByText('No action is over its date.')).toBeVisible();
  await expect(page.getByText('No audit is planned.')).toBeVisible();
  // There a page with a service worker cannot have one answer changed.
  if (browserName === 'webkit') return;
  await page.route('**/api/results/repeats*', (route) => route.fulfill({ status: 503, json: { error: { message: 'Busy' } } }));
  await page.reload();
  await expect(part(page, 'Repeat failures').getByText('This part did not load.', { exact: false })).toBeVisible();
  await expect(page.getByText('No audit is planned.')).toBeVisible();
  await page.unroute('**/api/results/repeats*');
  await button(part(page, 'Repeat failures'), 'Try again').click();
  await expect(page.getByText('No question failed more than once', { exact: false })).toBeVisible();
});
