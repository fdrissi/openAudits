import type { Page } from '@playwright/test';
import { expect, expectNoSidewaysScroll, isPhone, question, sign, signIn, startAudit } from './app';
import { newId } from '../src/ids';
import { put } from './given';
import { byKeyboard, names } from './looking';
import { test } from './phone';
import { addPhotos, fridge } from './pictures';
import { fillForm, pick, section } from './schedules';

// The forms with every field filled in, saved, and opened again to read back what was kept. Each has a server and a
// browser of its own, on a Monday morning.
test.use({ now: new Date('2027-01-18T09:00:00Z') });

const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const box = (page: Page, name: RegExp) => page.getByRole('checkbox', { name });
const choice = (page: Page, name: string) => page.getByRole('combobox', { name, exact: true });
const row = (page: Page, name: string) => page.getByRole('rowheader', { name: new RegExp(`^${name}`) }).getByRole('button');

async function save(page: Page, note: string) {
  await button(page, 'Save').click();
  await expect(page.getByText(note, { exact: true })).toBeVisible();
}

test('a person keeps every field, and is found in a schedule by their tag', async ({ phone }) => {
  const page = await phone.open('/sites/tags');
  await signIn(page);
  await button(page, 'Add category').click();
  await field(page, 'Name').fill('Training');
  await page.getByLabel('Show on').selectOption('people');
  for (const [i, tag] of ['First aid', 'Fire safety'].entries()) {
    await button(page, 'Add a tag').click();
    await field(page, `Tag ${i + 1}`).fill(tag);
  }
  await save(page, 'Training saved.');

  await page.goto('/people');
  await button(page, 'Add person').click();
  await field(page, 'First name').fill('Nora');
  await field(page, 'Last name').fill('Marsh');
  await field(page, 'Email').fill('nora@northside.example');
  await field(page, 'Job title').fill('Shift lead');
  await field(page, 'Short name').fill('NM');
  await choice(page, 'Role').selectOption({ label: 'Auditor' });
  const zones = page.getByRole('group', { name: 'Time zone', exact: true });
  await zones.getByRole('searchbox', { name: 'Search a city or region' }).fill('paris');
  await zones.getByRole('button', { name: /^Europe\/Paris/ }).click();
  await button(page, 'Change tags').click();
  await pick(page, 'Training', 'First aid').click();
  await button(page, 'Change what they can use').click();
  await box(page, /^Results/).uncheck();
  await box(page, /^Set up/).check();
  await button(page, 'Change actions and audits').click();
  await box(page, /^Cannot delete audits/).check();
  await box(page, /^Audits need approval/).check();
  await expectNoSidewaysScroll(page);
  await save(page, 'Nora Marsh saved. The welcome email is on its way.');

  await page.reload();
  await row(page, 'Nora Marsh').click();
  await expect(field(page, 'Job title')).toHaveValue('Shift lead');
  await expect(field(page, 'Short name')).toHaveValue('NM');
  await expect(choice(page, 'Role').locator('option:checked')).toHaveText('Auditor');
  await expect(zones.getByRole('button', { name: /^Europe\/Paris/ })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByText('1 tag', { exact: true })).toBeVisible();
  await expect(page.getByText('App and Set up', { exact: true })).toBeVisible();
  await expect(page.getByText('Cannot delete audits and needs approval', { exact: true })).toBeVisible();
  await button(page, 'Change tags').click();
  await expect(pick(page, 'Training', 'First aid')).toHaveAttribute('aria-pressed', 'true');
  await expect(pick(page, 'Training', 'Fire safety')).toHaveAttribute('aria-pressed', 'false');

  await page.goto('/schedule/new');
  await page.getByRole('searchbox', { name: 'Search people' }).fill('first aid');
  await expect(pick(page, 'People', 'Nora Marsh')).toBeVisible();
  await expect(pick(page, 'People', 'Tom Lindqvist')).toHaveCount(0);
});

test('a role keeps its rules, and a rule of each type what it covers', async ({ phone }) => {
  const page = await phone.open('/people/access-rules');
  await signIn(page);
  await button(page, 'Add access rule').click();
  await field(page, 'Name').fill('Food at the harbour');
  await pick(page, 'Sites', 'Harbour Street').click();
  await pick(page, 'Checklists', 'Food safety').click();
  await save(page, 'Food at the harbour saved.');
  await button(page, 'Add access rule').click();
  await field(page, 'Name').fill('App and results');
  await choice(page, 'Type').selectOption({ label: 'App, set up and results' });
  await box(page, /^App/).check();
  await box(page, /^Results/).check();
  await save(page, 'App and results saved.');
  await button(page, 'Add access rule').click();
  await field(page, 'Name').fill('Approves fixes');
  await choice(page, 'Type').selectOption({ label: 'Group of permissions' });
  await box(page, /^Approve fixes/).check();
  await expectNoSidewaysScroll(page);
  await save(page, 'Approves fixes saved.');

  await page.goto('/people/roles');
  await button(page, 'Add role').click();
  await field(page, 'Name').fill('Harbour lead');
  await choice(page, 'Type').selectOption({ label: 'Auditor' });
  await field(page, 'Description').fill('Looks after the harbour');
  const rules = page.getByRole('group', { name: 'Access rules in this role' });
  for (const one of await rules.getByRole('checkbox', { checked: true }).all().then((all) => all.reverse())) await one.uncheck();
  for (const name of [/^Food at the harbour/, /^App and results/, /^Approves fixes/]) await rules.getByRole('checkbox', { name }).check();
  await save(page, 'Harbour lead saved.');

  await page.reload();
  await row(page, 'Harbour lead').click();
  await expect(field(page, 'Description')).toHaveValue('Looks after the harbour');
  await expect(choice(page, 'Type').locator('option:checked')).toHaveText('Auditor');
  await expect(rules.getByRole('checkbox', { checked: true })).toHaveCount(3);
  await page.goto('/people/access-rules');
  await row(page, 'App and results').click();
  await expect(box(page, /^App/)).toBeChecked();
  await expect(box(page, /^Set up/)).not.toBeChecked();
  await expect(box(page, /^Results/)).toBeChecked();
  await button(page, 'Cancel').click();
  await row(page, 'Approves fixes').click();
  await expect(box(page, /^Approve fixes/)).toBeChecked();
  await expect(page.getByRole('checkbox', { checked: true })).toHaveCount(1);
});

test('a schedule keeps every field', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await fillForm(page, { title: 'Quarterly deep clean', sites: ['Harbour Street', 'Mill Road'], people: ['Amara Osei', 'Tom Lindqvist'], often: 'Quarterly' });
  await page.getByLabel('Category').fill('Deep clean');
  await page.getByLabel('Description').fill('Move the ovens first.');
  await page.getByLabel('Start date').fill('2027-02-01');
  await page.getByLabel('Which day').selectOption({ label: 'A weekday of the month' });
  await page.getByLabel('Week', { exact: true }).selectOption({ label: '2nd' });
  await page.getByLabel('Weekday', { exact: true }).selectOption({ label: 'Wednesday' });
  await page.getByLabel('Ends').selectOption({ label: 'After a number of times' });
  await page.getByLabel('Number of times').fill('4');
  await page.getByLabel('Start time').fill('08:00');
  await page.getByLabel('Finish by').fill('16:30');
  await box(page, /^Email before it is due/).check();
  await page.getByLabel('How long').fill('3');
  await page.getByLabel('Hours or days').selectOption({ label: 'days before' });
  await box(page, /^Notify someone else/).check();
  await page.getByLabel('Their email').fill('office@northside.example');
  await box(page, /^Lock after the due date/).check();
  await box(page, /^Allow reassign or swap/).check();
  await box(page, /^Allow early start/).check();
  await page.getByLabel('Days', { exact: true }).fill('1');
  await page.getByLabel('Hours', { exact: true }).fill('2');
  await expect(section(page, 'Summary')).toContainText('Wed 10 February');
  await expect(section(page, 'Summary')).not.toContainText('put right');
  await expectNoSidewaysScroll(page);
  const words = await section(page, 'Summary').innerText();
  await button(page, 'Create schedule').click();
  await expect(page.getByText('Quarterly deep clean is planned.')).toBeVisible();

  await page.getByRole('table', { name: 'Schedules' }).getByRole('link', { name: 'Quarterly deep clean' }).click();
  await expect(page.getByLabel('Category')).toHaveValue('Deep clean');
  await expect(page.getByLabel('Description')).toHaveValue('Move the ovens first.');
  await expect(page.getByLabel('Checklist').locator('option:checked')).toHaveText('Food safety');
  for (const site of ['Harbour Street', 'Mill Road']) await expect(pick(page, 'Sites', site)).toHaveAttribute('aria-pressed', 'true');
  for (const person of ['Amara Osei', 'Tom Lindqvist']) await expect(pick(page, 'People', person)).toHaveAttribute('aria-pressed', 'true');
  await expect(pick(page, 'How often', 'Quarterly')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByLabel('Start date')).toHaveValue('2027-02-01');
  await expect(page.getByLabel('Which day').locator('option:checked')).toHaveText('A weekday of the month');
  await expect(page.getByLabel('Week', { exact: true }).locator('option:checked')).toHaveText('2nd');
  await expect(page.getByLabel('Weekday', { exact: true }).locator('option:checked')).toHaveText('Wednesday');
  await expect(page.getByLabel('Number of times')).toHaveValue('4');
  await expect(page.getByLabel('Start time')).toHaveValue('08:00');
  await expect(page.getByLabel('Finish by')).toHaveValue('16:30');
  await expect(page.getByLabel('How long')).toHaveValue('3');
  await expect(page.getByLabel('Hours or days').locator('option:checked')).toHaveText('days before');
  await expect(page.getByLabel('Their email')).toHaveValue('office@northside.example');
  await expect(box(page, /^Lock after the due date/)).toBeChecked();
  await expect(box(page, /^Allow reassign or swap/)).toBeChecked();
  await expect(page.getByLabel('Days', { exact: true })).toHaveValue('1');
  await expect(page.getByLabel('Hours', { exact: true })).toHaveValue('2');
  // The same days and the same settings in words, too.
  const doneBy = (text: string) => text.slice(text.indexOf('Done by')).split('\n').slice(0, 3);
  expect(doneBy(await section(page, 'Summary').innerText())).toEqual(doneBy(words));
});

test('a priority, an extra field of each type and a rule for fixes keep their department', async ({ phone, server }) => {
  server.makeAdmin('tom@northside.example');
  const page = await phone.open();
  await signIn(page);
  await put(page, `/api/setup/departments/${newId()}`, { name: 'Cafes', shortName: '', usualStart: '', usualFinish: '', extraTimeBy: 'admin', logoId: '', fixerIds: [] });
  await page.goto('/rules');
  await button(page, 'Add priority').click();
  await choice(page, 'Checklist').selectOption({ label: 'Food safety' });
  await field(page, 'Priority').fill('Before opening');
  await choice(page, 'Department').selectOption({ label: 'Cafes' });
  await page.getByLabel('Due in days').fill('2');
  await button(page, 'Blue').click();
  await save(page, 'Before opening saved.');
  await page.reload();
  await row(page, 'Before opening').click();
  await expect(choice(page, 'Checklist').locator('option:checked')).toHaveText('Food safety');
  await expect(choice(page, 'Department').locator('option:checked')).toHaveText('Cafes');
  await expect(page.getByLabel('Due in days')).toHaveValue('2');
  await expect(button(page, 'Blue')).toHaveAttribute('aria-pressed', 'true');

  await page.goto('/rules/fields');
  for (const [label, type] of [['Shift lead', 'Text'], ['Covers', 'Number'], ['Contact', 'Email'], ['Shift', 'List']] as const) {
    await button(page, 'Add extra field').click();
    await choice(page, 'Checklist').selectOption({ label: 'Food safety' });
    await field(page, 'Field name').fill(label.toLowerCase());
    await field(page, 'Label').fill(label);
    await choice(page, 'Type').selectOption({ label: type });
    if (type === 'List') await field(page, 'Choices').fill('Early, Late');
    await choice(page, 'Department').selectOption({ label: 'Cafes' });
    await save(page, `${label} saved.`);
    await page.reload();
    await page.getByRole('table', { name: 'Extra fields' }).getByRole('button', { name: new RegExp(`^${label}(?! lead)`) }).click();
    await expect(field(page, 'Label')).toHaveValue(label);
    await expect(choice(page, 'Type').locator('option:checked')).toHaveText(type);
    await expect(choice(page, 'Department').locator('option:checked')).toHaveText('Cafes');
    await button(page, 'Cancel').click();
  }

  await page.goto('/rules/fixes');
  await button(page, 'Add approval rule').click();
  await pick(page, 'Departments', 'Cafes').click();
  await pick(page, 'Checklists', 'Food safety').click();
  await choice(page, 'Approver').selectOption({ label: 'Tom Lindqvist' });
  await button(page, 'Save').click();
  await expect(page.getByText(/^The rule for Food safety at .* is saved\.$/)).toBeVisible();
  await page.reload();
  await page.getByRole('rowheader', { name: /^Food safety/ }).getByRole('button').click();
  await expect(pick(page, 'Departments', 'Cafes')).toHaveAttribute('aria-pressed', 'true');
  await expect(pick(page, 'Checklists', 'Food safety')).toHaveAttribute('aria-pressed', 'true');
  await expect(choice(page, 'Approver').locator('option:checked')).toHaveText('Tom Lindqvist');
});

test('every type of answer is made in the builder, answered and read in the report', async ({ phone }) => {
  test.setTimeout(60_000);
  const page = await phone.open('/checklists');
  await signIn(page);
  await button(page, 'New checklist').click();
  await button(page, 'Blank').click();
  await field(page, 'Name').fill('All sorts');
  await button(page, 'Create draft').click();
  await button(page, 'Add section').click();
  await field(page, 'Section name').fill('Everything');
  const types = ['Buttons', 'List', 'Radio buttons', 'Checkbox', 'Text', 'Number', 'Temperature', 'Date', 'Date and time', 'Photo', 'Signature'];
  for (const [i, type] of types.entries()) {
    if (isPhone(page) && i > 0) await button(page, 'Back to the questions').click();
    await button(page, 'Add question to Everything').click();
    await field(page, 'Question').fill(`Kind ${i + 1}, ${type.toLowerCase()}`);
    if (i === 0) await expect(choice(page, 'Answer type').locator('option')).toHaveText(types);
    await choice(page, 'Answer type').selectOption({ label: type });
    if (type === 'List') {
      const sets = ['Pass, Fail, N/A', 'Yes, No, N/A', 'Yes, No', 'Compliant, Low, Medium, High', '1 to 5', '5 to 10'];
      for (const set of sets) await choice(page, 'Answers').selectOption({ label: set });
      // The last one is the one that stays.
      await expect(page.getByRole('group', { name: 'Answer to set up' }).getByRole('button')).toHaveText([/^5/, /^6/, /^7/, /^8/, /^9/, /^10/, 'Add answer']);
    }
  }
  await button(page, 'Publish changes').click();
  await expect(page.getByText('Published as version 1. Phones update by themselves.')).toBeVisible();

  // A report that goes out without its PDF says so before it is sent.
  await page.goto('/report-design?part=email');
  await button(page, 'All sorts').click();
  await box(page, /^Attach the PDF/).uncheck();
  await button(page, 'Save changes').click();
  await expect(page.getByText(/^Saved for All sorts\./)).toBeVisible();
  await page.reload();
  await button(page, 'All sorts').click();
  await expect(box(page, /^Attach the PDF/)).not.toBeChecked();

  await page.goto('/');
  await startAudit(page, 'All sorts');
  await question(page, 1).getByRole('button', { name: 'Pass', exact: true }).click();
  await question(page, 2).getByRole('combobox').selectOption({ label: '9' });
  for (const [n, role] of [[3, 'radio'], [4, 'checkbox']] as const) {
    await question(page, n).getByRole(role).first().click();
    await expect(question(page, n).getByRole(role).first()).toBeChecked();
  }
  await question(page, 5).getByRole('textbox').first().fill('All in order');
  await question(page, 6).getByRole('textbox').first().fill('12,5');
  await question(page, 7).getByRole('textbox').first().fill('-3');
  await question(page, 8).locator('input[type=date]').fill('2027-01-15');
  await question(page, 9).locator('input[type=datetime-local]').fill('2027-01-16T08:15');
  await addPhotos(page, 10, { name: 'fridge.jpg', body: await fridge(page, '3.0 °C') });
  await sign(page);
  await expectNoSidewaysScroll(page);
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await expect(page.getByRole('heading', { name: 'Sign off', level: 1 })).toBeVisible();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await button(page, 'Mark as finished').click();
  await expect(page.getByText('Not attached. The email has a link to the report, for people who can sign in.')).toBeVisible();
  await page.getByRole('link', { name: 'To the report' }).click();
  const report = page.getByRole('main');
  for (const words of ['All in order', '12.5', '-3 °C', '15 January 2027', '16 January 2027', '08:15']) await expect(report).toContainText(words);
  await expect(page.getByRole('img', { name: /photo 1 of question 10$/i })).toBeVisible();
});

test('Enter in a search box of a form chooses the only match and never saves', async ({ phone }) => {
  const page = await phone.open('/people');
  await signIn(page);
  await row(page, 'Tom Lindqvist').click();
  const zones = page.getByRole('group', { name: 'Time zone', exact: true });
  const city = zones.getByRole('searchbox', { name: 'Search a city or region' });
  const on = (name: RegExp) => expect(zones.getByRole('button', { name })).toHaveAttribute('aria-pressed', 'true');
  // Nothing typed, several matches and none: nothing happens, and the form is still open with nothing to save.
  for (const words of ['', 'europe', 'atlantis']) {
    await city.fill(words);
    await city.press('Enter');
  }
  await city.fill('');
  await on(/^Europe\/London/);
  await city.fill('bangkok');
  await city.press('Enter');
  await on(/^Asia\/Bangkok/);
  await expect(city).toBeFocused();
  await expect(page.getByText('Tom Lindqvist saved.')).toHaveCount(0);
  await save(page, 'Tom Lindqvist saved.');
  await row(page, 'Tom Lindqvist').click();
  await on(/^Asia\/Bangkok/);

  await page.goto('/schedule/new');
  const places = page.getByRole('searchbox', { name: 'Search sites' });
  const sites = page.getByRole('group', { name: 'Sites', exact: true });
  const pressed = sites.getByRole('button', { pressed: true });
  await places.fill('r');
  expect(await sites.getByRole('button').count()).toBeGreaterThan(1);
  await places.press('Enter');
  await expect(pressed).toHaveCount(0);
  // Once more takes nothing away.
  await places.fill('mill');
  for (let i = 0; i < 2; i++) {
    await places.press('Enter');
    await expect(pressed).toHaveText(['Mill Road']);
  }
  await expect(page.getByText('Type a title.')).toHaveCount(0);
  await choice(page, 'Title').press('Enter');
  await expect(page.getByText('Type a title.')).toBeVisible();
});

test.describe('in the afternoon, when it is Tuesday in Auckland', () => {
  test.use({ now: new Date('2027-01-18T14:00:00Z') });

  test('finds a time zone in Settings by its city, and Today goes by it', async ({ phone, browserName }) => {
    const page = await phone.open('/');
    await signIn(page);
    await expect(page.getByText('Mon 18 January')).toBeVisible();
    await page.goto('/settings');
    const zones = page.getByRole('group', { name: 'Time zone', exact: true });
    const search = zones.getByRole('searchbox', { name: 'Search a city or region' });
    const auckland = zones.getByRole('button', { name: /^Pacific\/Auckland/ });
    await expect(zones.getByRole('button', { name: /^Europe\/London/ })).toHaveAttribute('aria-pressed', 'true');
    await search.fill('atlantis');
    await expect(zones.getByText('No time zone matches.')).toBeVisible();
    await search.fill('auckland');
    await expect(zones.getByRole('button', { name: /^\w+\// })).toHaveCount(1);
    await expect(auckland).toContainText('Now 03:0');
    await expect(auckland).toHaveAttribute('aria-pressed', 'false');
    await expectNoSidewaysScroll(page);
    // Only Chromium tells what a screen reader gets, and goes everywhere with the Tab key.
    if (browserName === 'chromium') expect([...(await names(page)), ...(await byKeyboard(page))]).toEqual([]);
    await search.press('Tab');
    await auckland.press('Enter');
    await expect(auckland).toHaveAttribute('aria-pressed', 'true');
    await button(page, 'Save changes').click();
    await expect(page.getByText(/^Changes saved on this /)).toBeVisible();

    await page.reload();
    await expect(auckland).toHaveAttribute('aria-pressed', 'true');
    await page.goto('/');
    await expect(page.getByText('Tue 19 January')).toBeVisible();
  });
});
