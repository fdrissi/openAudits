import { gzipSync } from 'node:zlib';
import { expect, expectNoSidewaysScroll, isPhone, ownerEmail, signIn, test } from './app';
import type { Bootstrap } from '../src/api/types';

const today = /^(Mon|Tue|Wed|Thu|Fri|Sat|Sun) \d{1,2} [A-Z][a-z]+$/;

test('signs in to Today, stays signed in and signs out', async ({ page }) => {
  await page.goto('/');
  await expect(page).toHaveURL('/sign-in');
  await expect(page.getByRole('button', { name: 'Enter your email and password' })).toBeDisabled();
  await signIn(page);

  await expect(page).toHaveURL('/');
  await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible();
  await expect(page.getByText(today)).toBeVisible();
  await expect(page.getByText('No audits today')).toBeVisible();
  await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Today' })).toHaveAttribute('aria-current', 'page');
  await expectNoSidewaysScroll(page);

  await page.reload();
  await expect(page.getByText('No audits today')).toBeVisible();

  await page.getByRole('link', { name: 'Settings' }).click();
  await expect(page.getByLabel('First name')).toHaveValue('Amara');
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page).toHaveURL('/sign-in');
  await expect(page.getByText('to Northside audits')).toBeVisible();
  await page.goto('/');
  await expect(page).toHaveURL('/sign-in');
});

test('says so when the password is wrong', async ({ page }) => {
  await page.goto('/sign-in');
  // An address of its own, so that these tries never lock the owner out of the other tests.
  await page.getByLabel('Email').fill(`${test.info().project.name}@northside.example`);
  await page.getByRole('textbox', { name: 'Password' }).fill('not the password');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByText('That email and password do not match. Check them and try again.')).toBeVisible();
  await expect(page).toHaveURL('/sign-in');
  await expectNoSidewaysScroll(page);
});

test('helps with the email, the password and a forgotten password', async ({ page }) => {
  await page.goto('/sign-in');
  const email = page.getByLabel('Email');
  const password = page.getByRole('textbox', { name: 'Password' });
  await email.fill('owner');
  await password.fill('secret words');
  await expect(email).toHaveAccessibleDescription('Enter an email address, such as name@company.com');
  await expect(email).toHaveAttribute('aria-invalid', 'true');
  await email.fill(ownerEmail);
  await expect(email).not.toHaveAttribute('aria-invalid');

  await expect(password).toHaveAttribute('type', 'password');
  await page.getByRole('button', { name: 'Show password' }).click();
  await expect(password).toHaveAttribute('type', 'text');
  await page.getByRole('button', { name: 'Hide password' }).click();
  await expect(password).toHaveAttribute('type', 'password');

  // Without a mail server no link would arrive, so nobody is asked for an email.
  await page.getByRole('link', { name: 'Forgotten password?' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Forgotten password' })).toBeVisible();
  await expect(page.getByText('This app cannot send emails yet', { exact: false })).toBeVisible();
  await expect(page.getByText('audit owner --reset')).toBeVisible();
  await page.getByRole('link', { name: 'Back to sign in' }).click();
  await expect(page).toHaveURL('/sign-in');
});

test('comes back to the same place after the session ends', async ({ page, context }) => {
  await page.goto('/sites');
  await expect(page).toHaveURL('/sign-in?back=%2Fsites');
  await signIn(page);
  await expect(page).toHaveURL('/sites');
  await expect(page.getByRole('heading', { level: 1, name: 'Sites' })).toBeVisible();

  await context.clearCookies();
  if (isPhone(page)) await page.getByRole('button', { name: 'Menu' }).click();
  await page.getByRole('link', { name: 'Checklists' }).click();
  await expect(page).toHaveURL('/sign-in?back=%2Fchecklists');
  await signIn(page);
  await expect(page).toHaveURL('/checklists');
  await expect(page.getByRole('heading', { level: 1, name: 'Checklists' })).toBeVisible();
});

test('lists the checklists and the sites', async ({ page }) => {
  await page.goto('/checklists');
  await signIn(page);
  const checklists = page.getByRole('table', { name: 'Checklists' });
  await expect(checklists.getByRole('row')).toHaveCount(4);
  for (const name of ['Food safety', 'Fire safety', 'Opening checks']) await expect(checklists.getByRole('rowheader', { name })).toBeVisible();
  await expectNoSidewaysScroll(page);

  if (isPhone(page)) await page.getByRole('button', { name: 'Menu' }).click();
  await page.getByRole('link', { name: 'Sites' }).click();
  const sites = page.getByRole('table', { name: 'Sites' });
  await expect(page).toHaveURL('/sites');
  // Other tests add sites at the same time, so the server says how many there are.
  await expect(async () => {
    await page.reload();
    const { sites: all } = (await (await page.request.get('/api/bootstrap')).json()) as Bootstrap;
    expect(all.length).toBeGreaterThanOrEqual(3);
    await expect(page.getByText(`${all.length} sites`, { exact: true })).toBeVisible({ timeout: 1000 });
    await expect(sites.getByRole('row')).toHaveCount(Math.min(all.length, 50) + 1, { timeout: 1000 });
  }).toPass();
  await expectNoSidewaysScroll(page);

  const search = page.getByRole('searchbox', { name: 'Search name, code or address' });
  for (const [typed, name] of [['harbour', 'Harbour Street'], ['station k', 'Station Kiosk'], ['mill road', 'Mill Road']] as const) {
    await search.fill(typed);
    await expect(sites.getByRole('rowheader', { name })).toBeVisible();
    await expect(sites.getByRole('row')).toHaveCount(2);
  }
  await search.fill('nowhere');
  await expect(page.getByText('No sites match.')).toBeVisible();
});

test('shows a page for an address that does not exist', async ({ page }) => {
  await page.goto('/nothing-here');
  await expect(page.getByText('There is nothing at this address')).toBeVisible();
  await expectNoSidewaysScroll(page);
});

test('keeps the first screen small and leaves the web screens until they are opened', async ({ page }) => {
  const scripts: Promise<Buffer>[] = [];
  page.on('response', (response) => {
    if (response.url().endsWith('.js')) scripts.push(response.body());
  });
  await page.goto('/');
  await signIn(page);
  await expect(page.getByText('No audits today')).toBeVisible();
  const first = await Promise.all(scripts);
  const size = first.reduce((sum, script) => sum + gzipSync(script).length, 0);
  expect(size).toBeGreaterThan(0);
  expect(size).toBeLessThanOrEqual(200 * 1024);

  await page.goto('/sites');
  await expect(page.getByRole('table', { name: 'Sites' })).toBeVisible();
  expect(scripts.length).toBeGreaterThan(first.length);
});

test('a part that needs a connection says so when it did not load, and comes on the next try', async ({ page, context }) => {
  // The service worker has every part already.
  await page.addInitScript(() => Reflect.deleteProperty(Navigator.prototype, 'serviceWorker'));
  await page.goto('/settings');
  await signIn(page);
  await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
  await context.setOffline(true);
  await page.getByRole('button', { name: 'Change password' }).click();
  const sheet = page.getByRole('dialog', { name: 'This did not load' });
  await expect(sheet).toContainText('It needs a connection. Try again when you have one.');
  await expectNoSidewaysScroll(page);
  await sheet.getByRole('button', { name: 'Close' }).click();
  await page.getByRole('button', { name: 'Change password' }).click();
  await expect(sheet).toBeVisible();
  await context.setOffline(false);
  await sheet.getByRole('button', { name: 'Try again' }).click();
  await expect(page.getByLabel('Password you have now')).toBeVisible();
  await expect(sheet).toBeHidden();
});
