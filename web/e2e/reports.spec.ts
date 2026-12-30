import { readFileSync } from 'node:fs';
import type { Locator, Page } from '@playwright/test';
import type { AuditReport, Bootstrap, PeopleList } from '../src/api/types';
import { dayText } from '../src/dates';
import { expect, expectNoSidewaysScroll, ownerEmail, signIn } from './app';
import { addChecklist, ask, contentOf } from './checklists';
import { dayFromNow, get, giveReport, mailsTo, put, subjectOf } from './given';
import { pdfText } from './pdf';
import { test } from './phone';
import { fridge } from './pictures';
import { openZip, sheetRows } from './zip';

// The list of every report and what can be done with it. Each test has a server and a browser of its own.

const button = (page: Page | Locator, name: string | RegExp) => page.getByRole('button', { name });
const which = (page: Page, name: string) => page.getByRole('combobox', { name, exact: true });
const names = (page: Page) => page.getByRole('rowheader').locator('a').evaluateAll((links) => links.map((link) => [...link.children].map(({ textContent }) => textContent).join(', ')));
const pick = (page: Page, name: string) => page.getByRole('checkbox', { name: `Select ${name}`, exact: true });
const count = (page: Page, text: string) => page.getByText(text, { exact: true });

async function choose(page: Page, row: string, item: string) {
  await button(page, `More for ${row}`).click();
  await page.getByRole('group', { name: `More for ${row}` }).getByRole('button', { name: item }).click();
}

// Four reports of two checklists at three sites, the newest first.
async function given(page: Page) {
  const fails = ask('Is the fridge cold?');
  fails.answers.find(({ name }) => name === 'Fail')!.failsAudit = true;
  await addChecklist(page, 'Kitchen round', contentOf(['Kitchen', { ...fails, critical: true }, ask('Is the floor dry?')]));
  await addChecklist(page, 'Übergabe', contentOf(['Bar', ask('Is the ice clean?'), ask('Is the bar tidy?'), ask('Is the till shut?')]));
  const photo = await fridge(page, '9.8 °C');
  return {
    cold: await giveReport(page, { checklist: 'Kitchen round', failed: [1], comment: '=The door does not close.', photo }),
    late: await giveReport(page, { checklist: 'Übergabe', site: 'Mill Road', auditor: 'Priya Nair', days: 3, failed: [2, 3], comment: 'Not tidy.' }),
    good: await giveReport(page, { checklist: 'Kitchen round', site: 'Station Kiosk', auditor: 'Joel Marsh', days: 20 }),
    old: await giveReport(page, { checklist: 'Übergabe', auditor: 'Tom Lindqvist', days: 50 }),
  };
}

const all = ['Kitchen round, Harbour Street', 'Übergabe, Mill Road', 'Kitchen round, Station Kiosk', 'Übergabe, Harbour Street'];

test('narrows the reports down, and keeps that in the address', async ({ phone, other }) => {
  const page = await phone.open();
  await signIn(page);
  await given(page);
  await page.goto('/reports');
  await expect(count(page, '4 reports')).toBeVisible();
  expect(await names(page)).toEqual(all);
  await expectNoSidewaysScroll(page);

  await which(page, 'Result').selectOption('Failed audits only');
  await expect(count(page, '1 report')).toBeVisible();
  expect(await names(page)).toEqual([all[0]]);
  await which(page, 'Result').selectOption('Any result');
  await which(page, 'Dates').selectOption('Last 30 days');
  await expect(count(page, '3 reports')).toBeVisible();
  await which(page, 'Checklist').selectOption('Übergabe');
  await expect(count(page, '1 report')).toBeVisible();
  await page.getByRole('searchbox').fill('überg mill');
  await expect(page).toHaveURL(/search=%C3%BCberg\+mill/);
  await expect.poll(() => names(page)).toEqual([all[1]]);
  const address = page.url();

  // A look at the report and back, and a new window with the same address.
  await page.getByRole('link', { name: /Übergabe/ }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Übergabe' })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(address);
  await expect(count(page, '1 report')).toBeVisible();
  await expect(which(page, 'Dates')).toHaveValue('30');
  await button(page, 'Clear filters').click();
  await expect(count(page, '4 reports')).toBeVisible();
  await expect(page.getByRole('searchbox')).toHaveValue('');

  await which(page, 'Dates').selectOption('Choose dates');
  await page.getByLabel('From').fill(dayFromNow(-20));
  await page.getByLabel('To', { exact: true }).fill(dayFromNow(-3));
  await expect(count(page, '2 reports')).toBeVisible();
  expect(await names(page)).toEqual([all[1], all[2]]);
  await which(page, 'Auditor').selectOption('Joel Marsh');
  await expect(count(page, '1 report')).toBeVisible();
  await expectNoSidewaysScroll(page);
  const joels = page.url();
  await page.reload();
  await expect(count(page, '1 report')).toBeVisible();
  await page.getByRole('searchbox').fill('nothing of this');
  await expect(page.getByText('No reports match. Clear the search or the filters.')).toBeVisible();

  // Tom sees Harbour Street only. The same link shows nothing of Joel, and says nothing about him.
  const { people } = await get<PeopleList>(page, '/api/people?search=tom');
  const { sites } = await get<Bootstrap>(page, '/api/bootstrap');
  const siteIds = [sites.find(({ name }) => name === 'Harbour Street')!.id];
  await put(page, `/api/people/${people[0]!.id}`, { ...people[0]!.details!, siteIds, rev: people[0]!.rev + 1, password: '', welcome: false });
  const theirs = await other.open();
  await signIn(theirs, 'tom@northside.example');
  await theirs.goto(new URL(joels).pathname + new URL(joels).search);
  await expect(theirs.getByText('No reports match. Clear the search or the filters.')).toBeVisible();
  await expect(count(theirs, '0 reports')).toBeVisible();
  await expect(theirs.getByRole('main').getByText('Joel Marsh')).toHaveCount(0);
  await button(theirs, 'Clear filters').click();
  await expect(count(theirs, '2 reports')).toBeVisible();
  expect(await names(theirs)).toEqual([all[0], all[3]]);
});

test('downloads several PDFs in one file, which is there until tomorrow', async ({ phone }, info) => {
  const page = await phone.open();
  await signIn(page);
  await given(page);
  await page.goto('/reports?days=30');
  await expect(count(page, '3 reports')).toBeVisible();
  await page.getByRole('checkbox', { name: 'Select every report of this list' }).check();
  await expect(count(page, '3 reports selected')).toBeVisible();
  await button(page, 'Download PDFs').click();
  const files = page.getByRole('region', { name: 'Your files' });
  await expect(files.getByText(/^(Making 3 PDFs|3 PDFs in one file)$/)).toBeVisible();
  await expect(count(page, '3 reports')).toBeVisible();

  // Who leaves the page finds it there again.
  await page.goto('/settings');
  await page.goto('/reports');
  await expect(files.getByText(/^Ready, .* until (today|tomorrow) \d\d:\d\d$/)).toBeVisible();
  const arriving = page.waitForEvent('download');
  await button(files, 'Download').click();
  const file = await arriving;
  const path = info.outputPath('reports.zip');
  await file.saveAs(path);
  const zip = openZip(path);
  expect(zip.names).toHaveLength(3);
  expect(zip.names).toContain(`${dayFromNow(-3)}, Mill Road, Übergabe.pdf`);
  const found = zip.names.map((name) => pdfText(zip.read(name)).join(' '));
  expect(found.filter((text) => text.includes('The door does not close.'))).toHaveLength(1);
  expect(found.filter((text) => text.includes('Not tidy.'))).toHaveLength(1);
  await button(files, 'Remove').click();
  await expect(files).toHaveCount(0);

  // One comes as it is, without waiting for a file.
  await pick(page, all[2]!).check();
  const single = page.waitForEvent('download');
  await button(page, 'Download PDF').click();
  expect((await single).suggestedFilename()).toMatch(/\.pdf$/);
});

test('exports what the filters show, and the file says the same as the screen', async ({ phone }, info) => {
  const page = await phone.open();
  await signIn(page);
  await given(page);
  await page.goto('/reports?days=30');
  await expect(count(page, '3 reports')).toBeVisible();
  const dialog = page.getByRole('dialog');
  const save = async (what: string, type: string, rows: string) => {
    await button(page, 'Export').click();
    await button(dialog, what).click();
    await dialog.getByRole('button', { name: type, exact: true }).click();
    await expect(dialog.getByText(rows)).toBeVisible();
    const arriving = page.waitForEvent('download');
    await button(dialog, `Export ${type} file`).click();
    const file = await arriving;
    await expect(dialog).toBeHidden();
    const path = info.outputPath(file.suggestedFilename());
    await file.saveAs(path);
    return path;
  };
  const excel = sheetRows(await save('Summary', 'Excel', '3 rows, one for each report of this list.'));
  const column = (name: string) => excel.slice(1).map((row) => row[excel[0]!.indexOf(name)]);
  expect(column('Checklist').map((name, i) => `${name}, ${column('Site')[i]}`)).toEqual(await names(page));
  expect(column('Score')).toEqual([0.5, 0.33, 1]);
  expect(column('Failed')).toEqual([1, 2, 0]);
  const shown = page.getByRole('row').filter({ has: page.getByRole('rowheader') });
  for (const [i, score] of ['50%', '33%', '100%'].entries()) await expect(shown.nth(i)).toContainText(score);
  // A date in Excel is the number of its day.
  const dates = column('Date').map((day) => new Date(Date.UTC(1899, 11, 30 + Number(day))).toISOString().slice(0, 10));
  expect(dates).toEqual([0, -3, -20].map((days) => dayFromNow(days)));

  const csv = readFileSync(await save('Every answer', 'CSV', 'Up to 7 rows')).toString('utf8');
  expect(csv.startsWith('\ufeff')).toBe(true);
  const rows = csv.trimEnd().split('\r\n');
  expect(rows).toHaveLength(8);
  expect(rows[1]).toContain(`,"'=The door does not close.",1`.replaceAll('"', ''));
  expect(rows.filter((row) => row.includes('Übergabe'))).toHaveLength(3);
});

const details = async (page: Page, id: string) => (await get<AuditReport>(page, `/api/audits/${id}`)).changes ?? [];

test('corrects the details of a report, and says so in it', async ({ phone, other }) => {
  const page = await phone.open();
  await signIn(page);
  const { cold } = await given(page);
  await page.goto('/reports');
  await choose(page, all[0]!, 'Edit details');
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('Status: Finished.', { exact: false })).toBeVisible();

  // Somebody else is quicker.
  const window = await other.open();
  await signIn(window);
  await window.goto('/reports');
  await choose(window, all[0]!, 'Edit details');
  await window.getByRole('dialog').getByLabel('Person in charge').selectOption('Priya Nair');
  await button(window.getByRole('dialog'), 'Save').click();
  await expect(window.getByRole('dialog')).toBeHidden();

  await dialog.getByLabel('Auditor').selectOption('Tom Lindqvist');
  await button(dialog, 'Save').click();
  await expect(dialog.getByText('Amara Osei changed the person in charge', { exact: false })).toBeVisible();
  await expect(dialog.getByLabel('Person in charge')).toHaveValue(/.+/);
  await dialog.getByLabel('Auditor').selectOption('Tom Lindqvist');
  await dialog.getByLabel('Audit date').fill(dayFromNow(-1));
  await button(dialog, 'Save').click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText('The details of Kitchen round, Harbour Street, are saved, and the PDF is made again.')).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: all[0]!.split(', ')[0]! }).first()).toContainText('Tom Lindqvist');
  expect((await details(page, cold)).map(({ kind }) => kind).sort()).toEqual(['auditor', 'date', 'in_charge']);

  await page.goto(`/audits/${cold}/report`);
  await expect(page.getByText(/^Details changed on .* by Amara Osei: auditor, from Amara Osei to Tom Lindqvist/)).toBeVisible();
  await expect(page.getByText(dayText(dayFromNow(-1), true)).first()).toBeVisible();
  // The signature stays the one of the person who signed.
  await expect(page.getByText('Signed by typing the name Amara Osei')).toBeVisible();
  await expectNoSidewaysScroll(page);
});

test('archives a report, brings it back and deletes it for good', async ({ phone, other }) => {
  const page = await phone.open();
  await signIn(page);
  const { cold } = await given(page);
  await page.goto('/reports');
  await pick(page, all[1]!).check();
  await pick(page, all[2]!).check();
  await button(page, 'Archive').last().click();
  await expect(page.getByText('2 reports archived. Find them under Archived.')).toBeVisible();
  await expect(count(page, '2 reports')).toBeVisible();
  await button(page, 'Undo').click();
  await expect(count(page, '4 reports')).toBeVisible();

  await choose(page, all[0]!, 'Archive');
  await expect(page.getByText('The report of Kitchen round, Harbour Street, archived. Find it under Archived.')).toBeVisible();
  expect(await names(page)).toEqual(all.slice(1));
  await page.goto(`/audits/${cold}/report`);
  const note = page.getByRole('note', { name: 'Archived' });
  await expect(note).toContainText('by Amara Osei');
  await expect(page.getByRole('link', { name: 'Send by email' })).toHaveCount(0);
  await button(note, 'Move back to reports').click();
  await expect(note).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Send by email' })).toBeVisible();

  // Joel is an auditor of another site, and Tom may archive here but not delete.
  await page.goto('/reports');
  await choose(page, all[0]!, 'Archive');
  const theirs = await other.open();
  await signIn(theirs, 'tom@northside.example');
  await theirs.goto('/reports?archived=1');
  await expect(count(theirs, '1 report')).toBeVisible();
  await button(theirs, `More for ${all[0]}`).click();
  await expect(theirs.getByRole('group', { name: `More for ${all[0]}` }).getByRole('button')).toHaveText(['Open report', 'Move back to reports']);

  await button(page.getByRole('group', { name: 'Which reports' }), 'Archived').click();
  await expect(count(page, '1 report')).toBeVisible();
  await choose(page, all[0]!, 'Delete for good');
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('heading', { name: 'Delete the report of Harbour Street for good?' })).toBeVisible();
  await expect(dialog.getByText('1 photo', { exact: false })).toBeVisible();
  await dialog.getByLabel('Type "Kitchen round" to delete it').fill('Kitchen');
  await button(dialog, 'Delete for good').click();
  await expect(dialog.getByText('This is not the name of the checklist. Type it as it is above.')).toBeVisible();
  await dialog.getByLabel('Type "Kitchen round" to delete it').fill('Kitchen round');
  await button(dialog, 'Delete for good').click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText('Nothing is archived.')).toBeVisible();
  expect((await page.request.get(`/api/audits/${cold}`)).status()).toBe(404);
});

test('emails several reports again, after saying to how many people', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  await given(page);
  const { checklists } = await get<Bootstrap>(page, '/api/bootstrap');
  const deliver = async (checklist: string, to: string[]) => {
    const checklistId = checklists.find(({ name }) => name === checklist)!.id;
    const text = { subject: 'Audit report: [checklist], [site], [date]', message: 'Hello, the report is attached.' };
    await put(page, `/api/checklists/${checklistId}/delivery`, { checklistId, siteRecipients: false, to, cc: [], bcc: [], ...text, attachPdf: true, highlights: true, combined: true });
  };
  await deliver('Kitchen round', ['cold@council.example', ownerEmail]);
  await deliver('Übergabe', []);
  await page.goto('/reports?days=30');
  await page.getByRole('checkbox', { name: 'Select every report of this list' }).check();
  await button(page, 'Email again').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByRole('status')).toContainText('2 emails go to 2 people, about 2 reports.');
  await expect(dialog.getByText('Übergabe, Mill Road', { exact: false })).toContainText('Nobody usually gets its report.');
  await button(dialog, 'Send 2 emails').click();
  await expect(dialog.getByRole('heading', { name: 'Emails on their way' })).toBeVisible();
  await button(dialog, 'Close').click();
  await expect.poll(() => mailsTo(server.folder, 'cold@council.example').length).toBe(2);
  expect(mailsTo(server.folder, 'cold@council.example').map(subjectOf).every((subject) => subject.includes('Kitchen round'))).toBe(true);
});

test('selects the reports of every page, and says how many can go together', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addChecklist(page, 'Door round', contentOf(['Door', ask('Is it shut?')]));
  for (let i = 0; i < 53; i++) await giveReport(page, { checklist: 'Door round', days: i % 7 });
  await page.goto('/reports');
  await expect(count(page, '53 reports')).toBeVisible();
  await expect(page.getByRole('rowheader')).toHaveCount(50);
  // One that arrives meanwhile does not push another one onto the next page.
  await giveReport(page, { checklist: 'Door round' });
  await button(page, 'Show older').click();
  await expect(page.getByRole('rowheader')).toHaveCount(53);
  await expect(button(page, 'Show older')).toHaveCount(0);
  const every = page.getByRole('checkbox', { name: 'Select every report of this list' });
  await every.check();
  await expect(count(page, '54 reports selected')).toBeVisible();
  await button(page, 'Clear selection').click();
  await expect(every).not.toBeChecked();

  // One that is left out while the server still says which ones there are stays out.
  let release = () => {};
  const asked = server.next(/^GET \/api\/audits\/ids/, { held: new Promise<void>((come) => (release = come)) });
  await every.check();
  await asked;
  await page.getByRole('row').getByRole('checkbox').first().uncheck();
  release();
  await expect(count(page, '53 reports selected')).toBeVisible();
  await expect(every).not.toBeChecked();
});
