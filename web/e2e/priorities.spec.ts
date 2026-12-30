import type { Page } from '@playwright/test';
import type { AuditReport, PriorityOption, SetUp } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, isPhone, question, signIn, startAudit } from './app';
import { dayFromNow, get, put } from './given';
import { installed, test } from './phone';

// The priorities of actions, each time with a server and a browser of its own.

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const which = (page: Page, name: string) => page.getByRole('combobox', { name, exact: true });
const row = (page: Page, name: string) => page.getByRole('row', { name: new RegExp(`^${name}`) });
const heading = (page: Page, name: string) => page.getByRole('heading', { level: 2, name, exact: true });
const inRows = (page: Page) => page.getByRole('rowheader').getByRole('button');
// The name of each row, and whether it is a default.
const names = (page: Page) => inRows(page).evaluateAll((buttons) => buttons.map((b) => b.children[0]!.textContent + (b.children[1]!.textContent.includes('Default') ? 'Default' : '')));
// How far each name is from the top of its row, and from the line under it.
const places = (page: Page) =>
  inRows(page).evaluateAll((buttons) =>
    buttons.map((b) => {
      const [name, under] = [b.children[0]!.getBoundingClientRect(), b.children[1]!.getBoundingClientRect()];
      return [name.top - b.closest('tr')!.getBoundingClientRect().top, under.top - name.bottom].map(Math.round).join(' ');
    }),
  );

async function save(page: Page, note: string) {
  await button(page, 'Save').click();
  await expect(page.getByText(note, { exact: true })).toBeVisible();
}

test('sets up priorities, with one default for each checklist', async ({ phone }) => {
  const page = await phone.open('/');
  await signIn(page);
  await page.goto('/rules');
  if (isPhone(page)) await button(page, 'Menu').click();
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Rules' })).toHaveAttribute('aria-current', 'page');
  await expect(row(page, 'High')).toContainText('1 day');
  await expect(row(page, 'Medium')).toContainText('Default');
  expect(await names(page)).toEqual(['High', 'MediumDefault', 'Low']);
  expect(new Set(await places(page)).size).toBe(1);
  await expectNoSidewaysScroll(page);

  // What is missing is said at each field, and the person goes on in the first one.
  await button(page, 'Add priority').click();
  await expect(heading(page, 'New priority')).toBeFocused();
  await button(page, 'Save').click();
  await expect(which(page, 'Checklist')).toHaveAccessibleDescription('Pick a checklist.');
  await expect(which(page, 'Checklist')).toBeFocused();
  await expect(field(page, 'Priority')).toHaveAccessibleDescription('Type a name.');
  await expect(field(page, 'Due in days')).toHaveAccessibleDescription('Type a whole number from 0 to 365.');
  await which(page, 'Checklist').selectOption('Every checklist');
  await field(page, 'Priority').fill('medium');
  await field(page, 'Due in days').fill('0');
  await button(page, 'Save').click();
  await expect(field(page, 'Priority')).toHaveAccessibleDescription('This checklist already has this priority.');
  await field(page, 'Priority').fill('At once');
  await button(page, 'Red').click();
  await page.getByLabel('Default priority').check();
  await expect(page.getByText('Takes over from Medium')).toBeVisible();
  await save(page, 'At once saved.');
  await expect(row(page, 'At once')).toContainText('Same day');
  expect(await names(page)).toEqual(['At onceDefault', 'High', 'Medium', 'Low']);

  // The same name for one checklist, which has a default of its own.
  await button(page, 'Add priority').click();
  await which(page, 'Checklist').selectOption('Opening checks');
  await field(page, 'Priority').fill('Medium');
  await field(page, 'Due in days').fill('14');
  await page.getByLabel('Default priority').check();
  await save(page, 'Medium saved.');
  await expect(row(page, 'Medium').filter({ hasText: 'Opening checks' })).toContainText('14 days');
  expect(await names(page)).toEqual(['At onceDefault', 'High', 'Medium', 'Low', 'MediumDefault']);

  // Archiving the default leaves none.
  await row(page, 'At once').getByRole('button').click();
  await button(page, 'Archive this priority').click();
  const dialog = page.getByRole('dialog', { name: 'Archive At once?' });
  await expect(dialog).toContainText('New actions have no default priority after this, until you choose another one.');
  await dialog.getByRole('button', { name: 'Archive priority' }).click();
  await expect(page.getByText('At once archived.')).toBeVisible();
  expect(await names(page)).toEqual(['High', 'Medium', 'Low', 'MediumDefault']);
  await which(page, 'Which priorities').selectOption('archived');
  await row(page, 'At once').getByRole('button').click();
  await button(page, 'Bring back this priority').click();
  await expect(page.getByText('At once is back.')).toBeVisible();
  await page.reload();
  await expect(row(page, 'At once')).toBeVisible();
  expect(await names(page)).toEqual(['At once', 'High', 'Medium', 'Low', 'MediumDefault']);
});

// How many priorities the phone has heard of.
function heard(page: Page): Promise<number> {
  return page.evaluate(async () => {
    const name = (await indexedDB.databases()).find(({ name }) => name?.startsWith('audit-'))!.name!;
    return new Promise<number>((resolve) => {
      const opening = indexedDB.open(name);
      opening.onsuccess = () => {
        const asked = opening.result.transaction('bootstrap').objectStore('bootstrap').getAll();
        asked.onsuccess = () => {
          opening.result.close();
          resolve((asked.result[0] as { priorities: unknown[] }).priorities.length);
        };
      };
    });
  });
}

const choices = (page: Page) => page.getByRole('group', { name: 'Priority' }).getByRole('button');

test('a new action has the priorities of its checklist and their due date, with no signal too', async ({ server, phone }) => {
  const page = await phone.open('/');
  await signIn(page);
  const { checklists, priorities } = await get<SetUp>(page, '/api/setup');
  const [own, id] = [{ checklistId: checklists.find(({ name }) => name === 'Opening checks')!.id, departmentId: '', isDefault: false }, (n: number) => `01980000-0000-7000-8000-00000000000${n}`];
  await put(page, `/api/setup/priorities/${id(1)}`, { ...own, name: 'Before opening', dueInDays: 0, colour: 'red', isDefault: true });
  await put(page, `/api/setup/priorities/${id(2)}`, { ...own, name: 'Next delivery', dueInDays: 5, colour: 'green' });
  await page.reload();
  await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
  await installed(page);
  await expect.poll(() => heard(page)).toBe(5);
  await server.stop();

  const begin = async (checklist: string) => {
    await page.goto('/');
    await startAudit(page, checklist);
    await answer(page, 1, 1, 'Fail');
    await page.getByRole('link', { name: 'Create action for question 1' }).click();
    await page.getByLabel('What needs doing').fill('Repair the lock.');
    await page.getByRole('group', { name: 'Who fixes it' }).getByRole('button', { name: 'Outside the team' }).click();
    await page.getByLabel('Their email').fill('sam@repairs.example');
    return idOf(page);
  };
  const due = page.getByLabel('Due date');
  const audit = await begin('Opening checks');
  await expect(choices(page)).toHaveText(['Before opening', 'Next delivery']);
  await expect(button(page, 'Before opening')).toHaveAttribute('aria-pressed', 'true');
  await expect(due).toHaveValue(dayFromNow(0));
  await button(page, 'Next delivery').click();
  await expect(due).toHaveValue(dayFromNow(5));
  // A date that the person chose stays, whatever they press after that.
  await due.fill(dayFromNow(3));
  await button(page, 'Before opening').click();
  await expect(due).toHaveValue(dayFromNow(3));
  await button(page, 'Next delivery').click();
  await button(page, 'Create action').click();
  await expect(question(page, 1)).toContainText('priority Next delivery');

  // Another checklist has those for every checklist.
  const other = await begin('Fire safety');
  await expect(choices(page)).toHaveText(['High', 'Medium', 'Low']);
  await expect(button(page, 'Medium')).toHaveAttribute('aria-pressed', 'true');
  await expect(due).toHaveValue(dayFromNow(2));
  await button(page, 'Create action').click();
  await expect(question(page, 1)).toContainText('priority Medium');

  // One is archived and the other has another name before the phone is back.
  await server.start();
  await page.route('**/api/actions/*', (route) => route.abort('connectionreset'));
  await put(page, `/api/setup/priorities/${id(2)}/archived`, { archived: true });
  const medium = priorities.find(({ name }) => name === 'Medium')!;
  const { id: mediumId, archived: _, ...details } = medium;
  await put(page, `/api/setup/priorities/${mediumId}`, { ...details, name: 'Soon' });
  await page.unroute('**/api/actions/*');
  await page.goto('/');
  const arrived = async (id: string) => {
    const answer = await page.request.get(`/api/audits/${id}`);
    return answer.ok() ? ((await answer.json()) as AuditReport).actions.map(({ priorityId, priorityName, dueDate }) => [priorityId, priorityName, dueDate]) : [];
  };
  await expect.poll(() => arrived(audit)).toEqual([[id(2), 'Next delivery', dayFromNow(3)]]);
  await expect.poll(() => arrived(other)).toEqual([[mediumId, 'Soon', dayFromNow(2)]]);

  // The action can still be changed, and keeps the one that nobody else can choose.
  const now = await get<{ priorities: PriorityOption[] }>(page, '/api/bootstrap');
  expect(now.priorities.map(({ name }) => name)).toEqual(['Before opening', 'High', 'Soon', 'Low']);
  await page.goto(`/audits/${audit}/action/${(await get<AuditReport>(page, `/api/audits/${audit}`)).actions[0]!.questionId}`);
  await expect(choices(page)).toHaveText(['Next delivery', 'Before opening']);
  await expect(button(page, 'Next delivery')).toHaveAttribute('aria-pressed', 'true');
});
