import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import type { Bootstrap, Mark, PeopleList } from '../src/api/types';
import { expect, expectNoSidewaysScroll, signIn } from './app';
import { addChecklist, ask, contentOf } from './checklists';
import { monday } from './figures';
import { get, giveReport, put } from './given';
import { setText } from './looking';
import { test } from './phone';
import { fridge } from './pictures';
import { openZip } from './zip';

// The photos of the reports as a page of their own. The ones in an audit are in photos.spec.ts.

test.use({ now: monday });

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const tiles = (page: Page) => page.getByRole('main').getByRole('listitem').getByRole('button');
const groups = (page: Page) => page.getByRole('main').getByRole('heading', { level: 2 });
const viewer = (page: Page) => page.getByRole('dialog');

const drawn: Mark[] = [
  { kind: 'arrow', colour: 'red', points: [[620, 420], [430, 180]], text: '' },
  { kind: 'pen', colour: 'yellow', points: [[80, 300], [200, 330], [320, 300], [200, 270], [80, 300]], text: '' },
  { kind: 'text', colour: 'red', points: [[600, 480]], text: 'Too warm' },
];

// Four photos: two of 18 January at Harbour Street, the first of them with marks, and one each at Mill Road on that
// day and on 5 January. Two are of a question that failed.
async function given(page: Page) {
  await addChecklist(page, 'Kitchen round', contentOf(['Kitchen', ask('Is the fridge cold?'), ask('Is the floor dry?')]));
  const [warm, cold] = [await fridge(page, '9 °C', 800, 600), await fridge(page, '3 °C', 800, 600)];
  await giveReport(page, { checklist: 'Kitchen round', on: '2027-01-18', failed: [1], comment: 'The door did not close.', photos: [{ of: 1, photo: warm, marks: drawn }, { of: 2, photo: cold }] });
  await giveReport(page, { checklist: 'Kitchen round', site: 'Mill Road', auditor: 'Tom Lindqvist', on: '2027-01-18', photos: [{ of: 1, photo: cold }] });
  await giveReport(page, { checklist: 'Kitchen round', site: 'Mill Road', on: '2027-01-05', failed: [2], photo: warm });
  return { warm };
}

test('shows the photos by site and day, narrows them by address, and opens one', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await page.goto('/photos');
  await expect(page.getByText('No photos yet.', { exact: false })).toBeVisible();
  await given(page);
  const asked: string[] = [];
  page.on('request', (request) => asked.push(new URL(request.url()).pathname));
  await page.reload();
  await expect(tiles(page)).toHaveCount(4);
  await expect(groups(page)).toHaveText(['Harbour StreetMon 18 January 2027', 'Mill RoadMon 18 January 2027', 'Mill RoadTue 5 January 2027']);
  await expect(page.getByRole('main').getByText('4 photos', { exact: true })).toBeVisible();
  await expectNoSidewaysScroll(page);
  await expect(page.getByRole('img', { name: 'Photo, marked: Too warm' })).toBeVisible();
  await page.waitForLoadState('networkidle');
  expect(asked.filter((path) => path.endsWith('/thumb')).length).toBeGreaterThan(0);
  expect(asked.filter((path) => /^\/api\/files\/.*\/(report|original)|\/api\/photos\/.*\/file/.test(path))).toEqual([]);

  // The address holds the filters, also after a report was opened.
  await page.getByRole('checkbox', { name: 'Failed only' }).click();
  await expect(tiles(page)).toHaveCount(2);
  await page.getByLabel('Site', { exact: true }).selectOption('Mill Road');
  await expect(tiles(page)).toHaveCount(1);
  await expect(page).toHaveURL(/site=.*failed=1|failed=1.*site=/);
  await tiles(page).click();
  await expect(viewer(page)).toContainText('1 of 1');
  await viewer(page).getByRole('link', { name: 'Open report' }).click();
  await expect(page).toHaveURL(/\/report$/);
  await page.goBack();
  await expect(tiles(page)).toHaveCount(1);
  await expect(page.getByRole('checkbox', { name: 'Failed only' })).toBeChecked();
  await page.getByLabel('Auditor', { exact: true }).selectOption('Tom Lindqvist');
  await expect(page.getByText('No photos match. Clear the filters.')).toBeVisible();
  await button(page, 'Clear filters').click();
  await expect(tiles(page)).toHaveCount(4);
});

test('opens a photo with what it is of, and goes on by button, key and swipe', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await given(page);
  await page.goto('/photos');
  await tiles(page).first().click();
  const dialog = viewer(page);
  await expect(dialog.getByRole('heading', { name: 'Is the fridge cold?' })).toBeVisible();
  await expect(dialog).toContainText('1 of 4');
  for (const words of ['Fail', 'The door did not close.', 'Harbour Street', 'Kitchen round', 'Mon 18 January 2027', 'Amara Osei']) await expect(dialog).toContainText(words);
  await expect(dialog.getByRole('img', { name: 'Photo, marked: Too warm' })).toBeVisible();
  await expect.poll(() => dialog.locator('img').evaluate((image: HTMLImageElement) => image.complete && new URL(image.src).pathname)).toMatch(/\/report$/);
  await expect(button(page, 'Previous')).toHaveAttribute('aria-disabled', 'true');

  await button(page, 'Next').click();
  await expect(dialog).toContainText('2 of 4');
  await expect(dialog.getByRole('heading', { name: 'Is the floor dry?' })).toBeVisible();
  await page.keyboard.press('ArrowRight');
  await expect(dialog).toContainText('3 of 4');
  await expect(dialog).toContainText('Tom Lindqvist');
  await page.keyboard.press('ArrowLeft');
  await expect(dialog).toContainText('2 of 4');

  // A finger across the photo. Up and down is not a step to the side.
  const frame = dialog.locator('img').locator('..');
  const finger = async (x: number, y: number) => {
    const box = (await frame.boundingBox())!;
    const from = { clientX: box.x + box.width / 2, clientY: box.y + box.height / 2 };
    const pointer = { pointerId: 5, pointerType: 'touch', isPrimary: true, bubbles: true };
    await frame.dispatchEvent('pointerdown', { ...pointer, ...from });
    await frame.dispatchEvent('pointerup', { ...pointer, clientX: from.clientX + x, clientY: from.clientY + y });
  };
  await finger(-120, 10);
  await expect(dialog).toContainText('3 of 4');
  await finger(-60, 200);
  await expect(dialog).toContainText('3 of 4');
  await finger(-120, 0);
  await expect(dialog).toContainText('4 of 4');
  await expect(button(page, 'Next')).toHaveAttribute('aria-disabled', 'true');
  await finger(-120, 0);
  await expect(dialog).toContainText('4 of 4');
  await finger(120, 0);
  await expect(dialog).toContainText('3 of 4');
  await expectNoSidewaysScroll(page);

  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(tiles(page).nth(2)).toBeFocused();
});

test('has room for the site and the day of the photos with large text', async ({ phone, browserName }) => {
  const page = await phone.open('/photos');
  await signIn(page);
  const { warm } = await given(page);
  // A day with long words.
  await giveReport(page, { checklist: 'Kitchen round', on: '2026-12-30', photos: [{ of: 1, photo: warm }] });
  // How far the headings reach into the photos, and the page beyond the screen.
  const over = () =>
    page.evaluate(() => {
      const { scrollWidth, clientWidth } = document.documentElement;
      const into = [...document.querySelectorAll('main section')].map((one) => one.querySelector('h2')!.getBoundingClientRect().bottom - one.querySelector('ul')!.getBoundingClientRect().top);
      return { into: into.length > 0 && Math.max(0, ...into), beyond: scrollWidth - clientWidth };
    });
  const fits = { into: 0, beyond: 0 };
  for (const width of [390, 768]) {
    await page.setViewportSize({ width, height: 844 });
    await page.goto('/photos');
    await expect(tiles(page)).not.toHaveCount(0);
    expect(await over()).toEqual(fits);
    const height = await groups(page).first().evaluate((one) => one.clientHeight);
    expect(height, 'one line at the usual size').toBe(24);
    // While the page is open, and then as the browser has it from the start.
    await page.evaluate(() => (document.documentElement.style.fontSize = '200%'));
    await expect.poll(over).toEqual(fits);
    if (browserName !== 'chromium') continue;
    await setText(page, 200);
    await page.goto('about:blank');
    await page.goto('/photos');
    await expect(tiles(page)).not.toHaveCount(0);
    await expect.poll(over).toEqual(fits);
    await setText(page, 100);
    await page.goto('about:blank');
  }
});

test('has room for the tabs of the phone with large text', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await page.setViewportSize({ width: 390, height: 844 });
  const tabs = page.getByRole('navigation', { name: 'Main' }).getByRole('link');
  await expect(tabs).toHaveText(['Today', 'Audits', 'Actions', 'Insights']);
  const widths = await tabs.evaluateAll((all) => all.map((one) => one.getBoundingClientRect().width));
  expect(new Set(widths)).toEqual(new Set([97.5]));
  await page.evaluate(() => (document.documentElement.style.fontSize = '200%'));
  await expectNoSidewaysScroll(page);
});

// Also not the photos of their own audit at another site, which is in no figure either.
test('gives somebody with one site the photos of that site only', async ({ phone, other }) => {
  const page = await phone.open();
  await signIn(page);
  await given(page);
  const { people } = await get<PeopleList>(page, '/api/people?search=tom');
  const { sites } = await get<Bootstrap>(page, '/api/bootstrap');
  const [tom] = people;
  await put(page, `/api/people/${tom!.id}`, { ...tom!.details!, siteIds: [sites.find(({ name }) => name === 'Harbour Street')!.id], rev: tom!.rev + 1, password: '', welcome: false });
  const theirs = await other.open();
  await signIn(theirs, 'tom@northside.example');
  await theirs.goto('/photos');
  await expect(tiles(theirs)).toHaveCount(2);
  await expect(groups(theirs)).toHaveText(['Harbour StreetMon 18 January 2027']);
  await expect(theirs.getByText('Only the sites and checklists that you may see.', { exact: false })).toBeVisible();
  await expect(theirs.getByRole('option', { name: 'Mill Road' })).toHaveCount(0);
});

test('says that the photos need a connection, and shows them when it is back', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await given(page);
  await page.goto('/photos');
  await expect(tiles(page)).toHaveCount(4);
  await phone.context!.setOffline(true);
  await page.getByRole('checkbox', { name: 'Failed only' }).click();
  await expect(page.getByText('These photos did not load.', { exact: false })).toBeVisible();
  // Not the ones of the filter before.
  await expect(tiles(page)).toHaveCount(0);
  await expect(page.getByText('4 photos')).toHaveCount(0);
  await phone.context!.setOffline(false);
  await expect(tiles(page)).toHaveCount(2);
});

test('downloads the chosen photos with what is drawn on them, as they are on the screen', async ({ phone, browserName }, info) => {
  test.slow();
  const page = await phone.open();
  await signIn(page);
  const { warm } = await given(page);
  await page.goto('/photos');
  await tiles(page).first().click();
  await expect.poll(() => viewer(page).locator('img').evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth)).toBe(800);
  // Playwright has no picture of a part in WebKit, see playwright.config.ts.
  const seen = browserName === 'chromium' ? await photoOnScreen(page) : null;
  const alone = page.waitForEvent('download');
  await button(page, 'Download').click();
  const one = await alone;
  expect(one.suggestedFilename()).toMatch(/^2027-01-18, Harbour Street, .*\.jpg$/);
  await one.saveAs(info.outputPath('one.jpg'));
  await button(page, 'Close').click();

  await page.getByRole('checkbox', { name: 'Select the photo of Is the fridge cold?, Kitchen round, Harbour Street', exact: false }).check();
  await expect(page.getByText('1 photo selected')).toBeVisible();
  await page.getByRole('checkbox', { name: 'Select every photo of this list' }).click();
  await expect(page.getByText('4 photos selected')).toBeVisible();
  await expectNoSidewaysScroll(page);
  await button(page, 'Download').click();
  const files = page.getByRole('region', { name: 'Your files' });
  await expect(files.getByText('4 photos in one file')).toBeVisible({ timeout: 30_000 });
  const arriving = page.waitForEvent('download');
  await button(page, 'Download').click();
  const path = info.outputPath('photos.zip');
  await (await arriving).saveAs(path);
  const zip = openZip(path);
  expect(zip.names).toHaveLength(4);
  const [marked] = zip.names.filter((name) => zip.read(name).equals(readFileSync(info.outputPath('one.jpg'))));
  expect(marked).toBeDefined();
  if (!seen) return;
  expect(await unlike(page, seen, zip.read(marked!))).toBeLessThan(35);
  expect(await unlike(page, seen, warm)).toBeGreaterThan(70);
});

// The photo that is open, without the empty room beside it.
async function photoOnScreen(page: Page): Promise<Buffer> {
  await page.evaluate(() => document.fonts.ready);
  const box = (await viewer(page).locator('img').boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize()!.width);
  const [width, height] = box.width / box.height > 4 / 3 ? [(box.height * 4) / 3, box.height] : [box.width, (box.width * 3) / 4];
  return page.screenshot({ clip: { x: box.x + (box.width - width) / 2, y: box.y + (box.height - height) / 2, width, height } });
}

// How far two pictures are apart where they differ most, from 0 to 255, in squares of a fortieth of their width.
const unlike = (page: Page, ...pictures: [Buffer, Buffer]) =>
  page.evaluate(
    async (all) => {
      const read = async (data: string) => {
        const image = new Image();
        image.src = data;
        await image.decode();
        const canvas = document.createElement('canvas');
        [canvas.width, canvas.height] = [800, 600];
        const pen = canvas.getContext('2d')!;
        pen.drawImage(image, 0, 0, 800, 600);
        return pen.getImageData(0, 0, 800, 600).data;
      };
      const [a, b] = [await read(all[0]!), await read(all[1]!)];
      let most = 0;
      for (let top = 0; top < 600; top += 20)
        for (let left = 0; left < 800; left += 20)
          for (let colour = 0; colour < 3; colour++) {
            let sum = 0;
            for (let y = top; y < top + 20; y++) for (let x = left; x < left + 20; x++) sum += a[(y * 800 + x) * 4 + colour]! - b[(y * 800 + x) * 4 + colour]!;
            most = Math.max(most, Math.abs(sum) / 400);
          }
      return most;
    },
    pictures.map((picture, i) => `data:image/${i === 0 ? 'png' : 'jpeg'};base64,${picture.toString('base64')}`),
  );
