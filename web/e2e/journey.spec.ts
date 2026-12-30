import { mkdirSync, writeFileSync } from 'node:fs';
import { answer, expect, expectNoSidewaysScroll, markFinished, question, sharePdf, sign, signIn, startAudit, test } from './app';
import { pdfText } from './pdf';
import { addPhotos, fridge } from './pictures';

test('does a whole audit, from Today to the PDF', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page);
  await expect(page.getByText('0 of 18 answered')).toBeVisible();

  await answer(page, 1, 1, 'Pass');
  await answer(page, 2, 2, 'Fail');
  await page.getByRole('dialog').getByRole('link', { name: 'Create action' }).click();
  await expect(page.getByLabel('What needs doing')).toHaveValue('Get the fridge back to 5 °C or below.');
  await page.getByRole('button', { name: 'Tom Lindqvist' }).click();
  await page.getByRole('button', { name: 'High' }).click();
  const tomorrow = new Date(Date.now() + 86_400_000).toLocaleDateString('en-CA', { timeZone: 'Europe/London' });
  await page.getByLabel('Due date').fill(tomorrow);
  await expect(page.getByText('Tomorrow')).toBeVisible();
  await page.getByRole('button', { name: 'Create action' }).click();
  await expect(question(page, 2).getByText('Get the fridge back to 5 °C or below.')).toBeVisible();
  await question(page, 2).getByLabel('Comment').fill('Read 8 °C twice, door seal torn.');
  await addPhotos(page, 2, { name: 'Fridge.jpg', body: await fridge(page, '8.4 °C') });
  await answer(page, 3, 8, 'Pass');
  await answer(page, 9, 9, 'N/A');
  await answer(page, 10, 17, 'Pass');
  await expect(page.getByText('17 of 18 answered')).toBeVisible();
  await expect(page.getByText('1 failed, 1 critical')).toBeVisible();
  await expectNoSidewaysScroll(page);

  await page.getByRole('link', { name: 'Sign off, 1 unanswered' }).click();
  await expect(page.getByText('This audit failed')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Sign to continue' })).toBeDisabled();
  await page.getByLabel('Summary note').fill('Fridge 2 is out of use until the seal is replaced.');
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await expect(page.getByRole('button', { name: '1 question is not done' })).toBeDisabled();
  await page.getByRole('button', { name: 'Mark question 18 as N/A' }).click();
  await expect(page.getByText('Question 18 marked as N/A')).toBeVisible();
  await page.getByRole('button', { name: 'Undo N/A on question 18' }).click();
  await page.getByRole('link', { name: 'Answer question 18' }).click();
  await expect(question(page, 18)).toBeInViewport();
  await answer(page, 18, 18, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await expectNoSidewaysScroll(page);
  await markFinished(page);

  await expect(page).toHaveURL(/\/report$/);
  await expect(page.getByText(/^Finished /)).toBeVisible();
  await expect(page.getByRole('heading', { name: 'What failed' })).toBeVisible();
  await expectNoSidewaysScroll(page);
  const { name, data } = await sharePdf(page);
  expect(name).toMatch(/\.pdf$/);
  mkdirSync('e2e/shots', { recursive: true });
  writeFileSync(`e2e/shots/food-safety-${test.info().project.name}.pdf`, data);
  const pages = pdfText(data);
  const text = pages.join(' ');
  pages.forEach((page, i) => expect(page).toContain(`Page ${i + 1} of ${pages.length}`));
  for (const part of [
    'Northside Food safety Site Harbour Street 12 Harbour Street, NT1 4HS',
    'Audited by Amara Osei Area manager',
    'This audit failed 94% Critical failure: Fridge 2 at or below 5 °C.',
    '16 passed, 1 failed 1 not applicable',
    'Summary Fridge 2 is out of use until the seal is replaced.',
    'Cold storage 4 1 80%',
    'Hand washing 1 not applicable 3 0 100%',
    'What failed 2. Fridge 2 at or below 5 °C Critical Read 8 °C twice, door seal torn. Action: Get the fridge back to 5 °C or below. Tom Lindqvist, due',
    '1 Fridge 1 at or below 5 °C Pass 2 Fridge 2 at or below 5 °C Read 8 °C twice, door seal torn. Fail 3 Freezer at or below -18 °C Pass',
    '9 Cuts covered with blue plasters N/A',
    '18 No sign of pests Pass',
    'Signature Amara Osei',
  ]) {
    expect(text).toContain(part);
  }
});

test('keeps everything through a reload, and names every critical failure', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety', 'Mill Road');
  await answer(page, 1, 3, 'Fail');
  await question(page, 1).getByLabel('Comment').fill('Boxes in the back corridor.');
  await answer(page, 4, 6, 'Pass');
  await page.waitForTimeout(300);

  await page.reload();
  await expect(page.getByRole('heading', { level: 2, name: 'Equipment' })).toBeVisible();
  await expect(question(page, 6).getByRole('button', { name: 'Pass' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByText('6 of 10 answered')).toBeVisible();
  await page.getByRole('button', { name: /^Exits and doors, 4 of 4 answered, 3 failed/ }).click();
  await expect(question(page, 1).getByLabel('Comment')).toHaveValue('Boxes in the back corridor.');
  await page.getByRole('link', { name: 'Save and close' }).click();
  const row = page.getByRole('link', { name: /Fire safety/ });
  await expect(row).toContainText('6 of 10 answered');
  await row.click();

  await answer(page, 7, 10, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await expect(page.getByText('Critical failures: questions 1, 2 and 3.')).toBeVisible();
  await page.getByRole('button', { name: 'Type your name instead' }).click();
  await page.getByLabel('Your full name').fill('Amara Osei');
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  await expect(page.getByText(/^Finished /)).toBeVisible();
  const text = pdfText((await sharePdf(page)).data).join(' ');
  expect(text).toContain('This audit failed 70% Critical failures: questions 1, 2 and 3.');
  expect(text).toContain('Signed by typing the name Amara Osei');
});

test('says that nothing was scored, and never that all is well', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety', 'Station Kiosk');
  await page.getByRole('button', { name: /^People and records/ }).click();
  await page.getByRole('link', { name: 'Sign off, 10 unanswered' }).click();
  await expect(page.getByText('Nothing answered')).toBeVisible();
  await page.getByRole('link', { name: 'Back to the audit' }).click();
  await page.getByRole('button', { name: /^Exits and doors/ }).click();
  await answer(page, 1, 10, 'N/A');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  await expect(page.getByText(/^Finished /)).toBeVisible();
  const text = pdfText((await sharePdf(page)).data).join(' ');
  expect(text).toContain('Nothing scored No score 0 passed, none failed 10 not applicable');
  expect(text).not.toContain('What failed');
  expect(text).not.toContain('No critical failures');
});

test('keeps very long names inside the page', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await page.getByRole('link', { name: 'Start audit' }).click();
  const name = `Llanfairpwllgwyngyllgogerychwyrndrobwllllantysiliogogogoch ${test.info().project.name} distribution centre and staff canteen`;
  await page.getByRole('button', { name: 'Add a site' }).click();
  await page.getByRole('button', { name: 'Save site' }).click();
  await expect(page.getByText('Enter the name of the site')).toBeVisible();
  await page.getByLabel('Site name').fill(name);
  await page.getByLabel('Short code').fill('LLAN');
  await page.getByLabel('Address').fill('1 Station Road, Llanfairpwllgwyngyllgogerychwyrndrobwllllantysiliogogogoch, Isle of Anglesey');
  await page.getByRole('button', { name: 'Save site' }).click();
  await page.getByRole('group', { name: 'Checklist' }).getByRole('button', { name: 'Fire safety' }).click();
  await expectNoSidewaysScroll(page);
  await page.getByRole('button', { name: 'Start audit' }).click();
  await expect(question(page, 1)).toBeVisible();
  await answer(page, 1, 10, 'Pass');
  await question(page, 10).getByRole('button', { name: 'Comment on question 10' }).click();
  await question(page, 10).getByRole('textbox', { name: 'Comment' }).fill('W'.repeat(300));
  await expectNoSidewaysScroll(page);
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await expectNoSidewaysScroll(page);
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await expectNoSidewaysScroll(page);
  await markFinished(page);
  await expect(page.getByText(/^Finished /)).toBeVisible();
  await expectNoSidewaysScroll(page);
  const { data } = await sharePdf(page);
  writeFileSync(`e2e/shots/long-names-${test.info().project.name}.pdf`, data);
  expect(pdfText(data).join(' ')).toContain('distribution centre and staff canteen');
  await page.goto('/audits');
  await expect(page.getByText(name).filter({ visible: true }).first()).toBeVisible();
  await expectNoSidewaysScroll(page);
});

test('can be done with the keyboard alone', async ({ page, browserName }) => {
  // Safari moves to buttons and links with Option and Tab.
  const tab = browserName === 'webkit' ? 'Alt+Tab' : 'Tab';
  const to = async (name: string | RegExp, role: 'button' | 'link' = 'button', within = page.locator('body')) => {
    const target = within.getByRole(role, { name, exact: typeof name === 'string' });
    for (let i = 0; i < 80; i++) {
      if (await target.evaluate((element) => element === document.activeElement)) return;
      await page.keyboard.press(tab);
    }
    throw new Error(`${name} cannot be reached with the keyboard`);
  };
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Fire safety');
  for (let number = 1; number <= 10; number++) {
    if (!(await question(page, number).isVisible())) {
      await to(/^Next: /);
      await page.keyboard.press('Enter');
      await expect(question(page, number)).toBeVisible();
    }
    await to('Pass', 'button', question(page, number));
    await page.keyboard.press('Space');
    await expect(question(page, number).getByRole('button', { name: 'Pass' })).toHaveAttribute('aria-pressed', 'true');
  }
  await to('Go to sign off', 'link');
  await page.keyboard.press('Enter');
  await to('Type your name instead');
  await page.keyboard.press('Enter');
  for (let i = 0; i < 80 && !(await page.getByLabel('Your full name').evaluate((e) => e === document.activeElement)); i++) await page.keyboard.press(tab);
  await page.keyboard.type('Amara Osei');
  await to('Continue to review', 'link');
  await page.keyboard.press('Enter');
  await to('Mark as finished');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 1, name: 'Send report' })).toBeVisible();
  await to(/^Send to \d/);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: 'Report by email' })).toBeVisible();
  await expect(page.getByText(/^Finished /)).toBeVisible();
});
