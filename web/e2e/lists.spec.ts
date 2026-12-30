import { answer, expect, expectNoSidewaysScroll, isPhone, markFinished, sign, signIn, startAudit, test } from './app';

test('finds an audit in the list and opens its report', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Opening checks', 'Mill Road');
  await answer(page, 1, 12, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  await expect(page.getByRole('button', { name: 'Share as PDF' })).toBeVisible();

  await page.goto('/audits');
  await expect(page).toHaveURL(isPhone(page) ? '/audits' : '/reports');
  const search = page.getByRole('searchbox', { name: 'Search checklist, site or person' });
  await search.fill('opening mill');
  if (isPhone(page)) await page.getByRole('button', { name: /^Finished/ }).click();
  else await page.getByLabel('Status').selectOption('Finished');
  const row = page.getByRole('link', { name: /Opening checks/ }).first();
  await expect(row).toBeVisible();
  await expect(page.getByRole('link', { name: /Food safety|Fire safety/ })).toHaveCount(0);
  await expectNoSidewaysScroll(page);
  await row.click();
  await expect(page).toHaveURL(/\/report$/);
  await expect(page.getByText('No critical failures')).toBeVisible();
  await expect(page.getByText('12 passed, none failed')).toBeVisible();

  await page.getByRole('link', { name: 'Back to audits' }).click();
  await search.fill('nothing like this');
  await expect(page.getByText(/^No (audits|reports) match\./)).toBeVisible();
});

test('says so when an audit does not exist', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await page.goto('/audits/019b6700-0000-7000-8000-00000000dead/report');
  await expect(page.getByRole('heading', { name: 'This audit is no longer there' })).toBeVisible();
  await page.getByRole('link', { name: 'Go to audits' }).click();
  await expect(page.getByRole('searchbox')).toBeVisible();
});
