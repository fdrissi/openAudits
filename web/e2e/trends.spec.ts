import type { Locator, Page } from '@playwright/test';
import type { Bootstrap, ExtraFieldDetails, PeopleList, SaveRole, SaveRule, SetUp } from '../src/api/types';
import { newId } from '../src/ids';
import { expect, expectNoSidewaysScroll, expectTableFits, isPhone, signIn } from './app';
import { addChecklist, ask, change, contentOf, idOfChecklist } from './checklists';
import { cellsOf, monday, someRounds, wordsOf } from './figures';
import { get, giveReport, put } from './given';
import { pdfPages } from './pdf';
import { test } from './phone';
import { openZip, sheetRows } from './zip';

// Each test has a server and a browser of its own.
test.use({ now: monday });

const button = (page: Page | Locator, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const which = (page: Page, name: string) => page.getByRole('combobox', { name, exact: true });
const table = (page: Page, name: string) => page.getByRole('table', { name, exact: true });
const compared = 'This period and the one before';
const answered = 'Answers to each question';
const tableOf = (page: Page, part: 'comparison' | 'answers') => page.getByRole('group', { name: `Show the ${part} as` }).getByRole('button', { name: 'Table' });

test('compares a period with the one before, and keeps the filters in the address', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await someRounds(page);
  await page.goto('/trends');
  await expect(page.getByText('1 to 18 January 2027, compared with 1 to 18 December 2026', { exact: true })).toBeVisible();
  await expect(page.getByText('The month is not over, so it is compared with the same days of the one before.')).toBeVisible();
  // (75 + 50 + 100) / 3 is 75, and (100 + 75) / 2 is 87.5.
  const summary = async () => (await cellsOf(table(page, 'Summary'))).map((cells) => cells.join(' ').split(' ').toSorted().join(' '));
  const inAnyOrder = (...rows: string[]) => rows.map((row) => row.split(' ').toSorted().join(' '));
  await expect.poll(summary).toEqual(inAnyOrder('Average score 75% 88% 13 points lower', 'Audits 3 2 1 more', 'Failed questions 3 1 2 more', 'Critical failures 2 0 2 more'));
  expect(await wordsOf(page, compared)).toEqual(['Harbour Street 2 audits This month 63% Last month 100% 37 points lower', 'Mill Road 1 audit This month 100% Last month 75% 25 points higher']);
  expect(await wordsOf(page, answered)).toEqual([
    'Is the fridge cold? Kitchen, Kitchen round 1 passed, 2 failed',
    'Is the floor dry? Kitchen, Kitchen round 2 passed, 1 failed',
    'Is the ice clean? Bar, Kitchen round 3 passed, 0 failed',
    'Is the till shut? Bar, Kitchen round 2 passed, 0 failed, 1 N/A',
  ]);
  await expectNoSidewaysScroll(page);
  await expectTableFits(page, 'Each auditor');

  // The same figures as a table.
  await tableOf(page, 'comparison').click();
  await expect(table(page, compared)).toContainText('37 points lower');
  await expectTableFits(page, compared);
  await tableOf(page, 'answers').click();
  await expect(table(page, answered)).toContainText('67%');
  await expectTableFits(page, answered);

  // One site, then one auditor who never was there.
  await which(page, 'Site').selectOption('Mill Road');
  await expect.poll(summary).toEqual(inAnyOrder('Average score 100% 75% 25 points higher', 'Audits 1 1 No change', 'Failed questions 0 1 1 fewer', 'Critical failures 0 0 No change'));
  await button(page, 'Quarter').click();
  // From 1 to 18 October there was nothing: a change is not made up.
  await expect(page.getByText('1 to 18 January 2027, compared with 1 to 18 October 2026')).toBeVisible();
  await expect.poll(summary).toEqual(inAnyOrder('Average score 100% No audits Nothing to compare', 'Audits 1 0 1 more', 'Failed questions 0 0 No change', 'Critical failures 0 0 No change'));
  await which(page, 'Auditor').selectOption('Priya Nair');
  await expect(page.getByText('No audits match. Clear the filters or pick a longer period.')).toBeVisible();
  await which(page, 'Auditor').selectOption('All auditors');
  await button(page, 'Month').click();
  await expect(button(page, 'Month')).toHaveAttribute('aria-pressed', 'true');
  await expect(which(page, 'Site').locator('option:checked')).toHaveText('Mill Road');
  await expect.poll(summary).toContain(inAnyOrder('Average score 100% 75% 25 points higher')[0]);

  // Days of one's own begin with the ones on screen, and the ones before are as many.
  await button(page, 'Clear filters').click();
  await button(page, 'Choose dates').click();
  await expect(page.getByLabel('From')).toHaveValue('2027-01-01');
  await page.getByLabel('From').fill('2026-12-29');
  await page.getByLabel('To', { exact: true }).fill('2027-01-05');
  await expect(page.getByText('29 December 2026 to 5 January 2027, compared with 21 to 28 December 2026')).toBeVisible();
  await expect.poll(summary).toContain(inAnyOrder('Average score 75% No audits Nothing to compare')[0]);
  const address = page.url();
  await page.reload();
  await expect.poll(summary).toContain(inAnyOrder('Average score 75% No audits Nothing to compare')[0]);
  expect(page.url()).toBe(address);
  await page.getByLabel('To', { exact: true }).fill('2026-12-01');
  await expect(page.getByText('Before the first day.')).toBeVisible();
});

test('compares by section, question, person and an extra field, and finds questions by tag and words', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  const id = newId();
  await put(page, `/api/setup/fields/${id}`, { checklistId: '', departmentId: '', name: 'shift', label: 'Shift', type: 'list', choices: ['Early', 'Late'], inList: true, required: false } satisfies ExtraFieldDetails);
  const { version } = (await get<SetUp>(page, '/api/setup')).extraFields[0]!;
  await someRounds(page, (shift) => (shift ? [{ id, version, value: shift }] : []));
  await page.goto('/trends');
  const by = page.getByRole('group', { name: 'Compare by' });
  await expect(by.getByRole('button')).toHaveText(['Site', 'Section', 'Question', 'Person', 'Shift']);

  await button(by, 'Section').click();
  // Three of six answers in the kitchen failed. Of the bar one was N/A, and the others passed.
  await expect.poll(() => wordsOf(page, compared)).toEqual(['Kitchen Kitchen round, 6 answers This month 50% Last month 75% 25 points lower', 'Bar Kitchen round, 5 answers This month 100% Last month 100% No change']);
  await button(by, 'Person').click();
  await expect.poll(() => wordsOf(page, compared)).toEqual(['Priya Nair 1 audit This month 50% Last month None Nothing to compare', 'Amara Osei 1 audit This month 75% Last month 88% 13 points lower', 'Tom Lindqvist 1 audit This month 100% Last month None Nothing to compare']);
  await button(by, 'Shift').click();
  await expect.poll(() => wordsOf(page, compared)).toEqual(['Late 1 audit This month 50% Last month 100% 50 points lower', 'Early 1 audit This month 75% Last month None Nothing to compare', 'Not filled in 1 audit This month 100% Last month 75% 25 points higher']);
  await expect(page).toHaveURL(new RegExp(`by=${id}`));
  await page.reload();
  await expect(button(by, 'Shift')).toHaveAttribute('aria-pressed', 'true');
  await button(page, 'More filters').click();
  await which(page, 'Shift').selectOption('Late');
  await expect.poll(() => wordsOf(page, compared)).toEqual(['Late 1 audit This month 50% Last month 100% 50 points lower']);
  await button(page, 'Clear filters').click();

  await which(page, 'Report tag').selectOption('HYG, Hygiene');
  await expect.poll(async () => (await wordsOf(page, answered)).map((text) => text.split('?')[0])).toEqual(['Is the floor dry', 'Is the ice clean']);
  await button(by, 'Question').click();
  // A tag narrows the questions down, not the audits.
  await expect(page.getByText('Share of answers that passed, lowest first. N/A is left out. Only questions with the tag HYG.')).toBeVisible();
  await expect.poll(() => wordsOf(page, compared)).toEqual(['Is the floor dry? Kitchen round, 3 answers This month 67% Last month 50% 17 points higher', 'Is the ice clean? Kitchen round, 3 answers This month 100% Last month 100% No change']);
  await page.getByRole('searchbox', { name: 'Search by section or question' }).fill('bar');
  await expect.poll(async () => (await wordsOf(page, answered)).map((text) => text.split('?')[0])).toEqual(['Is the ice clean']);
  await expect(page).toHaveURL(/words=bar/);
  await page.getByRole('searchbox', { name: 'Search by section or question' }).fill('no such words');
  await expect(page.getByText('No section or question matches.')).toBeVisible();
});

test('opens a question with all its wordings, and the audits in which it failed', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  const { content } = await someRounds(page);
  // The first question gets other words, and is the same question.
  const again = structuredClone(content);
  again.sections[0]!.groups[0]!.questions[0]!.text = 'Is the fridge at 5 °C or colder?';
  await change(page, await idOfChecklist(page, 'Kitchen round'), again);
  await giveReport(page, { checklist: 'Kitchen round', site: 'Mill Road', on: '2027-01-15' });
  await page.goto('/trends?period=month&words=fridge');
  await expect.poll(() => wordsOf(page, answered)).toEqual(['Is the fridge at 5 °C or colder? Kitchen, Kitchen round 2 passed, 2 failed']);
  const before = page.url();
  await page.getByRole('list', { name: answered }).getByRole('link').click();
  await expect(page.getByRole('heading', { level: 2, name: 'Is the fridge at 5 °C or colder?' })).toBeVisible();
  await expect.poll(async () => (await cellsOf(table(page, 'Answers'))).map((cells) => cells.join(' ').split(' ').toSorted().join(' '))).toEqual(['Share failed 50% 0% 50 points higher', 'Passed 2 2 No change', 'Failed 2 0 2 more', 'N/A 0 0 No change'].map((row) => row.split(' ').toSorted().join(' ')));
  expect(await wordsOf(page, 'By site')).toEqual(['Harbour Street 2 answers This month 0% Last month 100% 100 points lower', 'Mill Road 2 answers This month 100% Last month 100% No change']);
  await expect(page.getByRole('listitem').filter({ hasText: 'Version 1, Kitchen' })).toContainText('Is the fridge cold?');
  await expect(page.getByRole('listitem').filter({ hasText: 'Version 2, Kitchen' })).toContainText('Is the fridge at 5 °C or colder?');
  await expectNoSidewaysScroll(page);
  const failures = table(page, 'Audits in which it failed');
  await expect(failures.getByRole('link')).toHaveCount(2);
  await failures.getByRole('link').first().click();
  await expect(page.getByRole('heading', { level: 1, name: 'Kitchen round' })).toBeVisible();
  await expect(page.getByText('Mon 18 Jan 2027').or(page.getByText('18 January 2027')).first()).toBeVisible();
  await page.goBack();
  await page.goBack();
  await expect(page).toHaveURL(before);
  await expect(page.getByRole('searchbox', { name: 'Search by section or question' })).toHaveValue('fridge');
});

test('shows somebody with one site the figures of that site only, and nothing to somebody without the right', async ({ phone, other }) => {
  const page = await phone.open();
  await signIn(page);
  await someRounds(page);
  await page.goto('/trends');
  await which(page, 'Site').selectOption('Mill Road');
  await expect(page).toHaveURL(/site=/);
  const atMill = new URL(page.url());

  const { people } = await get<PeopleList>(page, '/api/people?search=tom');
  const { sites } = await get<Bootstrap>(page, '/api/bootstrap');
  const [tom] = people;
  const save = (rev: number, part: object) => put(page, `/api/people/${tom!.id}`, { ...tom!.details!, ...part, rev, password: '', welcome: false });
  await save(tom!.rev + 1, { siteIds: [sites.find(({ name }) => name === 'Harbour Street')!.id] });
  const theirs = await other.open();
  await signIn(theirs, 'tom@northside.example');
  await theirs.goto('/trends');
  await expect(theirs.getByText('Only the sites and checklists that you may see.')).toBeVisible();
  await expect.poll(() => wordsOf(theirs, compared)).toEqual(['Harbour Street 2 audits This month 63% Last month 100% 37 points lower']);
  await expect(which(theirs, 'Site').locator('option')).toHaveText(['All sites', 'Harbour Street']);
  // The address of somebody else gives no figure of the other site.
  await theirs.goto(atMill.pathname + atMill.search);
  await expect(theirs.getByText('No audits match. Clear the filters or pick a longer period.')).toBeVisible();
  await expect(theirs.getByRole('main').getByText('Mill Road')).toHaveCount(0);

  // A role without the results has no entry for them, no page and no answer.
  const [partsId, mayId, roleId] = [newId(), newId(), newId()];
  const rule = { permissions: [], parts: [], departmentIds: [], siteIds: [], checklistIds: [], rev: 1 };
  await put(page, `/api/access-rules/${partsId}`, { ...rule, name: 'App and web', kind: 'parts', parts: ['app', 'web'] } satisfies SaveRule);
  await put(page, `/api/access-rules/${mayId}`, { ...rule, name: 'Only audits', kind: 'permissions', permissions: ['do_audits'] } satisfies SaveRule);
  await put(page, `/api/roles/${roleId}`, { name: 'Only audits', type: 'auditor', description: '', ruleIds: [partsId, mayId], rev: 1 } satisfies SaveRole);
  await save(tom!.rev + 2, { roleId });
  await theirs.goto('/trends');
  await expect(theirs.getByText('You have no access to this page')).toBeVisible();
  await expect(theirs.getByRole('link', { name: 'Trends', includeHidden: true })).toHaveCount(0);
  for (const path of ['trends', 'choices', 'insights', 'sites', 'repeats', 'trends/export']) expect((await theirs.request.get(`/api/results/${path}`)).status(), path).toBe(403);
});

test('exports and prints what is on screen', async ({ phone, browserName }, info) => {
  const page = await phone.open();
  await signIn(page);
  await someRounds(page);
  await page.goto('/trends');
  await which(page, 'Checklist').selectOption('Kitchen round');
  await expect(page).toHaveURL(/checklist=/);
  await tableOf(page, 'comparison').click();
  await tableOf(page, 'answers').click();
  await expect(table(page, compared)).toBeVisible();

  const arriving = page.waitForEvent('download');
  await button(page, 'Export').click();
  const file = await arriving;
  expect(file.suggestedFilename()).toBe('Trends 2027-01-18.xlsx');
  const path = info.outputPath('trends.xlsx');
  await file.saveAs(path);
  const zip = openZip(path);
  expect([...zip.read('xl/workbook.xml').toString().matchAll(/<sheet name="([^"]*)"/g)].map(([, name]) => name)).toEqual(['Summary', 'Comparison', 'Questions', 'Auditors', 'Audits']);
  const [summary, comparison, questions, auditors, audits] = [1, 2, 3, 4, 5].map((n) => sheetRows(path, n));
  const days = ['1 Jan 2027 to 18 Jan 2027', '1 Dec 2026 to 18 Dec 2026'];
  expect(summary!.map((row) => row.filter((cell) => cell !== ''))).toEqual([
    ['Summary', ...days, 'Change', 'Change in'],
    ['Average score', 0.75, 0.88, -13, 'points'],
    ['Audits', 3, 2, 1, 'audits'],
    ['Audits without a score', 0, 0, 0, 'audits'],
    ['Failed questions', 3, 1, 2, 'questions'],
    ['Critical failures', 2, 0, 2, 'questions'],
    [],
    ['This period is not over', 'It is compared with the same days of the one before.'],
    ['Checklist', 'Kitchen round'],
  ]);
  const shown = (part: unknown) => (typeof part === 'number' ? `${Math.round(part * 100)}%` : 'None');
  const points = (n: unknown) => (typeof n !== 'number' ? 'Nothing to compare' : `${Math.abs(n)} points ${n > 0 ? 'higher' : 'lower'}`);
  if (!isPhone(page)) {
    expect(comparison!.slice(1).map(([name, now, before, change, of]) => [name, String(of), shown(now), shown(before), points(change)])).toEqual(await cellsOf(table(page, compared)));
    expect(questions!.slice(1).map(([text, , section, passed, failed, skipped, share]) => [text, section, String(passed), String(failed), String(skipped), shown(share)])).toEqual(await cellsOf(table(page, answered)));
    expect(auditors!.slice(1).map(([name, count, now, before, , failed, critical]) => [name, String(count), shown(now), before === '' ? 'No audits' : shown(before), String(failed), String(critical)])).toEqual(await cellsOf(table(page, 'Each auditor')));
  }
  expect(audits!.slice(1).map((row) => row.slice(1))).toEqual([
    ['Kitchen round', 'Harbour Street', 'Amara Osei', 0.75, 1, 1],
    ['Kitchen round', 'Harbour Street', 'Priya Nair', 0.5, 2, 1],
    ['Kitchen round', 'Mill Road', 'Tom Lindqvist', 1, 0, 0],
  ]);

  if (browserName !== 'chromium') return;
  const pages = pdfPages(await page.pdf({ format: 'A4' }));
  const text = pages.map(({ text }) => text).join(' ');
  expect(text).toContain('Checklist: Kitchen round');
  expect(text).toContain('1 to 18 January 2027, compared with 1 to 18 December 2026');
  expect(text).toMatch(/Average score 75% 88% 13 points lower/);
  // Neither the menu nor a button.
  expect(text).not.toMatch(/Sign out|Connections|Export|Compare by|Choose dates/);
  expect(pages.every(({ text }) => text.includes('Northside. Trends, 1 to 18 January 2027'))).toBe(true);
});

test('says how many audits are left out, that there are none yet, and that it needs a connection', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await page.goto('/trends');
  await expect(page.getByText('No audits were finished in these days or in the ones before. Pick a longer period.')).toBeVisible();
  await phone.context!.setOffline(true);
  await button(page, 'Week').click();
  await expect(page.getByText('The figures did not load')).toBeVisible();
  await phone.context!.setOffline(false);
  await expect(page.getByText('No audits were finished in these days or in the ones before. Pick a longer period.')).toBeVisible();
  await addChecklist(page, 'One question', contentOf(['Kitchen', ask('Is the sink clean?')]));
  await giveReport(page, { checklist: 'One question', on: '2027-01-18' });
  await page.reload();
  await expect.poll(() => wordsOf(page, compared)).toEqual(['Harbour Street 1 audit This week 100%']);
});
