import type { Page } from '@playwright/test';
import type { AuditDetails, Bootstrap, Me } from '../src/api/types';
import { newId } from '../src/ids';
import { expect, isPhone, signIn } from './app';
import { dayFromNow, get, giveReport, put } from './given';
import { kept, test } from './phone';
import { addSchedule } from './schedules';
import type { OwnServer } from './server';

// An answer that comes after something was changed, and so belongs to what was there before. Each test has a server and
// a browser of its own.

// Holds the next answer to such a request. asked comes true when the server has answered, and letGo waits until the
// page has had the answer and has drawn what it makes of it.
async function hold(page: Page, server: OwnServer, match: RegExp) {
  const heard = () => page.evaluate((path) => performance.getEntriesByType('resource').filter(({ name }) => new RegExp(path).test(name)).length, match.source);
  const before = await heard();
  let release = () => {};
  const asked = server.next(new RegExp(`^GET ${match.source}`), { held: new Promise<void>((come) => (release = come)) });
  const letGo = async () => {
    release();
    await expect.poll(heard).toBeGreaterThan(before);
    await page.evaluate(() => new Promise((shown) => requestAnimationFrame(() => requestAnimationFrame(shown))));
  };
  return { asked, letGo };
}

test('keeps the audits of the new filter when older ones of the last filter come after them', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  const [{ checklists, sites }, me] = [await get<Bootstrap>(page, '/api/bootstrap'), await get<Me>(page, '/api/me')];
  const audit = { checklistVersionId: checklists[0]!.versionId, siteId: sites[0]!.id, auditorId: me.id, date: dayFromNow(0), startedAt: new Date().toISOString(), rev: 1 } satisfies AuditDetails;
  await Promise.all(Array.from({ length: 110 }, () => put(page, `/api/audits/${newId()}`, audit)));
  await page.goto('/audits');
  const all = page.getByText(isPhone(page) ? '110 audits' : '110 reports', { exact: true });
  const older = page.getByRole('button', { name: 'Show older' });
  await expect(all).toBeVisible();

  const { asked, letGo } = await hold(page, server, /\/api\/audits\?.*after=/);
  await older.click();
  await asked;
  if (isPhone(page)) await page.getByRole('button', { name: /^In progress/ }).click();
  else await page.getByLabel('Status').selectOption('In progress');
  await expect(older).toBeVisible();
  await expect(all).toBeVisible();

  await letGo();
  // Of the 110 the phone knows 100 now. How many there are, and that there are more, is still what the server said.
  await expect(all).toBeVisible();
  await older.click();
  await expect(older).toBeEnabled();
  await older.click();
  await expect(older).toHaveCount(0);
  await expect(all).toBeVisible();
});

test('keeps the stopped schedules when the running ones come after them', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addSchedule(page, dayFromNow(1));
  await page.goto('/schedule/all');
  const running = page.getByRole('link', { name: 'Daily check', exact: true });
  await expect(running).toBeVisible();

  // The list is asked for again when the import closes.
  await page.getByRole('button', { name: 'Import', exact: true }).click();
  const { asked, letGo } = await hold(page, server, /\/api\/schedules\?.*stopped=false/);
  await page.getByRole('button', { name: 'Close', exact: true }).click();
  await asked;
  await page.getByLabel('Which schedules').selectOption('stopped');
  await expect(page.getByText('Nothing was stopped.')).toBeVisible();

  await letGo();
  await expect(running).toHaveCount(0);
  await expect(page.getByText('Nothing was stopped.')).toBeVisible();
});

test('leaves a report out of the archive when what was archived comes after it was moved back', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  const id = await giveReport(page, { checklist: 'Fire safety' });
  await put(page, '/api/audits/archived', { ids: [id], archived: true });
  let release = () => {};
  const asked = server.next(/^GET \/api\/bootstrap/, { held: new Promise<void>((come) => (release = come)) });
  await page.goto(`/audits/${id}/report`);
  const note = page.getByRole('note', { name: 'Archived' });
  await expect(note).toBeVisible();
  await asked;
  await note.getByRole('button', { name: 'Move back to reports' }).click();
  await expect(note).toHaveCount(0);
  expect(await kept(page, 'reports')).toEqual([1]);

  release();
  // The phone lets go of what it was told is archived. The page still shows what the server said last.
  await expect.poll(() => kept(page, 'reports')).toEqual([0]);
  await expect(page.getByRole('link', { name: 'Send by email' })).toBeVisible();
  await expect(note).toHaveCount(0);
});
