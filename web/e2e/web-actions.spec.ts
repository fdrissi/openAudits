import { readFileSync } from 'node:fs';
import type { Locator, Page } from '@playwright/test';
import type { ActionTab, ReminderSend } from '../src/api/types';
import { newId } from '../src/ids';
import { expect, expectNoSidewaysScroll, isPhone, ownerEmail, signIn } from './app';
import { actionOf, actionsIn, addFixer, dayFromNow, fix, giveActions, mailsTo, put, step, subjectOf } from './given';
import { test } from './phone';
import { fridge } from './pictures';

// Every action in one table, where there is room for one. Each test has a server and a browser of its own.

const cold = 'cold@fixers.example';
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name });
const which = (page: Page, name: string) => page.getByRole('combobox', { name, exact: true });
const link = (page: Page, name: string) => page.getByRole('link', { name: new RegExp(`^${name}`) });
const names = (page: Page) => page.getByRole('rowheader').locator('a > span:first-child').allTextContents();
const panel = (page: Page) => page.getByRole('region', { name: /^(Fix action|Action)$/ });

// The numbers on the buttons, in their order.
const counts = async (page: Page) => (await page.getByRole('group', { name: 'Show' }).getByRole('button').allTextContents()).map((text) => Number(/\d+$/.exec(text)![0]));

// Six open actions at two sites, two of them late.
async function given(page: Page): Promise<string[]> {
  await addFixer(page, 'Coldline Repairs', cold, true);
  const ids = [
    ...(await giveActions(page, [
      { question: 'Fridge at 5 degrees', text: 'Replace the door seal.', to: cold, due: -3, priority: 'high' },
      { question: 'Floor is clean', text: 'Mop it 100%.', due: -1, priority: 'low' },
      { question: 'Freezer is cold', text: 'Look at the motor.', to: cold, due: 2, priority: 'high' },
      { question: 'Shelves are tidy', text: 'Tidy them.', due: 5 },
    ])),
    ...(await giveActions(page, [{ question: 'Fire door closes', text: 'Adjust the door.', due: 1 }, { question: 'Bins are empty', text: 'Empty them.', due: 3, priority: 'low' }], 'Mill Road')),
  ];
  await step(page, ids[1]!, { step: 'start', text: 'On it.' });
  return ids;
}

test('narrows every action down, and keeps that in the address', async ({ phone }) => {
  const page = await phone.open();
  test.skip(isPhone(page), 'The phone has a list of its own.');
  await signIn(page);
  const ids = await given(page);
  await link(page, 'Actions').click();
  await expect(page.getByText('6 actions', { exact: true })).toBeVisible();
  expect(await names(page)).toEqual(['Fridge at 5 degrees', 'Floor is clean', 'Fire door closes', 'Freezer is cold', 'Bins are empty', 'Shelves are tidy']);
  expect(await counts(page)).toEqual([6, 2, 6, 0, 0]);
  await expect(which(page, 'Person').getByRole('option')).toHaveText(['Everyone', 'Amara Osei', 'Coldline Repairs']);
  await expect(which(page, 'Site').getByRole('option')).toHaveText(['All sites', 'Harbour Street', 'Mill Road']);
  await expect(which(page, 'Priority').getByRole('option')).toHaveText(['Any priority', 'High', 'Medium', 'Low']);
  await expectNoSidewaysScroll(page);

  await page.getByRole('searchbox').fill('door');
  await expect(page.getByText('2 actions', { exact: true })).toBeVisible();
  expect(await names(page)).toEqual(['Fridge at 5 degrees', 'Fire door closes']);
  await which(page, 'Person').selectOption('Coldline Repairs');
  await expect(page.getByText('1 action', { exact: true })).toBeVisible();
  expect(await counts(page)).toEqual([1, 1, 1, 0, 0]);
  await button(page, /^Overdue/).click();
  await which(page, 'Priority').selectOption('High');
  await which(page, 'Site').selectOption('Harbour Street');

  // Beside the table. Opening moves the person into it, and closing back to the row.
  await link(page, 'Fridge at 5 degrees').click();
  await expect(panel(page).getByRole('heading', { name: 'Fridge at 5 degrees' })).toBeVisible();
  await expect(panel(page).getByText('Replace the door seal.')).toBeVisible();
  await expect(page.locator('#opened')).toBeFocused();

  const address = page.url();
  await page.reload();
  await expect(panel(page).getByRole('heading', { name: 'Fridge at 5 degrees' })).toBeVisible();
  await expect(page.getByRole('searchbox')).toHaveValue('door');
  await expect(which(page, 'Person')).toHaveValue(cold);
  await expect(button(page, /^Overdue/)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByText('1 action', { exact: true })).toBeVisible();
  expect(await names(page)).toEqual(['Fridge at 5 degrees']);
  await link(page, 'Reports').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Reports' })).toBeVisible();
  await page.goBack();
  await expect(page).toHaveURL(address);
  await expect(page.getByText('1 action', { exact: true })).toBeVisible();
  await expect(page.getByRole('searchbox')).toHaveValue('door');

  await page.getByRole('link', { name: 'Close', exact: true }).click();
  await expect(panel(page)).toHaveCount(0);
  await expect(link(page, 'Fridge at 5 degrees')).toBeFocused();
  await page.getByRole('searchbox').fill('no such thing');
  await expect(page.getByText('No actions match.')).toBeVisible();
  const left = async (at: Locator) => (await at.boundingBox())!.x + (await at.evaluate((el) => parseFloat(getComputedStyle(el).paddingLeft)));
  expect(await left(page.getByRole('columnheader', { name: 'Action' }))).toBe(await left(page.getByText('No actions match.')));
  expect(await counts(page)).toEqual([0, 0, 0, 0, 0]);

  // The menu leads to all of them again.
  await link(page, 'Actions').click();
  await expect(page.getByText('6 actions', { exact: true })).toBeVisible();
  await expect(page.getByRole('searchbox')).toHaveValue('');

  // A site that is chosen while the search is still on its way does not lose it.
  await page.getByRole('searchbox').fill('%');
  await which(page, 'Site').selectOption('Harbour Street');
  await expect(page.getByText('1 action', { exact: true })).toBeVisible();
  expect(await names(page)).toEqual(['Floor is clean']);

  // With less room a row leads to the action, and from there back to the same list.
  await page.setViewportSize({ width: 900, height: 900 });
  await link(page, 'Floor is clean').click();
  await expect(page).toHaveURL(new RegExp(`/actions/${ids[1]}$`));
  await page.getByRole('link', { name: 'Back to the actions' }).click();
  await expect(page.getByRole('searchbox')).toHaveValue('%');
  await expect(page.getByText('1 action', { exact: true })).toBeVisible();
  expect(await names(page)).toEqual(['Floor is clean']);
  await expectNoSidewaysScroll(page);
});

test('works on an action beside the table, which follows at once', async ({ server, phone }) => {
  const page = await phone.open();
  test.skip(isPhone(page), 'The phone has a list of its own.');
  await signIn(page);
  const ids = await given(page);
  await page.goto(`/actions?open=${ids[1]}`);
  await expect(panel(page).getByRole('heading', { name: 'Floor is clean' })).toBeVisible();
  await panel(page).getByLabel('Comments').fill('Half of it is done.');
  // Another one, and back: what was typed is still there.
  await link(page, 'Shelves are tidy').click();
  await expect(panel(page).getByRole('heading', { name: 'Shelves are tidy' })).toBeVisible();
  await expect(panel(page).getByLabel('Comments')).toHaveValue('');
  await link(page, 'Floor is clean').click();
  await expect(panel(page).getByLabel('Comments')).toHaveValue('Half of it is done.');
  await panel(page).getByRole('button', { name: 'Save progress' }).click();
  await expect.poll(async () => (await actionOf(page, ids[1]!)).events.at(-1)!.text).toBe('Half of it is done.');

  // Every tab lists as many as it counts, also after a change.
  await panel(page).getByRole('button', { name: 'Give it to somebody else' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Outside the team' }).click();
  await page.getByRole('dialog').getByLabel('Their email').fill(cold);
  await page.getByRole('dialog').getByRole('button', { name: 'Give it to them' }).click();
  await expect(page.getByRole('row', { name: /Floor is clean/ })).toContainText('Coldline Repairs');
  for (const [i, tab] of (['all', 'overdue', 'open', 'waiting', 'done'] satisfies ActionTab[]).entries()) {
    await page.getByRole('group', { name: 'Show' }).getByRole('button').nth(i).click();
    const { actions } = await actionsIn(page, tab);
    await expect.poll(() => names(page)).toEqual(actions.map(({ question }) => question));
    expect((await counts(page))[i]).toBe(actions.length);
  }

  // Another due date takes it to its new place in the list, and the fixer hears about it.
  await button(page, /^Open/).click();
  await panel(page).getByRole('button', { name: 'Change date' }).click();
  const dialog = page.getByRole('dialog');
  const newDate = dialog.getByLabel('New due date');
  await newDate.fill(dayFromNow(-1));
  await expect(dialog.getByRole('button', { name: 'Pick today or a later date' })).toBeDisabled();
  await newDate.fill(dayFromNow(9));
  await dialog.getByLabel('Comment').fill('After the visit is soon enough.');
  await dialog.getByRole('button', { name: 'Change date' }).click();
  await expect.poll(async () => (await names(page)).at(-1)).toBe('Floor is clean');
  await expect(panel(page).getByText(/^Due date changed to /)).toBeVisible();
  await expect(panel(page).getByText('After the visit is soon enough.')).toBeVisible();
  await expect.poll(() => mailsTo(server.folder, cold).filter((mail) => subjectOf(mail).startsWith('New due date: Floor is clean')).length).toBe(1);
  await panel(page).getByRole('button', { name: 'Change date' }).click();
  await newDate.fill(dayFromNow(9));
  await expect(dialog.getByRole('button', { name: 'Pick a different date' })).toBeDisabled();
});

const box = (page: Page, name: string) => page.getByRole('checkbox', { name, exact: true });
const reminders = (folder: string, address: string) => mailsTo(folder, address).filter((mail) => subjectOf(mail).startsWith('Reminder: '));

test('exports what the filters show', async ({ phone }) => {
  const page = await phone.open();
  test.skip(isPhone(page), 'The phone has a list of its own.');
  await signIn(page);
  await given(page);
  await page.goto('/actions?search=door');
  await expect(page.getByText('2 actions', { exact: true })).toBeVisible();
  const dialog = page.getByRole('dialog');
  const save = async (type: string) => {
    await button(page, 'Export').click();
    await expect(dialog.getByText('The file gets all 2 actions of this list, with the filters as they are now.')).toBeVisible();
    const arriving = page.waitForEvent('download');
    await dialog.getByRole('button', { name: type }).click();
    const file = await arriving;
    await expect(dialog).toBeHidden();
    return { name: file.suggestedFilename(), content: readFileSync(await file.path()) };
  };
  const csv = await save('CSV file');
  expect(csv.name).toMatch(/^Actions \d{4}-\d\d-\d\d\.csv$/);
  const rows = csv.content.toString('utf8').trimEnd().split('\r\n');
  expect(rows.map((row) => row.split(',').slice(0, 7).join(','))).toEqual([
    '\ufeffAction,What to do,Site,Who fixes it,Status,Overdue,Priority',
    'Fridge at 5 degrees,Replace the door seal.,Harbour Street,Coldline Repairs,Open,Yes,High',
    'Fire door closes,Adjust the door.,Mill Road,Amara Osei,Open,,Medium',
  ]);
  const excel = await save('Excel file');
  expect(excel.name).toBe(csv.name.replace('.csv', '.xlsx'));
  expect(excel.content.subarray(0, 2).toString()).toBe('PK');

  await button(page, /^Done/).click();
  await expect(page.getByText('0 actions', { exact: true })).toBeVisible();
  await button(page, 'Export').click();
  await expect(dialog.getByText('There are no actions in this list.')).toBeVisible();
  await dialog.getByRole('button', { name: 'Close' }).click();
});

test('selects actions over pages and reminds each fixer once', async ({ server, phone }) => {
  const page = await phone.open();
  test.skip(isPhone(page), 'The phone reminds of one action at a time.');
  await signIn(page);
  await addFixer(page, 'Coldline Repairs', cold);
  const many = await giveActions(
    page,
    Array.from({ length: 56 }, (_, i) => ({ question: `Question ${i + 1}`, due: 3 + i, to: i === 0 || i === 55 ? cold : '' })),
  );
  await page.goto('/actions');
  await expect(page.getByText('56 actions', { exact: true })).toBeVisible();
  await expect(page.getByText('Select to remind')).toBeVisible();
  await expect(button(page, 'Send reminder')).toHaveCount(0);
  // Where nothing can be reminded of, there is nothing to select. What is selected stays, and can be cleared there.
  await box(page, 'Select Question 1').check();
  await fix(page, many[1]!, 'It is done.', await fridge(page, 'Done', 800, 600));
  await button(page, /^Done/).click();
  await expect(page.getByText('1 action', { exact: true })).toBeVisible();
  await expect(box(page, 'Select every open action')).toHaveCount(0);
  await expect(page.getByText('1 selected')).toBeVisible();
  await button(page, 'Clear').click();
  await expect(page.getByText('Select to remind')).toHaveCount(0);
  await step(page, many[1]!, { step: 'open_again', text: 'Once more, please.' });
  await button(page, /^All/).click();
  await expect(page.getByText('56 actions', { exact: true })).toBeVisible();
  await expect(page.getByText('Select to remind')).toBeVisible();

  // Over two pages, and with another filter.
  await box(page, 'Select Question 1').check();
  await button(page, 'Show more').click();
  await box(page, 'Select Question 56').check();
  await box(page, 'Select Question 54').check();
  await expect(page.getByText('3 selected')).toBeVisible();
  await which(page, 'Person').selectOption('Coldline Repairs');
  await expect(page.getByText('2 actions', { exact: true })).toBeVisible();
  await expect(page.getByText('3 selected')).toBeVisible();
  await expect(box(page, 'Select every open action')).toBeChecked();
  await box(page, 'Select every open action').uncheck();
  await expect(page.getByText('1 selected')).toBeVisible();
  await which(page, 'Person').selectOption('Everyone');
  await expect(page.getByText('56 actions', { exact: true })).toBeVisible();
  await expect(box(page, 'Select every open action')).not.toBeChecked();

  // Every one of them, also those that are not on the page yet.
  await box(page, 'Select every open action').check();
  await expect(page.getByText('56 selected')).toBeVisible();
  await button(page, 'Clear').click();
  await expect(page.getByText('Select to remind')).toBeVisible();
  for (const n of [1, 2, 3, 4]) await box(page, `Select Question ${n}`).check();

  // One is closed before the reminder is asked for. It can still be left out by hand, and the question says it too.
  await fix(page, many[2]!, 'It is done.', await fridge(page, 'Done', 800, 600));
  await link(page, 'Question 3 ').click();
  await expect(page.getByRole('row', { name: /Question 3 / })).toContainText('Closed');
  await expect(box(page, 'Select Question 3')).toBeChecked();
  await expect(page.getByText('4 selected')).toBeVisible();
  await button(page, 'Send reminder').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('2 people get one email each, about 3 actions in all.')).toBeVisible();
  await expect(dialog.getByRole('listitem')).toHaveText(['1 is closed already.']);
  await dialog.getByRole('button', { name: 'Send to 2 people' }).dblclick();
  await expect(dialog.getByRole('heading', { name: 'Reminder on its way' })).toBeVisible();
  await expect(dialog.getByText(/^2 people get an email in the next minute, about 3 actions in all\./)).toBeVisible();
  await dialog.getByRole('button', { name: 'Close' }).click();
  await expect(page.getByText('Select to remind')).toBeVisible();
  await expect.poll(() => reminders(server.folder, cold).map(subjectOf)).toEqual(['Reminder: Question 1, Harbour Street']);
  await expect.poll(() => reminders(server.folder, ownerEmail).map(subjectOf)).toEqual(['Reminder: 2 open actions']);

  // Those with a reminder today are left out unless the person wants them.
  await box(page, 'Select Question 1').check();
  await box(page, 'Select Question 2').check();
  await box(page, 'Select Question 5').check();
  await button(page, 'Send reminder').click();
  await expect(dialog.getByText('1 person gets an email about 1 action.')).toBeVisible();
  await dialog.getByRole('checkbox', { name: /^Also the 2 actions with a reminder today/ }).check();
  await expect(dialog.getByText('2 people get one email each, about 3 actions in all.')).toBeVisible();
  await dialog.getByRole('checkbox').uncheck();
  await dialog.getByRole('button', { name: 'Send to 1 person' }).click();
  await expect(dialog.getByText(/^1 person gets an email/)).toBeVisible();
  await dialog.getByRole('button', { name: 'Close' }).click();
  await expect.poll(() => reminders(server.folder, ownerEmail).length).toBe(2);
  expect(reminders(server.folder, cold)).toHaveLength(1);

  // Another window was faster with the same question.
  await box(page, 'Select Question 6').check();
  await button(page, 'Send reminder').click();
  await expect(dialog.getByText('1 person gets an email about 1 action.')).toBeVisible();
  await put(page, `/api/actions/reminders/${newId()}`, { actions: [many[5]!], again: false, seen: 1_000 } satisfies ReminderSend);
  await dialog.getByRole('button', { name: 'Send to 1 person' }).click();
  await expect(dialog.getByRole('heading', { name: 'Nothing was sent' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Close' }).click();

  // One alone, from the action itself, which then says when the last one went.
  await link(page, 'Question 1 ').click();
  await panel(page).getByRole('button', { name: 'Send reminder' }).click();
  await expect(dialog.getByText(/^There was a reminder about this today already\./)).toBeVisible();
  await dialog.getByRole('button', { name: 'Send another reminder' }).click();
  await dialog.getByRole('button', { name: 'Close' }).click();
  await expect(panel(page).getByText(/^Last reminder /)).toBeVisible();
  await expect.poll(() => reminders(server.folder, cold).length).toBe(2);
});

test('offers to select only where an action is open', async ({ server, phone }) => {
  const page = await phone.open();
  test.skip(isPhone(page), 'The phone reminds of one action at a time.');
  await signIn(page);
  await addFixer(page, 'Coldline Repairs', cold);
  const ids = await giveActions(page, [{ question: 'Fridge at 5 degrees' }, { question: 'Floor is clean' }]);
  const picture = await fridge(page, 'Done', 800, 600);
  for (const id of ids) await fix(page, id, 'It is done.', picture);
  await page.goto('/actions');
  await expect(page.getByText('2 actions', { exact: true })).toBeVisible();
  expect(await counts(page)).toEqual([2, 0, 0, 0, 2]);
  await expect(page.getByText('Select to remind')).toHaveCount(0);
  await expect(page.getByRole('checkbox')).toHaveCount(0);

  await giveActions(page, [{ question: 'Freezer is cold', to: cold }], 'Mill Road');
  await page.reload();
  await expect(page.getByText('3 actions', { exact: true })).toBeVisible();
  await expect(page.getByText('Select to remind')).toBeVisible();
  await box(page, 'Select every open action').check();
  await expect(page.getByText('1 selected')).toBeVisible();
  await expect(box(page, 'Select Freezer is cold')).toBeChecked();

  // It goes by what the filters show. What is selected stays, and the answer to a reminder too.
  await which(page, 'Site').selectOption('Harbour Street');
  await expect(page.getByText('2 actions', { exact: true })).toBeVisible();
  await expect(page.getByRole('checkbox')).toHaveCount(0);
  await expect(page.getByText('1 selected')).toBeVisible();
  await button(page, 'Send reminder').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: 'Send to 1 person' }).click();
  await expect.poll(() => reminders(server.folder, cold).length).toBe(1);
  await expect(dialog.getByRole('heading', { name: 'Reminder on its way' })).toBeVisible();
  await dialog.getByRole('button', { name: 'Close' }).click();
  await expect(page.getByText('Select to remind')).toHaveCount(0);
  await which(page, 'Site').selectOption('All sites');
  await expect(page.getByText('Select to remind')).toBeVisible();
});
