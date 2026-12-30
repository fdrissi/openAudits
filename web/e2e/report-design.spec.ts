import { readFileSync } from 'node:fs';
import type { AuditReport } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, isPhone, question, sharePdf, signIn, startAudit } from './app';
import { finishAudit } from './approving';
import { addChecklist, ask, contentOf } from './checklists';
import { get, put } from './given';
import { pdfText } from './pdf';
import { test } from './phone';
import { addPhotos, fridge, logo } from './pictures';

test('changes the design of a report, which the next PDF has and the last one gets when it is rebuilt', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  const name = 'Bar round';
  await addChecklist(page, name, contentOf(['Kitchen', ask('Is the fridge cold?'), ask('Is the floor dry?')], ['Bar', ask('Is the ice clean?')]));

  const audit = async () => {
    await page.goto('/');
    await startAudit(page, name);
    await answer(page, 1, 1, 'Fail');
    await question(page, 1).getByRole('textbox', { name: 'Comment' }).fill('The door does not close.');
    await addPhotos(page, 1, { name: 'fridge.jpg', body: await fridge(page, '9.8 °C') });
    await answer(page, 2, 3, 'Pass');
    const id = idOf(page);
    await finishAudit(page);
    await page.goto(`/audits/${id}/report`);
    const { data } = await sharePdf(page);
    return { id, text: pdfText(data).join(' ') };
  };
  const first = await audit();
  for (const words of [name, 'Northside', 'What failed', 'All answers', 'The door does not close.', 'Is the ice clean?', 'Signature Amara Osei']) expect(first.text).toContain(words);

  await page.goto('/report-design');
  await page.getByRole('button', { name, exact: true }).click();
  const preview = page.getByRole('group', { name: 'Report preview' });
  await expect(page.getByText(/^With the latest finished audit: Harbour Street, /)).toBeVisible();
  await expect(preview).toContainText('The door does not close.');
  await page.getByLabel('Logo on the left').locator('input').setInputFiles({ name: 'left.png', mimeType: 'image/png', buffer: await logo(page, 'Northside', '#1F3A5F') });
  await expect(preview.getByRole('img', { name: 'Logo on the left' })).toBeVisible();
  await page.getByLabel('Logo on the right').locator('input').setInputFiles({ name: 'right.png', mimeType: 'image/png', buffer: await logo(page, 'Council', '#6B2E2E') });
  await page.getByRole('textbox', { name: 'Title' }).fill('Kitchen round');
  await page.getByRole('textbox', { name: 'Description' }).fill('What we look at every week.');
  await page.getByRole('textbox', { name: 'How to use this report' }).fill('Start with what failed.');
  await page.getByRole('textbox', { name: 'Confidentiality text' }).fill('For the council only.');
  await page.getByRole('checkbox', { name: 'Every answer' }).uncheck();
  await page.getByRole('checkbox', { name: 'Signature' }).uncheck();
  await page.getByRole('button', { name: 'Large', exact: true }).click();
  await expect(preview).toContainText('For the council only.');
  await expect(preview).not.toContainText('Is the ice clean?');
  await expect(preview.getByRole('img', { name: 'Logo on the right' })).toBeVisible();
  await expectNoSidewaysScroll(page);
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText(`Design saved for ${name}. New reports use it. Old ones keep theirs until you rebuild the PDF.`)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Save changes' })).toHaveCount(0);

  const second = await audit();
  for (const words of ['Kitchen round', 'What we look at every week.', 'Start with what failed.', 'For the council only.', 'The door does not close.']) expect(second.text).toContain(words);
  for (const words of ['All answers', 'Is the ice clean?', 'Signature']) expect(second.text).not.toContain(words);

  // The first one is as it was, until somebody has it made again.
  await page.goto(`/audits/${first.id}/report`);
  await expect(page.getByText('The design of this checklist has changed since this audit was finished.', { exact: false })).toBeVisible();
  expect(pdfText((await sharePdf(page)).data).join(' ')).toBe(first.text);
  await page.getByRole('button', { name: 'Rebuild the PDF' }).click();
  await expect(page.getByText(/^Design changed on /)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Rebuild the PDF' })).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Kitchen round' })).toBeVisible();
  const rebuilt = pdfText((await sharePdf(page)).data).join(' ');
  expect(rebuilt).toContain('For the council only.');
  expect(rebuilt).toContain('Design changed on');
  expect(rebuilt).not.toContain('Is the ice clean?');
  const report = await get<AuditReport>(page, `/api/audits/${first.id}`);
  expect([report.answers.length, report.outcome.failed, report.signature?.name]).toEqual([3, 1, 'Amara Osei']);
});

for (const sheet of [false, true]) {
  test(`shares the PDF of a report that somebody rebuilt meanwhile, ${sheet ? 'with a share sheet' : 'as a download'}`, async ({ phone, hasTouch }) => {
    test.skip(sheet && !hasTouch, 'Only a phone has a share sheet.');
    phone.sharesFiles = sheet;
    const page = await phone.open();
    await signIn(page);
    const name = 'Bar round';
    await addChecklist(page, name, contentOf(['Kitchen', ask('Is the fridge cold?')]));
    await page.goto('/');
    await startAudit(page, name);
    await answer(page, 1, 1, 'Pass');
    const id = idOf(page);
    await finishAudit(page);
    // It gets the design that the server has when it arrives.
    await expect.poll(async () => (await page.request.get(`/api/audits/${id}/report.pdf`)).status()).toBe(200);
    const share = page.getByRole('button', { name: 'Share as PDF' });
    const redesign = async (title: string) => {
      await page.goto('/report-design');
      await page.getByRole('button', { name, exact: true }).click();
      await page.getByRole('textbox', { name: 'Title' }).fill(title);
      await page.getByRole('button', { name: 'Save changes' }).click();
      await expect(page.getByText(`Design saved for ${name}.`, { exact: false })).toBeVisible();
    };
    await redesign('Kitchen round');
    await page.goto(`/audits/${id}/report`);
    await expect(page.getByRole('button', { name: 'Rebuild the PDF' })).toBeVisible();
    // The page opens with the report that this device keeps, and hears of the other one after the tap.
    await put(page, `/api/audits/${id}/rebuilt`, {});
    await page.addInitScript((id) => {
      const real = window.fetch;
      const held: Record<string, () => void> = {};
      Object.assign(window, { held });
      window.fetch = async (...given) => {
        const { pathname } = new URL(given[0] instanceof Request ? given[0].url : String(given[0]), location.href);
        const part = { [`/api/audits/${id}`]: 'report', [`/api/audits/${id}/report.pdf`]: 'pdf' }[pathname];
        const response = await real(...given);
        if (part && !(part in held)) await new Promise<void>((done) => (held[part] = done));
        return response;
      };
    }, id);
    const letGo = async (part: string) => {
      await page.waitForFunction((part) => part in (window as unknown as { held: object }).held, part);
      await page.evaluate((part) => (window as unknown as { held: Record<string, () => void> }).held[part]!(), part);
    };
    await page.reload();
    const download = sheet ? null : page.waitForEvent('download');
    await share.click();
    await letGo('report');
    await expect(page.getByRole('heading', { name: 'Kitchen round' })).toBeVisible();
    await expect(page.getByText('Making the PDF. This takes a few seconds.')).toBeVisible();
    await letGo('pdf');
    if (download) {
      expect(pdfText(readFileSync(await (await download).path())).join(' ')).toContain('Kitchen round');
      return;
    }
    const ready = page.getByRole('button', { name: 'PDF ready, share it' });
    await ready.click();
    const { length } = await (await page.request.get(`/api/audits/${id}/report.pdf`)).body();
    await expect.poll(() => page.evaluate(() => (window as unknown as { shared: { size: number }[] }).shared.map(({ size }) => size))).toEqual([length]);

    // One that lies ready is not the one to share after the next change.
    await redesign('Morning round');
    await page.goto(`/audits/${id}/report`);
    await letGo('report');
    await share.click();
    await letGo('pdf');
    await expect(ready).toBeVisible();
    await page.getByRole('button', { name: 'Rebuild the PDF' }).click();
    await expect(page.getByRole('heading', { name: 'Morning round' })).toBeVisible();
    await expect(ready).toHaveCount(0);
    await expect(share).toBeVisible();
  });
}

test('refuses a design that is too long, and keeps what was typed for every checklist', async ({ phone }) => {
  const page = await phone.open('/report-design');
  await signIn(page);
  const name = 'Bar round';
  await addChecklist(page, name, contentOf(['Kitchen', ask('Is the fridge cold?')]));
  await page.reload();
  await page.getByRole('button', { name, exact: true }).click();
  await expect(page.getByText('With example answers, because there is no finished audit of this checklist yet.')).toBeVisible();
  await expect(page.getByRole('group', { name: 'Report preview' })).toContainText('An example of a comment about what was found.');
  await page.getByRole('textbox', { name: 'Title' }).fill('a'.repeat(201));
  await page.getByRole('button', { name: 'Email delivery' }).click();
  await expect(page.getByRole('region', { name: 'Preview of the email' })).toBeVisible();
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('The title is too long. Use up to 200 characters.')).toBeVisible();
  await page.getByRole('button', { name: 'Fire safety', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('');
  await page.getByRole('button', { name, exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('a'.repeat(201));
  await page.getByRole('textbox', { name: 'Title' }).fill('');
  await expect(page.getByRole('button', { name: 'Save changes' })).toHaveCount(0);
  if (isPhone(page)) await expectNoSidewaysScroll(page);
});
