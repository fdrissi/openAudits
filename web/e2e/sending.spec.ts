import { answer, expect, isPhone, markFinished, question, sign, signIn, startAudit, test } from './app';

test('sends ten quick taps as one or two', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page);
  let sent = 0;
  page.on('request', (request) => {
    if (request.url().includes('/answers/')) sent++;
  });
  const pass = question(page, 1).getByRole('button', { name: 'Pass' });
  const fail = question(page, 1).getByRole('button', { name: 'Fail' });
  for (let i = 0; i < 5; i++) {
    await fail.click();
    await pass.click();
  }
  await expect(pass).toHaveAttribute('aria-pressed', 'true');
  await page.waitForTimeout(1500);
  expect(sent).toBeGreaterThan(0);
  expect(sent).toBeLessThanOrEqual(2);
});

test('goes on with no signal, and sends everything when it is back', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  if (!isPhone(page)) {
    // The table for a computer is loaded when it is first opened. With no signal it has to be there already.
    await page.getByRole('link', { name: 'Reports' }).click();
    await expect(page.getByRole('table', { name: 'Reports' })).toBeVisible();
    await page.getByRole('link', { name: 'Today' }).click();
  }
  await startAudit(page, 'Fire safety');
  await answer(page, 1, 2, 'Pass');
  await context.setOffline(true);
  await answer(page, 3, 10, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await expect(page.getByText('You are offline.')).toBeVisible();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  await expect(page.getByText('Waiting to send.')).toBeVisible();
  await page.getByRole('link', { name: 'Back to audits' }).click();
  await page.getByRole('link', { name: 'Today' }).click();
  await expect(page.getByText(/^Offline\. 1 audit is saved on this (phone|computer), waiting to be sent$/)).toBeVisible();
  await expect(page.getByRole('link', { name: /Fire safety/ })).toContainText('Waiting to send');

  await context.setOffline(false);
  await expect(page.getByRole('link', { name: /Fire safety/ })).toContainText('Finished');
  await expect(page.getByText(/^Offline/)).toBeHidden();
  await page.getByRole('link', { name: /Fire safety/ }).click();
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeEnabled();
});

test('goes on after the session ends, and sends after signing in again', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Opening checks');
  await answer(page, 1, 1, 'Pass');
  await context.clearCookies();
  await answer(page, 2, 3, 'Pass');
  await expect(page.getByText('You are signed out. Everything is saved on this phone.')).toBeVisible();
  await answer(page, 4, 5, 'Pass');
  await page.getByRole('link', { name: 'Sign in to send it' }).click();
  await signIn(page);
  await expect(page.getByText('5 of 12 answered')).toBeVisible();
  await expect(page.getByText('You are signed out.')).toBeHidden();
  const id = page.url().split('/').at(-1)!;
  await expect.poll(async () => (await (await page.request.get(`/api/audits/${id}`)).json()).answers.length).toBe(5);
});

test('warns before signing out with something still to send', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  // The server cannot be reached for the audit alone, so that signing out still works.
  await page.route('**/api/audits/*', (route) => (route.request().method() === 'PUT' ? route.fulfill({ status: 503, json: { error: { message: 'Busy' } } }) : route.continue()));
  await startAudit(page, 'Opening checks');
  await answer(page, 1, 1, 'Pass');
  await page.getByRole('link', { name: 'Save and close' }).click();
  if (isPhone(page)) await page.getByRole('link', { name: 'Settings' }).click();
  await page.getByRole('button', { name: 'Sign out' }).click();
  await expect(page.getByText('Not sent yet: 1 audit.')).toBeVisible();
  await page.getByRole('button', { name: 'Stay signed in' }).click();
  await page.getByRole('button', { name: 'Sign out' }).click();
  await page.getByRole('button', { name: 'Sign out anyway' }).click();
  await expect(page).toHaveURL('/sign-in');

  // It is still there for the same person, and goes now.
  await page.unrouteAll();
  await signIn(page);
  await page.getByRole('link', { name: /Opening checks/ }).click();
  await expect(question(page, 1).getByRole('button', { name: 'Pass' })).toHaveAttribute('aria-pressed', 'true');
  const id = page.url().split('/').at(-1)!;
  await expect.poll(async () => (await page.request.get(`/api/audits/${id}`)).status()).toBe(200);
});

test('removes an audit with no signal, here and then on the server', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Opening checks', 'Mill Road');
  const id = new URL(page.url()).pathname.split('/').at(-1)!;
  const link = page.locator(`a[href*="${id}"]`);
  const onServer = async () => (await page.request.get(`/api/audits/${id}`)).status();
  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  await page.getByRole('link', { name: 'Create action for question 2' }).click();
  await page.getByLabel('What needs doing').fill('Repair the lock.');
  await page.getByRole('button', { name: 'Tom Lindqvist' }).click();
  await page.getByRole('button', { name: 'High' }).click();
  await page.getByLabel('Due date').fill(new Date(Date.now() + 3 * 86_400_000).toISOString().slice(0, 10));
  await page.getByRole('button', { name: 'Create action' }).click();
  await expect(question(page, 2)).toContainText('Repair the lock.');
  await expect.poll(async () => (await (await page.request.get(`/api/audits/${id}`)).json()).actions?.length).toBe(1);
  // The list keeps what the server said of it.
  await page.goto(isPhone(page) ? '/audits' : '/reports');
  await expect(link).toBeVisible();
  await link.click();

  await context.setOffline(true);
  await expect(page.getByRole('button', { name: 'Remove this audit' })).toBeHidden();
  await answer(page, 3, 4, 'Pass');
  await page.getByRole('navigation', { name: 'Sections' }).getByRole('button').last().click();
  await page.getByRole('button', { name: 'Remove this audit' }).click();
  const dialog = page.getByRole('dialog', { name: 'Remove this audit?' });
  await expect(dialog).toContainText('4 answers and 1 action will be removed. This cannot be undone.');
  await expect(dialog.getByRole('button', { name: 'Keep it' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(dialog).toBeHidden();
  await page.getByRole('button', { name: 'Remove this audit' }).click();
  await dialog.getByRole('button', { name: 'Remove audit' }).click();
  await expect(page).toHaveURL('/');
  await expect(page.getByText('No audits today')).toBeVisible();
  expect(await onServer()).toBe(200);
  await page.getByRole('link', { name: isPhone(page) ? 'Audits' : 'Reports', exact: true }).click();
  await expect(page.getByRole('searchbox')).toBeVisible();
  await expect(link).toHaveCount(0);

  await context.setOffline(false);
  await expect.poll(onServer).toBe(404);
  await page.reload();
  await expect(page.getByRole('searchbox')).toBeVisible();
  await expect(page.getByText(/^[\d,]+ (audit|report)s?$/).first()).toBeVisible();
  await expect(link).toHaveCount(0);
  const { audits } = await (await page.request.get('/api/audits')).json();
  expect(audits.map((audit: { id: string }) => audit.id)).not.toContain(id);
  await page.goto('/');
  await expect(page.getByText('No audits today')).toBeVisible();
});

test('removes an audit that is on its way to the server', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  let arrive = () => {};
  const held = new Promise<void>((done) => (arrive = done));
  const asked: string[] = [];
  await page.route(/\/api\/audits\/[^/]+$/, async (route) => {
    asked.push(route.request().method());
    if (route.request().method() === 'PUT') await held;
    await route.continue();
  });
  await startAudit(page, 'Fire safety');
  const id = new URL(page.url()).pathname.split('/').at(-1)!;
  await answer(page, 1, 1, 'Pass');
  await expect.poll(() => asked).toEqual(['PUT']);
  await page.getByRole('navigation', { name: 'Sections' }).getByRole('button').last().click();
  await page.getByRole('button', { name: 'Remove this audit' }).click();
  // Both taps on the button itself: the second click of dblclick() could land on what lies under the sheet.
  await page.getByRole('button', { name: 'Remove audit' }).evaluate((button: HTMLElement) => {
    button.click();
    button.click();
  });
  await expect(page.getByText('No audits today')).toBeVisible();
  arrive();
  await expect.poll(() => asked).toEqual(['PUT', 'DELETE']);
  await expect.poll(async () => (await page.request.get(`/api/audits/${id}`)).status()).toBe(404);
  await page.reload();
  await expect(page.getByText('No audits today')).toBeVisible();
});
