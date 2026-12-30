import type { Page } from '@playwright/test';
import type { ChecklistRow, SiteList } from '../src/api/types';
import { usualDesign } from '../src/design';
import { expect, expectNoSidewaysScroll, signIn } from './app';
import { test } from './phone';

// The first steps of a company, each time with a server and a browser of its own.

const step = (page: Page, name: string) => page.getByRole('list', { name: 'Steps' }).getByRole('listitem').filter({ has: page.getByRole('heading', { name, exact: true }) });
const link = (page: Page, name: string) => page.getByRole('link', { name, exact: true });

async function openMenu(page: Page) {
  const button = page.getByRole('button', { name: 'Menu', exact: true });
  if ((await button.isVisible()) && (await button.getAttribute('aria-expanded')) === 'false') await button.click();
}

test('ticks each step from what is there, and opens it again when that is gone', async ({ phone, server }) => {
  const page = await phone.open('/get-started');
  await signIn(page);
  const send = async (method: 'put' | 'delete', path: string, data?: unknown) => {
    const response = await page.request[method](path, { data, headers: { Origin: server.url } });
    expect(response.ok(), `${method} ${path}`).toBe(true);
  };
  const progress = (text: string) => expect(page.getByText(text, { exact: true })).toBeVisible();

  await progress('4 of 7 steps done');
  await expect(step(page, 'Company')).toContainText('Northside');
  await expect(step(page, 'Sites')).toContainText('Harbour Street, Mill Road and Station Kiosk');
  await expect(step(page, 'Email delivery')).toContainText('No mail server yet. Until then emails are only kept as files.');
  await expect(step(page, 'Report design')).toContainText('Next');
  await expect(step(page, 'People')).toContainText('4 people can sign in');
  await expect(step(page, 'Email delivery')).toContainText('To do');
  await expect(step(page, 'Fixers')).toContainText('To do');
  await expect(link(page, 'Start an audit')).toHaveCount(0);
  await expectNoSidewaysScroll(page);

  // Each step goes to its page.
  for (const [name, heading] of [['Change company', 'Branding'], ['Change sites', 'Sites'], ['Change checklist', 'Checklists'], ['Start report design', 'Report design'], ['Change people', 'People'], ['Start email delivery', 'Connections'], ['Start fixers', 'Fixers']] as const) {
    await link(page, name).click();
    await expect(page.getByRole('heading', { level: 1, name: heading, exact: true })).toBeVisible();
    await page.goBack();
    await progress('4 of 7 steps done');
  }

  await send('put', '/api/connections/mail', { server: '127.0.0.1', port: 2525, security: 'none', userName: '', password: '', fromName: 'Northside', fromAddress: 'audits@northside.example' });
  for (const { id } of (await (await page.request.get('/api/setup/checklists')).json()) as ChecklistRow[]) await send('put', `/api/checklists/${id}/design`, { ...usualDesign, title: 'For the client' });
  await link(page, 'Start fixers').click();
  await page.getByRole('button', { name: 'Add fixer', exact: true }).click();
  await page.getByRole('textbox', { name: 'Full name', exact: true }).fill('Brook Locks');
  await page.getByRole('textbox', { name: 'Email', exact: true }).fill('locks@outside.example');
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByText('Brook Locks saved.')).toBeVisible();
  await openMenu(page);
  await link(page, 'Get started').click();
  await progress('All 7 steps are done');
  await expect(step(page, 'Fixers')).toContainText('Brook Locks');
  await expectNoSidewaysScroll(page);

  // Without a site or a published checklist there is something to do again.
  const { sites } = (await (await page.request.get('/api/setup/sites')).json()) as SiteList;
  for (const { id } of sites) await send('put', `/api/setup/sites/${id}/archived`, { archived: true });
  const checklists = (await (await page.request.get('/api/setup/checklists')).json()) as ChecklistRow[];
  for (const { id } of checklists) await send('put', `/api/setup/checklists/${id}/archived`, { archived: true });
  await page.reload();
  await progress('3 of 7 steps done');
  await expect(step(page, 'Sites')).toContainText('Next');
  await expect(step(page, 'Email delivery')).toContainText('The mail server is set. Choose who gets the reports.');
  await expect(link(page, 'Start an audit')).toHaveCount(0);
  await send('put', `/api/setup/sites/${sites[0]!.id}/archived`, { archived: false });
  await send('put', `/api/setup/checklists/${checklists[0]!.id}/archived`, { archived: false });
  await page.reload();
  await progress('All 7 steps are done');
  await link(page, 'Start an audit').click();
  await expect(page).toHaveURL(/\/start$/);
});

test('puts the first steps away, and finds them again under Settings', async ({ phone, server }) => {
  const page = await phone.open('/get-started');
  await signIn(page);
  await expect(page.getByText('4 of 7 steps done')).toBeVisible();
  server.next(/^PUT \/api\/setup\/start$/, { status: 500, message: 'Something went wrong. Try again.' });
  await page.getByRole('button', { name: 'Put away', exact: true }).click();
  await expect(page.getByText('Something went wrong. Try again.')).toBeVisible();
  await page.getByRole('button', { name: 'Put away', exact: true }).click();
  await expect(page.getByText('Out of the menu. You find it again under Settings.')).toBeVisible();
  await openMenu(page);
  await expect(link(page, 'Checklists')).toBeVisible();
  await expect(link(page, 'Get started')).toHaveCount(0);

  const other = await phone.another('/settings');
  await other.getByRole('button', { name: 'Show them again', exact: true }).click();
  await expect(other.getByRole('heading', { level: 1, name: 'Get started' })).toBeVisible();
  await openMenu(other);
  await expect(link(other, 'Get started')).toBeVisible();
  await other.goto('/settings');
  await expect(other.getByRole('heading', { name: 'Photos and time' })).toBeVisible();
  await expect(other.getByRole('button', { name: 'Show them again', exact: true })).toHaveCount(0);
});
