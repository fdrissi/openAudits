import type { Page } from '@playwright/test';
import { expect, isPhone, signIn } from './app';
import { cellsOf, monday, someRounds } from './figures';
import { giveActions, mailsTo, subjectOf } from './given';
import { test } from './phone';
import { sheetRows } from './zip';

test.use({ now: monday });

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const table = (page: Page, name: string) => page.getByRole('table', { name, exact: true });

async function menu(page: Page, name: string) {
  if (isPhone(page)) await button(page, 'Menu').click();
  await page.getByRole('link', { name, exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name, exact: true })).toBeVisible();
}

test('goes from a report over the overview to a reminder, the trends and an export that says the same', async ({ phone, server }, info) => {
  const page = await phone.open('/reports');
  await signIn(page);
  await someRounds(page);
  await giveActions(page, [{ question: 'Is the grease trap empty?', to: 'cold@repairs.example', due: -2 }], 'Harbour Street', { today: monday, checklist: 'Pest control' });

  await page.goto('/reports');
  await page.getByRole('link', { name: /Kitchen round/ }).filter({ visible: true }).first().click();
  await expect(page).toHaveURL(/\/audits\/.*\/report$/);
  await expect(page.getByText('Is the fridge cold?').first()).toBeVisible();
  await page.goBack();

  await menu(page, 'Overview');
  await expect(page.getByRole('main').getByText('Harbour Street').filter({ visible: true }).first()).toBeVisible();
  const overdue = page.locator('section').filter({ has: page.getByRole('heading', { name: 'Overdue actions' }) });
  await expect(overdue).toContainText('Is the grease trap empty?');
  await overdue.getByRole('link', { name: 'See all actions' }).click();
  await page.getByText('Is the grease trap empty?').filter({ visible: true }).first().click();
  await button(page, 'Send reminder').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Send to 1 person' }).click();
  await expect(page.getByRole('heading', { name: 'Reminder on its way' })).toBeVisible();
  await expect.poll(() => mailsTo(server.folder, 'cold@repairs.example').map(subjectOf).filter((subject) => subject.startsWith('Reminder: '))).toHaveLength(1);
  await page.getByRole('dialog').getByRole('button', { name: 'Close', exact: true }).last().click();

  await page.goto('/overview');
  await menu(page, 'Trends');
  await page.getByRole('main').getByLabel('Checklist', { exact: true }).selectOption('Kitchen round');
  await expect(page).toHaveURL(/checklist=/);
  await page.getByRole('group', { name: 'Show the comparison as' }).getByRole('button', { name: 'Table' }).click();
  const arriving = page.waitForEvent('download');
  await button(page, 'Export').click();
  const path = info.outputPath('trends.xlsx');
  await (await arriving).saveAs(path);
  const [average] = sheetRows(path).filter(([name]) => name === 'Average score');
  expect(average!.slice(0, 4)).toEqual(['Average score', 0.75, 0.88, -13]);
  await expect(page.getByRole('main')).toContainText('13 points lower');
  const comparison = sheetRows(path, 2).slice(1);
  const rows = (await cellsOf(table(page, 'This period and the one before'))).map((cells) => cells.join(' '));
  expect(rows).toHaveLength(2);
  expect(comparison.map(([site]) => site)).toEqual(['Harbour Street', 'Mill Road']);
  for (const [i, [site, now, before]] of comparison.entries()) {
    for (const part of [String(site), `${Math.round(Number(now) * 100)}%`, `${Math.round(Number(before) * 100)}%`]) expect(rows[i]).toContain(part);
  }
});
