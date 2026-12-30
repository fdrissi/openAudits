import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import type { AuditReport, SetUp, SiteList } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, isPhone, markFinished, question, sharePdf, sign, signIn, startAudit } from './app';
import { pdfText } from './pdf';
import { installed, test } from './phone';
import { logo } from './pictures';

// What sets up the company, each time with a server and a browser of its own.

const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const row = (page: Page, name: string) => page.getByRole('rowheader', { name: new RegExp(`^${name}`) }).getByRole('button');
const heading = (page: Page, name: string) => page.getByRole('heading', { level: 2, name, exact: true });
const which = (page: Page, what: string) => page.getByRole('combobox', { name: `Which ${what}` });

async function save(page: Page, note: string) {
  await button(page, 'Save').click();
  await expect(page.getByText(note, { exact: true })).toBeVisible();
}

async function open(page: Page, name: string) {
  await row(page, name).click();
  await expect(heading(page, name)).toBeFocused();
}

// Archives what is open, and brings it back.
async function awayAndBack(page: Page, what: string, name: string, says: string) {
  await button(page, `Archive this ${what}`).click();
  const dialog = page.getByRole('dialog', { name: `Archive ${name}?` });
  await expect(dialog.getByRole('button', { name: 'Keep it' })).toBeFocused();
  await expect(dialog).toContainText(says);
  await dialog.getByRole('button', { name: `Archive ${what}` }).click();
  await expect(page.getByText(`${name} archived.`)).toBeVisible();
  await expect(row(page, name)).toHaveCount(0);
  await which(page, `${what}s`).selectOption('archived');
  await open(page, name);
  await button(page, `Bring back this ${what}`).click();
  await expect(page.getByText(`${name} is back.`)).toBeVisible();
  await expect(row(page, name)).toHaveCount(0);
  await which(page, `${what}s`).selectOption('in use');
  await expect(row(page, name)).toBeVisible();
}

async function finishAudit(page: Page) {
  await page.goto('/');
  await startAudit(page, 'Opening checks');
  await answer(page, 1, 12, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
}

test('sets up departments, fixers and tags, and everything is still there later', async ({ phone }) => {
  const page = await phone.open('/sites/departments');
  await signIn(page);

  // A department with everything it has.
  await button(page, 'Add department').click();
  await expect(heading(page, 'New department')).toBeFocused();
  await button(page, 'Save').click();
  await expect(field(page, 'Name')).toBeFocused();
  await expect(field(page, 'Name')).toHaveAccessibleDescription('Type a name.');
  await expect(page.getByText('Type a name.')).toHaveCount(1);
  await field(page, 'Name').fill('Cafes');
  await field(page, 'Short name').fill('CAF');
  await page.getByLabel('Choose a logo').setInputFiles({ name: 'Cafes.png', mimeType: 'image/png', buffer: await logo(page, 'Cafes', '#2C4A3E') });
  await page.getByLabel('Usual start time').fill('07:00');
  await page.getByLabel('Usual finish time').fill('17:30');
  await page.getByLabel('Who approves more time on actions').selectOption({ label: 'The auditor' });
  await save(page, 'Cafes saved.');
  await expect(row(page, 'Cafes')).toBeVisible();
  await button(page, 'Add department').click();
  await field(page, 'Name').fill('cafes');
  await button(page, 'Save').click();
  await expect(field(page, 'Name')).toHaveAccessibleDescription('Another department has this name.');
  await field(page, 'Name').fill('Kiosks');
  await save(page, 'Kiosks saved.');
  await expectNoSidewaysScroll(page);

  // A fixer from outside, who is the default one of a department, and one of the team.
  await page.goto('/sites/fixers');
  await button(page, 'Add fixer').click();
  await field(page, 'Full name').fill('Sam Repair');
  await field(page, 'Email').fill('sam@repairs.example');
  await field(page, 'Cc emails').fill('office@repairs.example, desk@repairs.example');
  await page.getByLabel('Department').selectOption({ label: 'Cafes' });
  await page.getByLabel('Approval required').check();
  await page.getByLabel('Default fixer').check();
  await save(page, 'Sam Repair saved.');
  await button(page, 'Add fixer').click();
  await page.getByLabel('Person').selectOption({ label: 'Tom Lindqvist' });
  await expect(field(page, 'Email')).toHaveCount(0);
  await save(page, 'Tom Lindqvist saved.');
  await button(page, 'Add fixer').click();
  await page.getByLabel('Person').selectOption({ label: 'Tom Lindqvist' });
  await button(page, 'Save').click();
  await expect(page.getByLabel('Person')).toBeFocused();
  await expect(page.getByLabel('Person')).toHaveAccessibleDescription('This person is a fixer already.');
  await button(page, 'Cancel').click();
  await expect(button(page, 'Add fixer')).toBeFocused();

  // Tags.
  await page.goto('/sites/tags');
  await button(page, 'Add category').click();
  await field(page, 'Name').fill('Region');
  await field(page, 'Description').fill('Where the site is');
  for (const [i, tag] of ['North', 'South', 'Northern'].entries()) {
    await button(page, 'Add a tag').click();
    await expect(field(page, `Tag ${i + 1}`)).toBeFocused();
    await field(page, `Tag ${i + 1}`).fill(tag);
  }
  await button(page, 'Remove tag 3').click();
  await save(page, 'Region saved.');

  await page.reload();
  await open(page, 'Region');
  await expect(field(page, 'Description')).toHaveValue('Where the site is');
  await expect(page.getByLabel('Show on')).toHaveValue('sites');
  await expect(field(page, 'Tag 1')).toHaveValue('North');
  await expect(field(page, 'Tag 2')).toHaveValue('South');
  await expect(field(page, 'Tag 3')).toHaveCount(0);
  await field(page, 'Tag 2').fill('Coast');
  await button(page, 'Archive tag 1').click();
  await save(page, 'Region saved.');
  await open(page, 'Region');
  const names = [await field(page, 'Tag 1').inputValue(), await field(page, 'Tag 2').inputValue()];
  expect(names.toSorted()).toEqual(['Coast', 'North']);
  await button(page, `Bring back tag ${names.indexOf('North') + 1}`).click();
  await page.getByLabel('Active').uncheck();
  await save(page, 'Region saved.');
  await expect(page.getByText('No tags yet.')).toBeVisible();
  await which(page, 'categories').selectOption('archived');
  await open(page, 'Region');
  await page.getByLabel('Active').check();
  await save(page, 'Region saved.');
  await which(page, 'categories').selectOption('in use');
  await expect(page.getByRole('row', { name: /^Region/ })).toContainText('Coast, North');

  await page.goto('/sites/fixers');
  await expect(page.getByRole('row', { name: /^Sam Repair/ })).toContainText('Default fixer');
  await open(page, 'Sam Repair');
  await expect(field(page, 'Full name')).toHaveValue('Sam Repair');
  await expect(field(page, 'Email')).toHaveValue('sam@repairs.example');
  await expect(field(page, 'Cc emails')).toHaveValue('office@repairs.example, desk@repairs.example');
  await expect(page.getByLabel('Department').locator('option:checked')).toHaveText('Cafes');
  await expect(page.getByLabel('Approval required')).toBeChecked();
  await expect(page.getByLabel('Default fixer')).toBeChecked();
  await awayAndBack(page, 'fixer', 'Sam Repair', 'Nobody can choose this fixer for a site until you bring them back.');

  await page.goto('/sites/departments');
  await open(page, 'Cafes');
  await expect(field(page, 'Short name')).toHaveValue('CAF');
  await expect(page.getByLabel('Usual start time')).toHaveValue('07:00');
  await expect(page.getByLabel('Usual finish time')).toHaveValue('17:30');
  await expect(page.getByLabel('Who approves more time on actions')).toHaveValue('auditor');
  await expect(button(page, 'Sam Repair')).toHaveAttribute('aria-pressed', 'true');
  await expect(button(page, 'Tom Lindqvist')).toHaveAttribute('aria-pressed', 'false');
  // The logo is a picture that can be shown.
  await expect.poll(() => page.getByRole('group', { name: 'Logo' }).locator('img').evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
  await button(page, 'Tom Lindqvist').click();
  await button(page, 'Remove logo').click();
  await save(page, 'Cafes saved.');
  await open(page, 'Cafes');
  await expect(button(page, 'Tom Lindqvist')).toHaveAttribute('aria-pressed', 'true');
  await expect(button(page, 'Remove logo')).toHaveCount(0);
  await awayAndBack(page, 'department', 'Cafes', 'No site is in it.');
});

test('sets up a site with everything it has, and finds it again', async ({ server, phone }) => {
  const page = await phone.open('/sites/departments');
  await signIn(page);
  const put = (path: string, data: object) => page.request.put(path, { data, headers: { Origin: server.url } });
  const id = (n: number) => `01980000-0000-7000-8000-0000000001${n}0`;
  await put(`/api/setup/departments/${id(1)}`, { name: 'Cafes', shortName: '', usualStart: '', usualFinish: '', extraTimeBy: 'admin', logoId: '', fixerIds: [] });
  await put(`/api/setup/fixers/${id(2)}`, { userId: '', name: 'Sam Repair', email: 'sam@repairs.example', cc: [], departmentId: '', approvalRequired: false, isDefault: false });
  await put(`/api/setup/tags/${id(3)}`, { name: 'Region', description: '', shownOn: 'sites', active: true, tags: [{ id: id(4), name: 'North', archived: false }, { id: id(5), name: 'South', archived: false }] });
  await page.goto('/sites');
  await expect(page.getByText('3 sites', { exact: true })).toBeVisible();

  await phone.context!.grantPermissions(['geolocation']);
  await phone.context!.setGeolocation({ latitude: 51.507222, longitude: -0.1275 });
  await button(page, 'Add site').click();
  await field(page, 'Name').fill('Park Gate');
  await page.getByLabel('Department').selectOption({ label: 'Cafes' });
  await field(page, 'Code').fill('PG');
  await field(page, 'Address').fill('12 Park Lane');
  await field(page, 'Postcode').fill('AB2 3EF');
  await button(page, 'Change time zone').click();
  await page.getByRole('searchbox', { name: 'Search a city or region' }).fill('lisbon');
  await page.getByRole('button', { name: /^Europe\/Lisbon/ }).click();
  await button(page, 'Change map position').click();
  await button(page, 'Get coordinates').click();
  await expect(page.getByText('This is where you are now. Check that it is the site.')).toBeVisible();
  await expect(field(page, 'Longitude')).toHaveValue('-0.127500');
  // It is not taken for a number, and nothing is sent.
  await field(page, 'Latitude').fill('north');
  await button(page, 'Save').click();
  await expect(field(page, 'Latitude')).toBeFocused();
  await expect(field(page, 'Latitude')).toHaveAccessibleDescription('Type a number, such as 51.5072.');
  await field(page, 'Latitude').fill('51.507222');
  await button(page, 'Change report emails').click();
  await field(page, 'To').fill('gate@northside.example, tom@northside');
  await field(page, 'Cc').fill('office@northside.example');
  await field(page, 'Bcc').fill('archive@northside.example');
  await button(page, 'Change tags and fixer').click();
  await button(page, 'South').click();
  await page.getByLabel('Usual fixer').selectOption({ label: 'Sam Repair' });
  await button(page, 'Save').click();
  await expect(field(page, 'To')).toBeFocused();
  await expect(field(page, 'To')).toHaveAttribute('aria-invalid', 'true');
  await field(page, 'To').fill('gate@northside.example, tom@northside.example');
  await expectNoSidewaysScroll(page);
  await save(page, 'Park Gate saved.');
  await expect(page.getByText('4 sites', { exact: true })).toBeVisible();

  await page.reload();
  await page.getByLabel('Tag', { exact: true }).selectOption({ label: 'South' });
  await expect(page.getByText('1 site', { exact: true })).toBeVisible();
  await page.getByRole('searchbox', { name: 'Search name, code or address' }).fill('mill');
  await expect(page.getByText('No sites match.')).toBeVisible();
  await page.getByRole('searchbox', { name: 'Search name, code or address' }).fill('park lane');
  await open(page, 'Park Gate');
  await expect(page.getByLabel('Department').locator('option:checked')).toHaveText('Cafes');
  await expect(field(page, 'Code')).toHaveValue('PG');
  await expect(field(page, 'Address')).toHaveValue('12 Park Lane');
  await expect(field(page, 'Postcode')).toHaveValue('AB2 3EF');
  await expect(page.getByRole('group', { name: 'Time zone' })).toContainText('Europe/Lisbon');
  await expect(page.getByRole('group', { name: 'Map position' })).toContainText('51.507222, -0.1275');
  await button(page, 'Change report emails').click();
  await expect(field(page, 'To')).toHaveValue('gate@northside.example, tom@northside.example');
  await expect(field(page, 'Cc')).toHaveValue('office@northside.example');
  await expect(field(page, 'Bcc')).toHaveValue('archive@northside.example');
  await expect(page.getByRole('group', { name: 'Tags and fixer' })).toContainText('1 tag, Sam Repair');
  await field(page, 'Name').fill('Park Gate North');
  await save(page, 'Park Gate North saved.');
  await open(page, 'Park Gate North');
  await awayAndBack(page, 'site', 'Park Gate North', 'It is no longer offered for a new audit.');
});

test('goes through a panel with the keyboard, and never loses what was typed', async ({ phone, browserName }) => {
  // Safari goes from field to field with Option and Tab, unless the person sets it to do so with Tab.
  const tab = browserName === 'webkit' ? 'Alt+Tab' : 'Tab';
  const page = await phone.open('/sites');
  await signIn(page);
  await row(page, 'Harbour Street').focus();
  await page.keyboard.press('Enter');
  await expect(heading(page, 'Harbour Street')).toBeFocused();
  await page.keyboard.press(tab);
  await expect(field(page, 'Name')).toBeFocused();
  await page.keyboard.press(tab);
  await expect(page.getByLabel('Department')).toBeFocused();
  await page.keyboard.press(tab);
  await expect(field(page, 'Code')).toBeFocused();
  await page.keyboard.press(tab);
  await expect(field(page, 'Postcode')).toBeFocused();
  await field(page, 'Name').fill('Harbour Road');
  await expect(button(page, 'Archive this site')).toHaveCount(0);

  if (!isPhone(page)) {
    // Another row waits until this one is saved or left.
    await row(page, 'Mill Road').click();
    await expect(page.getByText('Save or cancel your changes first.')).toBeVisible();
    await expect(field(page, 'Name')).toHaveValue('Harbour Road');
  }
  await button(page, 'Cancel').focus();
  await page.keyboard.press('Enter');
  await expect(row(page, 'Harbour Street')).toBeFocused();

  await page.keyboard.press('Enter');
  await field(page, 'Name').fill('Harbour Road');
  await field(page, 'Name').press('Enter');
  await expect(page.getByText('Harbour Road saved.')).toBeVisible();
  await expect(row(page, 'Harbour Road')).toBeFocused();

  // The question before archiving closes with Escape, and leaves everything as it was.
  await page.keyboard.press('Enter');
  await button(page, 'Archive this site').focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Archive Harbour Road?' });
  await expect(dialog.getByRole('button', { name: 'Keep it' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(button(page, 'Archive this site')).toBeFocused();
});

test('imports sites from a file, from the template to the list', async ({ server, phone }) => {
  const page = await phone.open('/sites');
  await signIn(page);
  await button(page, 'Import').click();
  await expect(heading(page, 'Import sites')).toBeFocused();
  for (const [name, type] of [['Excel template', 'xlsx'], ['CSV template', 'csv']] as const) {
    const download = page.waitForEvent('download');
    await button(page, name).click();
    expect((await download).suggestedFilename()).toBe(`Sites template.${type}`);
  }
  const choose = (name: string, rows: string[]) =>
    page.getByLabel('Choose the file with the sites').setInputFiles({ name, mimeType: 'text/csv', buffer: Buffer.from(rows.join('\r\n')) });
  const count = (name: string) => page.locator('dl > div').filter({ has: page.getByText(name, { exact: true }) }).locator('dd');

  await choose('Sites.csv', ['Place;Street', 'Old Dock;1 Dock Lane']);
  await expect(page.getByText('This file has no column with the heading Name. Use the headings of the template.')).toBeVisible();
  await choose('Sites.csv', ['%PDF-1.7', '%\u0000\u0001']);
  await expect(page.getByText('This is not an Excel or CSV file.')).toBeVisible();

  await choose('Sites.csv', ['Name;Code;Address;Department;Tags', 'Mill Road;MR;3 Mill Road;;', 'Old Dock;OD;1 Dock Lane;Kiosks;Seaside', 'Harbour Street;XX;;;', '=1+1;QQ;"Here, too";;', ';ZZ;;;']);
  await expect(heading(page, 'What this file does')).toBeFocused();
  await expect(count('New')).toHaveText('2');
  await expect(count('Changed')).toHaveText('1');
  await expect(count('To correct')).toHaveText('2');
  await expect(page.getByText('Also makes 1 department: Kiosks.')).toBeVisible();
  await expect(page.getByRole('region', { name: 'Changed' }).last()).toContainText('Address: 3 Mill Road, was 87 Mill Road');
  await expect(page.getByRole('region', { name: 'To correct' }).last()).toContainText('Name: Another site has this name.');
  await expectNoSidewaysScroll(page);

  const download = page.waitForEvent('download');
  await button(page, 'Download the rows to correct').click();
  const file = await download;
  expect(file.suggestedFilename()).toBe('Sites to correct.csv');
  const wrong = readFileSync(await file.path(), 'utf8');
  expect(wrong).toContain('Harbour Street');
  expect(wrong).toContain('Another site has this name.');
  expect(wrong).not.toContain('Old Dock');
  const stored = async () => (await (await page.request.get('/api/setup/sites')).json()) as SiteList;
  expect((await stored()).total).toBe(3);

  // Somebody changes a site before the person says yes. Nothing is saved, and it shows what it would do now.
  const mill = (await stored()).sites.find(({ code }) => code === 'MR')!;
  const { archived: _, usualAuditor: _a, lastDate: _d, lastScore: _s, lastResult: _r, id, ...details } = mill;
  expect((await page.request.put(`/api/setup/sites/${id}`, { data: { ...details, address: '3 Mill Road' }, headers: { Origin: server.url } })).status()).toBe(200);
  await button(page, 'Add 2 sites and change 1').click();
  await expect(page.getByText('Something changed since this file was checked, so nothing was saved this time. This is what it would do now.')).toBeVisible();
  await expect(count('Unchanged')).toHaveText('1');
  expect((await stored()).total).toBe(3);

  // The answer is lost once. Trying again adds nothing twice.
  const lost = server.next(/^POST .*\/import\?plan=/, 'no reply');
  await button(page, 'Add 2 sites').click();
  await lost;
  await server.stop();
  await server.start();
  await expect(page.getByText('The server cannot be reached. Check your connection and try again.')).toBeVisible();
  expect((await stored()).total).toBe(5);
  await button(page, 'Add 2 sites').click();
  await expect(page.getByText('Something changed since this file was checked, so nothing was saved this time. This is what it would do now.')).toBeVisible();
  expect((await stored()).total).toBe(5);
  await button(page, 'Cancel').click();
  await expect(button(page, 'Import')).toBeFocused();
  // What that file added stands in the list, also when the person hears of it by looking.
  await expect(page.getByText('5 sites', { exact: true })).toBeVisible();
  await expect(row(page, 'Old Dock')).toBeVisible();

  await button(page, 'Import').click();
  await choose('More sites.csv', ['Name,Code,Postcode', 'Hill Top,HT,AB3 4GH']);
  await button(page, 'Add 1 site').click();
  await expect(page.getByText('1 site added.', { exact: true })).toBeVisible();
  await expect(page.getByText('6 sites', { exact: true })).toBeVisible();
  await expect(row(page, 'Hill Top')).toBeVisible();
  await open(page, 'Old Dock');
  await expect(page.getByLabel('Department').locator('option:checked')).toHaveText('Kiosks');
  await page.goto('/sites/departments');
  await expect(page.getByRole('row', { name: /^Kiosks/ })).toContainText('1');
});

test('shows the last score and a long code at any width', async ({ server, phone }) => {
  const page = await phone.open('/');
  await signIn(page);
  await finishAudit(page);
  await expect.poll(() => server.taken(/^PUT .*\/finish$/)).toBe(1);
  const id = (n: number) => `01980000-0000-7000-8000-0000000002${n}0`;
  await page.request.put(`/api/setup/tags/${id(1)}`, { data: { name: 'Region', description: '', shownOn: 'sites', active: true, tags: [{ id: id(2), name: 'North', archived: false }] }, headers: { Origin: server.url } });

  await page.goto('/sites');
  await open(page, 'Harbour Street');
  // Twenty letters and no place to break them.
  await field(page, 'Code').fill('WAREHOUSEMANCHESTER1X');
  await expect(field(page, 'Code')).toHaveValue('WAREHOUSEMANCHESTER1');
  await button(page, 'Change tags and fixer').click();
  await button(page, 'North').click();
  await save(page, 'Harbour Street saved.');
  const table = page.getByRole('table', { name: 'Sites' });
  await expect(table.getByRole('columnheader')).toHaveText(isPhone(page) ? ['Site', 'Last score'] : ['Site', 'Tags', 'Usual auditor', 'Last score']);
  const site = page.getByRole('row', { name: /^Harbour Street/ });
  await expect(site).toContainText('WAREHOUSEMANCHESTER1');
  await expect(site).toContainText('100%');
  await expect(site.getByText('North', { exact: true })).toHaveCount(1);
  await expect(site.getByText(isPhone(page) ? /^Usual auditor: Amara / : /^Amara /)).toHaveCount(1);
  await expect(page.getByRole('row', { name: /^Mill Road/ }).getByText('Usual auditor')).toHaveCount(0);
  const scrolls = (name: string) => page.getByRole('region', { name, exact: true }).last().evaluate((box) => box.scrollWidth > box.clientWidth);
  expect(await scrolls('Sites')).toBe(false);
  await expectNoSidewaysScroll(page);

  await button(page, 'Import').click();
  await page.getByLabel('Choose the file with the sites').setInputFiles({ name: 'Sites.csv', mimeType: 'text/csv', buffer: Buffer.from('Name;Code;Address\r\nHarbour Street;WAREHOUSEMANCHESTER1;1 Quay\r\nPier;WAREHOUSEMANCHESTER2;\r\n;WAREHOUSEMANCHESTER3;') });
  await expect(heading(page, 'What this file does')).toBeFocused();
  for (const kind of ['To correct', 'Changed', 'New']) expect(await scrolls(kind)).toBe(false);
  await expectNoSidewaysScroll(page);

  await page.goto('/start');
  await expect(page.getByRole('group', { name: 'Site' }).getByRole('button', { name: /^Harbour Street WAREHOUSEMANCHESTER1, / })).toBeVisible();
  await expectNoSidewaysScroll(page);
});

test('fills in the usual fixer of a new action with no signal, and leaves an archived site out', async ({ server, phone }) => {
  const page = await phone.open('/sites/fixers');
  await signIn(page);
  await button(page, 'Add fixer').click();
  await field(page, 'Full name').fill('Sam Repair');
  await field(page, 'Email').fill('sam@repairs.example');
  await page.getByLabel('Approval required').check();
  await save(page, 'Sam Repair saved.');
  await button(page, 'Add fixer').click();
  await page.getByLabel('Person').selectOption({ label: 'Tom Lindqvist' });
  await page.getByLabel('Default fixer').check();
  await save(page, 'Tom Lindqvist saved.');
  await page.goto('/sites');
  await open(page, 'Harbour Street');
  await button(page, 'Change tags and fixer').click();
  await page.getByLabel('Usual fixer').selectOption({ label: 'Sam Repair' });
  await save(page, 'Harbour Street saved.');
  await open(page, 'Station Kiosk');
  await button(page, 'Archive this site').click();
  await button(page, 'Archive site').click();
  await expect(page.getByText('Station Kiosk archived.')).toBeVisible();

  // The phone has heard of it before the signal is gone.
  const offered = (name: string) => page.getByRole('group', { name: 'Site' }).getByRole('button', { name: new RegExp(`^${name}`) });
  await page.goto('/start');
  await expect(offered('Harbour Street')).toBeVisible();
  await expect(offered('Station Kiosk')).toHaveCount(0);
  await page.goto('/');
  await installed(page);
  await page.reload();
  await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
  await server.stop();
  await page.getByRole('link', { name: 'Start audit' }).click();
  await expect(offered('Harbour Street')).toBeVisible();
  await expect(offered('Station Kiosk')).toHaveCount(0);
  await page.goto('/');

  const create = async (site: string) => {
    await startAudit(page, 'Opening checks', site);
    await answer(page, 1, 1, 'Fail');
    await page.getByRole('link', { name: 'Create action for question 1' }).click();
  };
  await create('Harbour Street');
  const id = idOf(page);
  await expect(page.getByLabel('Their email')).toHaveValue('sam@repairs.example');
  await expect(page.getByText('Sam Repair')).toBeVisible();
  await page.getByLabel('What needs doing').fill('Repair the lock.');
  await button(page, 'High').click();
  await page.getByLabel('Due date').fill(new Date(Date.now() + 3 * 86_400_000).toISOString().slice(0, 10));
  await button(page, 'Create action').click();
  await expect(question(page, 1)).toContainText('Repair the lock.');
  await page.goto('/');
  // The other site has no usual fixer, so it is the default one.
  await create('Mill Road');
  await expect(page.getByRole('button', { name: /^Tom Lindqvist/ })).toHaveAttribute('aria-pressed', 'true');

  await server.start();
  const arrived = async () => {
    const answer = await page.request.get(`/api/audits/${id}`).catch(() => null);
    return answer?.ok() ? ((await answer.json()) as AuditReport).actions.map(({ fixerEmail }) => fixerEmail) : [];
  };
  await page.goto('/');
  await expect.poll(arrived).toEqual(['sam@repairs.example']);
  // It is an open action of theirs once the audit is finished.
  const { fixers } = (await (await page.request.get('/api/setup')).json()) as SetUp;
  expect(fixers.find(({ shownName }) => shownName === 'Sam Repair')!.openActions).toBe(0);
});

test('puts the name, logo and colour in the app, the report and the PDF, and leaves finished reports alone', async ({ server, phone }) => {
  const page = await phone.open('/');
  await signIn(page);
  await finishAudit(page);
  // A report has the look that the company has when the finish gets to the server.
  await expect.poll(() => server.taken(/^PUT .*\/finish$/)).toBe(1);
  const old = page.url();
  const mark = page.getByRole('main').locator('img').first();

  await page.goto('/branding');
  await expect(button(page, 'Save branding')).toBeDisabled();
  await field(page, 'Company name').fill('Northside Foods');
  const file = page.getByLabel('Choose a logo');
  await file.setInputFiles({ name: 'large.png', mimeType: 'image/png', buffer: Buffer.alloc(151 * 1024) });
  await expect(page.getByText('This file is too large. Choose one of up to 150 KB.')).toBeVisible();
  await file.setInputFiles({ name: 'page.png', mimeType: 'image/png', buffer: Buffer.from('<html><script>alert(1)</script></html>') });
  await expect(page.getByText('This is not a PNG or JPG that can be opened. Choose another file.')).toBeVisible();
  await file.setInputFiles({ name: 'wide.png', mimeType: 'image/png', buffer: await logo(page, 'Northside', '#6B2737', 2001, 100) });
  await button(page, 'Save branding').click();
  await expect(page.getByText('This picture is too large. Choose one of up to 2000 pixels on each side.')).toBeVisible();
  await file.setInputFiles({ name: 'Northside.png', mimeType: 'image/png', buffer: await logo(page, 'Northside', '#6B2737') });
  await field(page, 'Brand colour').fill('#zzz');
  await button(page, 'Save branding').click();
  await expect(field(page, 'Brand colour')).toBeFocused();
  await field(page, 'Brand colour').fill('#6b2737');
  await expectNoSidewaysScroll(page);
  await button(page, 'Save branding').click();
  await expect(page.getByText('Saved. Reports that are finished from now on look like this. Finished ones stay as they are.')).toBeVisible();
  await page.reload();
  await expect(field(page, 'Company name')).toHaveValue('Northside Foods');
  await expect(field(page, 'Brand colour')).toHaveValue('#6b2737');

  const colour = () => page.getByRole('link', { name: 'Start audit' }).evaluate((link) => getComputedStyle(link).backgroundColor);
  await page.goto('/');
  await expect(page.getByText('Northside Foods').first()).toBeVisible();
  await expect.poll(colour).toBe('rgb(107, 39, 55)');
  await finishAudit(page);
  await expect(page.getByText('Northside Foods')).toBeVisible();
  await expect.poll(() => mark.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
  const pictures = (pdf: Buffer) => pdf.toString('latin1').match(/\/Subtype\s*\/Image/g)?.length ?? 0;
  const branded = (await sharePdf(page)).data;
  expect(pdfText(branded).join(' ')).toContain('Northside Foods');

  // The one from before has the name it was finished with, and no logo.
  await page.goto(old);
  await expect(page.getByRole('heading', { name: 'Opening checks' })).toBeVisible();
  await expect(page.getByText('Northside', { exact: true })).toBeVisible();
  await expect(page.getByText('Northside Foods')).toHaveCount(0);
  const plain = (await sharePdf(page)).data;
  expect(pdfText(plain).join(' ')).not.toContain('Northside Foods');
  expect(pictures(branded)).toBeGreaterThan(pictures(plain));

  await page.goto('/branding');
  await button(page, 'Remove logo').click();
  await button(page, 'Save branding').click();
  await expect(page.getByText('Finished ones stay as they are.')).toBeVisible();
});

test('shows an auditor none of it', async ({ server, phone }) => {
  server.addPerson('ben@northside.example');
  const page = await phone.open('/');
  await signIn(page, 'ben@northside.example');
  for (const path of ['/get-started', '/sites', '/sites/departments', '/sites/fixers', '/sites/tags', '/branding', '/report-design', '/checklists/01980000-0000-7000-8000-000000000009']) {
    await page.goto(path);
    await expect(page.getByText('You have no access to this page')).toBeVisible();
    await expect(page.getByRole('main').getByRole('button')).toHaveCount(0);
  }
  await expectNoSidewaysScroll(page);
  expect((await page.request.get('/api/setup')).status()).toBe(403);

  // A site that is not in the list yet can still be added on the spot.
  await page.goto('/start');
  await page.getByRole('button', { name: 'Opening checks' }).click();
  await button(page, 'Add a site').click();
  for (const [name, value] of [['Site name', 'Corner Cafe'], ['Short code', 'CC'], ['Address', '4 Corner Lane']] as const) await field(page, name).fill(value);
  await button(page, 'Save site').click();
  await button(page, 'Start audit').click();
  await expect(question(page, 1)).toBeVisible();
  await expect.poll(() => server.taken(/^PUT \/api\/sites\//)).toBe(1);
});
