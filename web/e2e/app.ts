import { readFileSync } from 'node:fs';
import { expect, test as base, type Page } from '@playwright/test';

export const ownerEmail = 'owner@northside.example';
const ownerPassword = process.env.E2E_PASSWORD!;

// The browser itself writes these down: "not signed in", "not allowed", "not there", "changed", "refused", "too often", "busy" and "no signal". All are met on purpose.
export const expected = /the server responded with a status of (401|403|404|409|422|429|500|503)|ERR_(INTERNET_DISCONNECTED|CONNECTION_REFUSED|CONNECTION_RESET|EMPTY_RESPONSE)|WebKit encountered an internal error|Could not connect to|The network connection was lost/;

// Every test fails when the page asks another address for anything, or writes an error to the console.
export const test = base.extend({
  page: async ({ page, baseURL, browserName }, use) => {
    const outside: string[] = [];
    const errors: string[] = [];
    page.on('request', (request) => {
      const { origin, protocol } = new URL(request.url());
      if (origin !== baseURL && protocol !== 'blob:' && protocol !== 'data:') outside.push(request.url());
    });
    page.on('pageerror', (error) => errors.push(String(error)));
    page.on('console', (message) => {
      if (message.type() === 'error' && !expected.test(message.text())) errors.push(message.text());
    });
    // A test cannot tap on the share sheet of a phone. Without it the app downloads.
    await page.addInitScript(() => Reflect.deleteProperty(Navigator.prototype, 'canShare'));
    // In WebKit page.route() no longer sees the requests of a page that has a service worker. There the worker has
    // offline.spec.ts, which goes without page.route().
    if (browserName === 'webkit') await page.addInitScript(() => Reflect.deleteProperty(Navigator.prototype, 'serviceWorker'));
    await use(page);
    expect(outside, 'requests to other addresses').toEqual([]);
    expect(errors, 'errors in the console').toEqual([]);
  },
});

export { expect };

export async function signIn(page: Page, email = ownerEmail, password = ownerPassword) {
  await page.getByLabel('Email').fill(email);
  await page.getByRole('textbox', { name: 'Password' }).fill(password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).not.toHaveURL(/\/sign-in/);
}

export async function expectNoSidewaysScroll(page: Page) {
  const extra = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(extra, 'width beyond the screen').toBe(0);
}

// A table scrolls in a box of its own, so the page does not show that it is too wide.
export async function expectTableFits(page: Page, name: string) {
  const extra = await page.getByRole('region', { name, exact: true }).evaluate((box) => box.scrollWidth - box.clientWidth);
  expect(extra, `width of ${name} beyond its box`).toBe(0);
}

export const isPhone = (page: Page) => page.viewportSize()!.width < 768;

// Starts an audit from Today and waits until its first question shows. Leaves the date and the auditor as they are.
export async function startAudit(page: Page, checklist = 'Food safety', site = 'Harbour Street') {
  await page.getByRole('link', { name: 'Start audit' }).click();
  await page.getByRole('group', { name: 'Checklist' }).getByRole('button', { name: checklist }).click();
  // There can be more sites than are listed.
  await page.getByRole('searchbox', { name: 'Search sites' }).fill(site);
  await page.getByRole('group', { name: 'Site' }).getByRole('button', { name: site }).click();
  await page.getByRole('button', { name: 'Start audit' }).click();
  await expect(question(page, 1)).toBeVisible();
}

// The audit on screen.
export const idOf = (page: Page) => new URL(page.url()).pathname.split('/')[2]!;

export const question = (page: Page, number: number) => page.getByRole('region', { name: `Question ${number}`, exact: true });

// Gives the same answer to a run of questions, and goes to the next section when one ends.
export async function answer(page: Page, from: number, to: number, name: 'Pass' | 'Fail' | 'N/A') {
  await expect(page.getByRole('region', { name: /^Question/ }).first()).toBeVisible();
  for (let number = from; number <= to; number++) {
    if (!(await question(page, number).isVisible())) await page.getByRole('button', { name: /^Next: / }).click();
    const button = question(page, number).getByRole('button', { name, exact: true });
    await button.click();
    await expect(button).toHaveAttribute('aria-pressed', 'true');
  }
}

// Draws a signature as a finger or a mouse would.
export async function sign(page: Page, box = 'Signature box') {
  const pad = page.getByRole('img', { name: box });
  await pad.scrollIntoViewIfNeeded();
  const { x: left, y: top, width, height } = (await pad.boundingBox())!;
  const at = (x: number, y: number) => [left + width * x, top + height * y] as const;
  await page.mouse.move(...at(0.15, 0.6));
  await page.mouse.down();
  for (const [x, y] of [[0.25, 0.25], [0.32, 0.7], [0.42, 0.35], [0.5, 0.65], [0.62, 0.4], [0.75, 0.6]] as const) await page.mouse.move(...at(x, y), { steps: 4 });
  await page.mouse.up();
}

// Finishes the audit from its review, and goes to the report without sending it.
export async function markFinished(page: Page) {
  await page.getByRole('button', { name: 'Mark as finished' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Send report' })).toBeVisible();
  await page.getByRole('link', { name: 'To the report' }).click();
  await expect(page).toHaveURL(/\/report$/);
}

// From the last answer of the audit on screen to its report.
export async function finish(page: Page) {
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  await expect(page.getByText(/^Finished /)).toBeVisible();
}

// The PDF of the report on screen, as a person gets it.
export async function sharePdf(page: Page): Promise<{ name: string; data: Buffer }> {
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Share as PDF' }).click();
  const file = await download;
  return { name: file.suggestedFilename(), data: readFileSync(await file.path()) };
}
