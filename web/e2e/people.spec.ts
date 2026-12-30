import type { Page } from '@playwright/test';
import { expect, expectNoSidewaysScroll, signIn } from './app';
import { test } from './phone';

// People, roles and access rules, each time with a server and a browser of its own.

const given = 'nine wet stones by the quay';

const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const choose = (page: Page, name: string, option: string) => page.getByRole('combobox', { name, exact: true }).selectOption({ label: option });
const row = (page: Page, name: string) => page.getByRole('rowheader', { name: new RegExp(`^${name}`) }).getByRole('button');
const check = (page: Page, name: string | RegExp) => page.getByRole('checkbox', { name });

async function save(page: Page, note: string) {
  await button(page, 'Save').click();
  await expect(page.getByText(note, { exact: true })).toBeVisible();
}

test('adds a person with a role and a site, and says what they can do', async ({ phone }) => {
  const page = await phone.open('/people');
  await signIn(page);
  await expect(row(page, 'Tom Lindqvist')).toBeVisible();
  await expectNoSidewaysScroll(page);

  await button(page, 'Add person').click();
  const sentence = page.getByText('Choose a role to see here what this person can do.');
  await expect(sentence).toBeVisible();
  // Nothing filled in is said at each field, and the first of them is where the person goes on.
  await button(page, 'Save').click();
  await expect(page.getByText('Type a first name.')).toBeVisible();
  await expect(field(page, 'First name')).toBeFocused();
  await field(page, 'First name').fill('Nora');
  await field(page, 'Last name').fill('Marsh');
  await field(page, 'Email').fill('tom@northside.example');
  await choose(page, 'Role', 'Auditor');
  await expect(page.getByText('Nora Marsh does audits, deletes their own audits and sees reports, at all sites with all checklists.')).toBeVisible();
  await button(page, 'Save').click();
  await expect(page.getByText('Somebody signs in with this email already.', { exact: false })).toBeVisible();
  await field(page, 'Email').fill('nora@northside.example');

  await check(page, /^Send welcome email/).uncheck();
  await button(page, 'Save').click();
  await expect(field(page, 'Password')).toBeFocused();
  await field(page, 'Password').fill('nora marsh 12');
  await button(page, 'Save').click();
  await expect(page.getByText(/^This password is mostly a name/)).toBeVisible();
  await field(page, 'Password').fill(given);

  await button(page, 'Change sites and checklists').click();
  await page.getByRole('group', { name: 'Sites', exact: true }).getByRole('button', { name: 'Station Kiosk' }).click();
  await button(page, 'Change actions and audits').click();
  await check(page, /^Also add as a fixer/).check();
  await check(page, 'Cannot delete audits').check();
  await expect(page.getByText('Nora Marsh does audits and sees reports, at Station Kiosk with all checklists.')).toBeVisible();
  await expectNoSidewaysScroll(page);
  await save(page, 'Nora Marsh saved.');
  await expect(button(page, 'Add person')).toBeFocused();

  // Everything is still there, and nothing was changed by looking.
  await row(page, 'Nora Marsh').click();
  await expect(page.getByText('Only 1 site', { exact: true })).toBeVisible();
  await expect(page.getByText('Is a fixer and cannot delete audits', { exact: true })).toBeVisible();
  await button(page, 'Disable this person').click();
  const dialog = page.getByRole('dialog', { name: 'Disable Nora Marsh?' });
  await expect(dialog.getByText('Nothing is open for them.')).toBeVisible();
  await dialog.getByRole('button', { name: 'Disable Nora' }).click();
  await expect(page.getByText('Nora Marsh is disabled.', { exact: true })).toBeVisible();
  await expect(row(page, 'Nora Marsh')).toHaveCount(0);

  await page.getByRole('combobox', { name: 'Which people' }).selectOption('disabled');
  await row(page, 'Nora Marsh').click();
  await button(page, 'Enable again').click();
  await expect(page.getByText('Nora Marsh can sign in again.', { exact: true })).toBeVisible();
  await expect(page.getByText('Nobody is disabled.')).toBeVisible();

  await page.getByRole('combobox', { name: 'Which people' }).selectOption('active');
  await page.getByRole('searchbox', { name: 'Search name, email or job' }).fill('fire warden');
  await expect(row(page, 'Nora Marsh')).toHaveCount(0);
  await expect(row(page, 'Tom Lindqvist')).toBeVisible();
  await page.getByRole('searchbox', { name: 'Search name, email or job' }).fill('nobody like that');
  await expect(page.getByText('Nobody matches.')).toBeVisible();
});

test('shows the people that were asked for last, also when an earlier answer comes after theirs', async ({ phone, server }) => {
  const page = await phone.open('/people');
  await signIn(page);
  await row(page, 'Tom Lindqvist').click();
  await button(page, 'Disable this person').click();
  let release = () => {};
  const heard = () => page.evaluate(() => performance.getEntriesByType('resource').filter(({ name }) => /people\?.*disabled=false/.test(name)).length);
  const before = await heard();
  // The list is asked for again after the change, and that answer is slow.
  const answered = server.next(/^GET \/api\/people\?.*disabled=false/, { held: new Promise<void>((come) => (release = come)) });
  await page.getByRole('dialog').getByRole('button', { name: 'Disable Tom' }).click();
  await answered;
  await page.getByRole('combobox', { name: 'Which people' }).selectOption('disabled');
  await expect(row(page, 'Tom Lindqvist')).toBeVisible();
  await expect(row(page, 'Amara Osei')).toHaveCount(0);

  release();
  await expect.poll(heard).toBeGreaterThan(before);
  await page.evaluate(() => new Promise((shown) => requestAnimationFrame(() => requestAnimationFrame(shown))));
  await expect(row(page, 'Amara Osei')).toHaveCount(0);
  await expect(row(page, 'Tom Lindqvist')).toBeVisible();
});

test('changes a role and a rule, and says before how many people it touches', async ({ phone }) => {
  const page = await phone.open('/people/access-rules');
  await signIn(page);
  await button(page, 'Add access rule').click();
  await field(page, 'Name').fill('Only Mill Road');
  await page.getByRole('group', { name: 'Sites', exact: true }).getByRole('button', { name: 'Mill Road' }).click();
  await save(page, 'Only Mill Road saved.');
  await expect(page.getByRole('row', { name: /^Only Mill Road/ })).toContainText('At Mill Road with all checklists');

  await page.getByRole('link', { name: 'Roles', exact: true }).click();
  await row(page, 'Auditor').click();
  await button(page, 'Archive this role').click();
  await page.getByRole('dialog').getByRole('button', { name: 'Archive role' }).click();
  await expect(page.getByText('This role cannot be archived while somebody has it: Joel Marsh, Priya Nair, Tom Lindqvist. Give them another role first.')).toBeVisible();

  await check(page, /^Only Mill Road/).check();
  await button(page, 'Save').click();
  const dialog = page.getByRole('dialog', { name: 'Change what 3 people may do?' });
  await expect(dialog).toContainText('at Mill Road with all checklists.');
  await expectNoSidewaysScroll(page);
  await dialog.getByRole('button', { name: 'Go back' }).click();
  await expect(page.getByText('Auditor saved.', { exact: true })).toHaveCount(0);
  await button(page, 'Save').click();
  await dialog.getByRole('button', { name: 'Save it' }).click();
  await expect(page.getByText('Auditor saved.', { exact: true })).toBeVisible();

  // The rule has people now too. Its new name alone changes nothing for them.
  await page.getByRole('link', { name: 'Access rules', exact: true }).click();
  await row(page, 'Only Mill Road').click();
  await field(page, 'Name').fill('Mill Road');
  await save(page, 'Mill Road saved.');
  await row(page, 'Mill Road').click();
  await page.getByRole('group', { name: 'Sites', exact: true }).getByRole('button', { name: 'Harbour Street' }).click();
  await button(page, 'Save').click();
  await expect(page.getByRole('dialog', { name: 'Change what 3 people may do?' })).toContainText('Now: At Harbour Street and Mill Road with all checklists.');
  await page.getByRole('dialog').getByRole('button', { name: 'Save it' }).click();

  await page.getByRole('link', { name: 'People', exact: true }).last().click();
  await expect(page.getByRole('row', { name: /^Tom Lindqvist/ })).toContainText('Harbour Street and Mill Road');

  // A new role starts with what its type usually has.
  await page.getByRole('link', { name: 'Roles', exact: true }).click();
  await button(page, 'Add role').click();
  await field(page, 'Name').fill('Area manager');
  await choose(page, 'Type', 'Admin');
  await expect(page.getByText(/^Somebody with this role .*manages people/)).toBeVisible();
  await save(page, 'Area manager saved.');
});

test('outside contacts are the fixers without a login', async ({ phone }) => {
  const page = await phone.open('/people/contacts');
  await signIn(page);
  await button(page, 'Add contact').click();
  await expect(page.getByRole('combobox', { name: 'Person' })).toHaveCount(0);
  await field(page, 'Full name').fill('Coldline Repairs');
  await field(page, 'Email').fill('repairs@coldline.example');
  await save(page, 'Coldline Repairs saved.');
  await expectNoSidewaysScroll(page);
  await page.goto('/sites/fixers');
  await row(page, 'Coldline Repairs').click();
  await expect(page.getByRole('combobox', { name: 'Person' })).toHaveValue('');
});
