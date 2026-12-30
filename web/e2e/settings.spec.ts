import type { Me } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, isPhone, markFinished, question, sign, signIn, startAudit, test } from './app';
import { addPhotos, fridge } from './pictures';

// Alone on the second server: the settings are those of the one owner, and the other tests sign in as the same person.
test('keeps the settings on the phone and the server, and fills in the saved signature', async ({ page, context }) => {
  const shoot = async (name: string, width: 390 | 1280) => {
    await page.evaluate(() => document.fonts.ready);
    await expectNoSidewaysScroll(page);
    await page.screenshot({ path: `e2e/shots/${name}-chromium-${width}.png` });
  };
  const me = async () => (await (await page.request.get('/api/me')).json()) as Me;
  await page.goto('/');
  await signIn(page);
  await page.getByRole('link', { name: 'Settings' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Settings' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Save changes' })).toBeHidden();
  await page.getByRole('button', { name: 'Update now' }).click();
  await expect(page.getByText('Up to date.')).toBeVisible();

  // With no signal it is saved here, and sent later.
  await context.setOffline(true);
  await page.getByLabel('First name').fill(' ');
  await expect(page.getByRole('button', { name: 'Enter your first name' })).toBeDisabled();
  await page.getByLabel('First name').fill('Amara');
  await page.getByLabel('Photo quality').selectOption('Small, sends fast');
  await sign(page, 'Saved signature');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Changes saved on this phone.')).toBeVisible();
  await expect(page.getByText('Your settings. Offline. It sends itself when you reconnect.')).toBeVisible();
  await page.reload().catch(() => {});
  await context.setOffline(false);
  await page.goto('/settings');
  await expect(page.getByLabel('Photo quality')).toHaveValue('small');
  await expect.poll(async () => (await me()).photoQuality).toBe('small');
  expect((await me()).signature).toHaveLength(1);
  await expect(page.getByText('Everything has been sent.')).toBeVisible();
  await shoot('settings', 390);
  await page.locator('main').evaluate((main) => main.scrollTo(0, main.scrollHeight));
  await shoot('settings-end', 390);
  await page.setViewportSize({ width: 1280, height: 900 });
  await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
  await shoot('settings', 1280);
  await page.setViewportSize({ width: 390, height: 844 });

  await page.goto('/');
  expect(isPhone(page)).toBe(true);
  await startAudit(page, 'Fire safety');
  await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
  await addPhotos(page, 1, { name: 'Exit.jpg', body: await fridge(page, 'Exit', 2000, 1500) });
  await answer(page, 1, 10, 'Pass');
  const id = page.url().split('/').at(-1)!;
  await expect.poll(async () => (await (await page.request.get(`/api/audits/${id}`)).json()).files?.map((file: { width: number }) => file.width)).toEqual([1280]);
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  const signed = page.getByRole('link', { name: 'Continue to review' });
  await expect(signed).toBeVisible();
  await page.locator('main').evaluate((main) => main.scrollTo(0, main.scrollHeight));
  await shoot('sign-off-saved-signature', 390);
  // It can be done again, and is not filled in a second time.
  await page.getByRole('button', { name: 'Clear' }).click();
  await expect(page.getByRole('button', { name: 'Sign to continue' })).toBeDisabled();
  await page.reload();
  await expect(page.getByRole('button', { name: 'Sign to continue' })).toBeDisabled();
  await sign(page);
  await signed.click();
  await markFinished(page);
  await expect(page.getByText(/^Finished /)).toBeVisible();
});
