import type { Page } from '@playwright/test';
import type { AuditList, AuditReport, Bootstrap } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, markFinished, sharePdf, sign, signIn, startAudit } from './app';
import { addChecklist, ask, contentOf, draftOf } from './checklists';
import { pdfText } from './pdf';
import { installed, test, type Phone } from './phone';
import { item, paragraph, tableRow, title as heading, word } from './word';

// The list of checklists and the ways to make one, each time with a server and a browser of its own.

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const row = (page: Page, name: string) => page.getByRole('table', { name: 'Checklists' }).getByRole('row').filter({ has: page.getByRole('rowheader', { name: new RegExp(`^${name}`) }) });
const title = (page: Page, name: string) => page.getByRole('heading', { level: 1, name, exact: true });
const get = async <Out>(page: Page, path: string) => (await (await page.request.get(path)).json()) as Out;
const offered = async (page: Page) => (await get<Bootstrap>(page, '/api/bootstrap')).checklists.map(({ name }) => name);
const two = () => contentOf(['Kitchen', ask('Is the sink clean?'), ask('Is the floor clean?')]);

async function openList(phone: Phone): Promise<Page> {
  const page = await phone.open('/checklists');
  await signIn(page);
  await expect(row(page, 'Food safety')).toBeVisible();
  return page;
}

test('copies a checklist, gives it another name, and lists what there is', async ({ phone, server }) => {
  const page = await openList(phone);
  await expect(row(page, 'Food safety')).toContainText('18');
  await expect(row(page, 'Food safety')).toContainText('Published');
  // The answer to the first try is lost. It is still one copy.
  const lost = server.next(/^PUT \/api\/setup\/checklists\//, { status: 503, message: 'Try again in a moment.' });
  await button(page, 'Copy Food safety').click();
  await lost;
  await expect(page.getByText('Try again in a moment.')).toBeVisible();
  await button(page, 'Copy Food safety').click();
  await expect(title(page, 'Copy of Food safety')).toBeVisible();
  await expect(page.getByText('18 questions in 4 sections. Draft. Saved')).toBeVisible();

  await button(page, 'Rename').click();
  await expect(field(page, 'Name')).toBeFocused();
  await field(page, 'Name').fill(' fire SAFETY ');
  await page.keyboard.press('Enter');
  await expect(page.getByText('Another checklist has this name. Use a different one.')).toBeVisible();
  await field(page, 'Name').fill('Food at the market');
  await page.keyboard.press('Enter');
  await expect(title(page, 'Food at the market')).toBeVisible();
  await expect(button(page, 'Rename')).toBeFocused();
  await expect(page.getByRole('combobox', { name: 'Checklist' }).locator('option:checked')).toHaveText('Food at the market');

  await page.goto('/checklists');
  await expect(page.getByText('4 checklists')).toBeVisible();
  await expect(row(page, 'Food at the market')).toContainText('Draft');
  await expect(row(page, 'Food at the market')).toContainText(/not used yet/i);
  await expect(row(page, 'Food at the market')).toContainText('Amara Osei');
  await expectNoSidewaysScroll(page);
  await page.getByRole('searchbox', { name: 'Search checklists' }).fill('market food');
  await expect(page.getByText('1 checklist', { exact: true })).toBeVisible();
  await expect(row(page, 'Food safety')).toHaveCount(0);
  await page.getByRole('searchbox', { name: 'Search checklists' }).fill('nothing like it');
  await expect(page.getByText('No checklists match.')).toBeVisible();
  expect(await offered(page)).not.toContain('Food at the market');
});

// Publishes the checklist in the builder, and starts an audit with it.
async function publishAndStart(page: Page, name: string) {
  await expect(title(page, name)).toBeVisible();
  await button(page, 'Publish changes').click();
  await expect(page.getByText('Published as version 1. Phones update by themselves.')).toBeVisible();
  await page.goto('/');
  await startAudit(page, name);
}

test('makes a checklist from a starter and starts an audit with it', async ({ phone, server }) => {
  const page = await openList(phone);
  await button(page, 'New checklist').click();
  const starters = page.getByRole('group', { name: 'Starter' }).getByRole('button');
  await expect(starters).toHaveText(['Food safety', 'Fire safety', 'Workplace safety', 'Cleaning', 'Vehicle check']);
  // The name of a checklist that is there is not proposed again.
  await expect(field(page, 'Name')).toHaveValue('Food safety (2)');
  await button(page, 'Vehicle check').click();
  await expect(field(page, 'Name')).toHaveValue('Vehicle check');
  await expect(page.getByText(/Check the questions against the rules that apply to you/)).toBeVisible();
  const asked = page.getByRole('region', { name: 'New checklist' }).getByRole('listitem');
  await expect(asked).toHaveCount(21);
  await expectNoSidewaysScroll(page);
  const first = (await asked.first().textContent())!;
  await field(page, 'Name').fill('Fire safety');
  await button(page, 'Use this starter').click();
  await expect(page.getByText('Another checklist has this name. Use a different one.')).toBeVisible();
  await field(page, 'Name').fill('Van check');
  const lost = server.next(/^PUT \/api\/setup\/checklists\//, { status: 503, message: 'Try again in a moment.' });
  await button(page, 'Use this starter').click();
  await lost;
  await expect(page.getByText('Try again in a moment.')).toBeVisible();
  await button(page, 'Use this starter').click();
  await publishAndStart(page, 'Van check');
  await expect(page.getByText(first)).toBeVisible();
  const lists = await get<{ name: string }[]>(page, '/api/setup/checklists');
  expect(lists.filter(({ name }) => name === 'Van check')).toHaveLength(1);
});

const chooseFile = (page: Page, name: string, content: string | Buffer) =>
  page.getByLabel('Choose the file with the questions').setInputFiles({ name, mimeType: 'application/octet-stream', buffer: Buffer.from(content as string) });
const preview = (page: Page, text: string) => page.getByRole('table', { name: 'Rows of the file' }).getByRole('row').filter({ hasText: text });

test('makes a blank checklist and starts an audit with it', async ({ phone }) => {
  const page = await openList(phone);
  await button(page, 'New checklist').click();
  await button(page, 'Blank').click();
  await button(page, 'Create draft').click();
  await expect(page.getByText('Give the checklist a name.')).toBeVisible();
  await field(page, 'Name').fill('Doors');
  await page.keyboard.press('Enter');
  await button(page, 'Add section').click();
  await field(page, 'Section name').fill('Front');
  await button(page, 'Add question to Front').click();
  await field(page, 'Question').fill('Does the door close?');
  await publishAndStart(page, 'Doors');
  await expect(page.getByText('Does the door close?')).toBeVisible();
});

test('makes a checklist from a Word file and starts an audit with it', async ({ phone, server }) => {
  const page = await openList(phone);
  await button(page, 'New checklist').click();
  await button(page, 'From a file').click();
  await chooseFile(page, 'old.docx', '%PDF-1.7');
  await expect(page.getByText(/^A PDF cannot be read\./)).toBeVisible();

  const file = word(heading('Doors'), paragraph('Look at each door.'), item('Is the door shut?'), item('Is the lock clean?'), heading('Yard'), tableRow('Is the gate shut?', 'Every day'));
  await chooseFile(page, 'Yard round.docx', file);
  await expect(page.getByRole('heading', { name: 'What this file becomes' })).toBeFocused();
  await expect(field(page, 'Name')).toHaveValue('Yard round');
  await expect(preview(page, 'Is the gate shut?')).toContainText('Line 6, Yard');
  await expect(preview(page, 'Is the gate shut?')).toContainText('Left out of this row: Every day');
  await expect(preview(page, 'Is the gate shut?')).toContainText('Pass, Fail, N/A');
  await expectNoSidewaysScroll(page);
  await button(page, 'Left out').click();
  await expect(preview(page, 'Look at each door.')).toContainText('This text is not in a list or a table.');
  await expect(preview(page, 'Is the gate shut?')).toHaveCount(0);
  await button(page, 'All').click();
  await field(page, 'Name').fill('Fire safety');
  await page.getByRole('combobox', { name: 'Questions without an answer type' }).selectOption('Yes, No');
  await expect(preview(page, 'Is the door shut?')).toContainText('Yes, No');
  await expect(preview(page, 'Is the door shut?')).not.toContainText('Pass');
  await button(page, 'Make the checklist').click();
  await expect(page.getByText('Another checklist has this name. Use a different one.')).toBeVisible();
  await field(page, 'Name').fill('Yard');
  const lost = server.next(/^PUT \/api\/setup\/checklists\//, { status: 503, message: 'Try again in a moment.' });
  await button(page, 'Make the checklist').click();
  await lost;
  await expect(page.getByText('Try again in a moment.')).toBeVisible();
  await button(page, 'Make the checklist').click();
  await expect(page.getByText('3 questions in 2 sections. Draft. Saved')).toBeVisible();
  expect(await offered(page)).not.toContain('Yard');
  await publishAndStart(page, 'Yard');
  await expect(page.getByText('Is the door shut?')).toBeVisible();
  await expect(page.getByRole('radio', { name: 'Yes', exact: true }).or(page.getByRole('button', { name: 'Yes', exact: true })).first()).toBeVisible();
});

test('downloads a checklist and makes another one from the file', async ({ phone }) => {
  const page = await openList(phone);
  await row(page, 'Food safety').getByRole('link').click();
  await expect(title(page, 'Food safety')).toBeVisible();
  const id = page.url().split('/').at(-1)!;
  // What was typed last is in the file too.
  await button(page, /^1(?!\d)/).click();
  await field(page, 'Question').fill('Is the cold room cold?');
  await button(page, 'Download').click();
  const arriving = page.waitForEvent('download');
  await button(page, 'Excel file').click();
  const file = await arriving;
  expect(file.suggestedFilename()).toBe('Food safety.xlsx');
  await expectNoSidewaysScroll(page);
  const path = await file.path();
  await page.goto('/checklists');
  await button(page, 'New checklist').click();
  await button(page, 'From a file').click();
  await page.getByLabel('Choose the file with the questions').setInputFiles(path);
  await expect(preview(page, 'Is the cold room cold?')).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Questions without an answer type' })).toHaveCount(0);
  await field(page, 'Name').fill('Food again');
  await button(page, 'Make the checklist').click();
  await expect(title(page, 'Food again')).toBeVisible();
  const shape = async (one: string) => JSON.stringify((await draftOf(page, one)).content.sections.map(({ name, groups }) => [name, groups.map(({ questions }) => questions.map(({ text, answers }) => [text, answers.map(({ id: _, ...answer }) => answer)]))]));
  expect(await shape(page.url().split('/').at(-1)!)).toBe(await shape(id));
});

test('puts a checklist away and brings it back, also when its name was taken', async ({ phone }) => {
  const page = await openList(phone);
  await button(page, 'Archive Fire safety').click();
  await expect(page.getByText(/^Fire safety is archived\./)).toBeVisible();
  await expect(row(page, 'Fire safety')).toHaveCount(0);
  await expect(button(page, 'Undo')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(row(page, 'Fire safety')).toBeVisible();
  expect(await offered(page)).toContain('Fire safety');

  await button(page, 'Archive Fire safety').click();
  await expect(row(page, 'Fire safety')).toHaveCount(0);
  expect(await offered(page)).not.toContain('Fire safety');
  const id = (await get<{ id: string; name: string }[]>(page, '/api/setup/checklists')).find(({ name }) => name === 'Fire safety')!.id;
  await addChecklist(page, 'fire safety', two());
  await button(page, 'Archived').click();
  await expect(row(page, 'Fire safety')).toContainText('Archived');
  await expect(page.getByRole('link', { name: 'Fire safety' })).toHaveCount(0);
  await button(page, 'Bring back Fire safety').click();
  await expect(page.getByText('Another checklist has this name. Use a different one.')).toBeVisible();
  await expect(field(page, 'Name')).toBeFocused();
  await expect(field(page, 'Name')).toHaveValue('Fire safety');
  await field(page, 'Name').fill('Fire safety, old');
  await page.keyboard.press('Enter');
  await expect(page.getByText('Fire safety, old is back in the list.')).toBeVisible();
  await expect(page.getByText('Nothing is archived.')).toBeVisible();
  await button(page, 'In use and drafts').click();
  await expect(row(page, 'Fire safety, old')).toBeVisible();
  await page.goto(`/checklists/${id}`);
  await expect(title(page, 'Fire safety, old')).toBeVisible();
});

async function finish(page: Page) {
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
}

test('finishes an audit whose checklist was archived and renamed meanwhile, also one started without a connection', async ({ phone, server }) => {
  const page = await openList(phone);
  const id = await addChecklist(page, 'Kitchen checks', two());
  await page.goto('/');
  await installed(page);
  await startAudit(page, 'Kitchen checks');
  await answer(page, 1, 1, 'Pass');
  const first = idOf(page);

  // Somebody puts it away in another window while this one is open.
  const headers = { Origin: server.url };
  expect((await page.request.put(`/api/setup/checklists/${id}/archived`, { data: { archived: true }, headers })).ok()).toBe(true);
  await answer(page, 2, 2, 'Pass');
  await finish(page);
  await expect.poll(async () => (await get<AuditReport>(page, `/api/audits/${first}`)).status).toBe('finished');

  // The phone last heard from the server while the checklist was in use.
  expect((await page.request.put(`/api/setup/checklists/${id}/archived`, { data: { archived: false }, headers })).ok()).toBe(true);
  await page.goto('/start');
  await expect(page.getByRole('group', { name: 'Checklist' }).getByRole('button', { name: 'Kitchen checks' })).toBeVisible();
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible();
  await page.context().setOffline(true);
  await startAudit(page, 'Kitchen checks');
  const second = idOf(page);
  expect((await page.request.put(`/api/setup/checklists/${id}/name`, { data: { name: 'Kitchen, short' }, headers })).ok()).toBe(true);
  expect((await page.request.put(`/api/setup/checklists/${id}/archived`, { data: { archived: true }, headers })).ok()).toBe(true);
  await answer(page, 1, 2, 'Pass');
  await finish(page);
  await page.context().setOffline(false);
  await expect.poll(async () => (await page.request.get(`/api/audits/${second}`)).status()).toBe(200);
  await expect.poll(async () => (await get<AuditReport>(page, `/api/audits/${second}`)).status).toBe('finished');

  // The report stays as it was finished, and lists go by the new name.
  await page.goto(`/audits/${first}/report`);
  await expect(page.getByText('Kitchen checks').first()).toBeVisible();
  const pdf = pdfText((await sharePdf(page)).data).join(' ');
  expect(pdf).toContain('Kitchen checks');
  expect(pdf).not.toContain('Kitchen, short');
  const { audits } = await get<AuditList>(page, '/api/audits?search=short');
  expect(audits.map((audit) => audit.id).sort()).toEqual([first, second].sort());
  await page.goto('/start');
  await expect(page.getByRole('group', { name: 'Checklist' }).getByRole('button', { name: 'Food safety' })).toBeVisible();
  await expect(page.getByRole('group', { name: 'Checklist' }).getByRole('button', { name: /^Kitchen/ })).toHaveCount(0);
});

test('tells a builder in another window that the checklist was archived, and keeps what was typed', async ({ phone, server }) => {
  const page = await openList(phone);
  const id = await addChecklist(page, 'Kitchen checks', two());
  await page.goto(`/checklists/${id}`);
  await button(page, /^1(?!\d).*Is the sink clean\?/).click();
  await expect(field(page, 'Question')).toHaveValue('Is the sink clean?');
  const list = await phone.another('/checklists');
  await button(list, 'Archive Kitchen checks').click();
  await expect(row(list, 'Kitchen checks')).toHaveCount(0);

  await page.bringToFront();
  await field(page, 'Question').fill('Is the sink clean and dry?');
  await expect(page.getByText('Not saved. This checklist is archived. Bring it back in the list of checklists to change it. Your changes are kept in this window until you close it.')).toBeVisible();
  await expect(field(page, 'Question')).toHaveValue('Is the sink clean and dry?');
  // Opened new it does not open.
  const other = await phone.another(`/checklists/${id}`);
  await expect(other.getByText('This checklist did not load')).toBeVisible();
  await other.close();

  await list.bringToFront();
  await button(list, 'Undo').click();
  await expect(row(list, 'Kitchen checks')).toBeVisible();
  await page.bringToFront();
  await button(page, 'Save draft').click();
  await expect(page.locator('header').getByText(/\. Saved$/)).toBeVisible();
  expect((await draftOf(page, id)).content.sections[0]!.groups[0]!.questions[0]!.text).toBe('Is the sink clean and dry?');
  expect(server.stored.filter(({ line, status }) => line.endsWith('/draft') && status === 404)).toHaveLength(1);
});
