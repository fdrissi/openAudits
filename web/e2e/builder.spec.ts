import type { Page } from '@playwright/test';
import type { Bootstrap, Content } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, isPhone, question, signIn, startAudit } from './app';
import { addChecklist, ask, change, contentOf, draftOf, withRule } from './checklists';
import { kept, test, type Phone } from './phone';
import { fridge } from './pictures';

// Making and changing checklists, each time with a server and a browser of its own.

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const field = (page: Page, name: string) => page.getByRole('textbox', { name, exact: true });
const choice = (page: Page, name: string) => page.getByRole('combobox', { name, exact: true });
const box = (page: Page, name: string | RegExp) => page.getByRole('checkbox', { name });
const outline = (page: Page) => page.getByRole('region', { name: 'Questions', exact: true });
const settings = (page: Page) => page.getByRole('region', { name: 'Question settings' });
const row = (page: Page, number: number) => outline(page).getByRole('button', { name: new RegExp(`^${number}(?!\\d)`) });
const status = (page: Page, words: 'Saved' | 'Saving' | 'Not saved') => page.locator('header').getByText(new RegExp(`(^|\\. )${words}$`));
const questionsOf = (content: Content) => content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions));
const textsOf = (content: Content) => questionsOf(content).map(({ text }) => text);

async function toQuestions(page: Page) {
  if (isPhone(page)) await button(page, 'Back to the questions').click();
}

async function openChecklist(phone: Phone, content: Content, publish = true, name = 'Kitchen checks') {
  const page = await phone.open('/checklists');
  await signIn(page);
  await expect(page.getByRole('table', { name: 'Checklists' })).toBeVisible();
  const id = await addChecklist(page, name, content, publish);
  await page.goto(`/checklists/${id}`);
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible();
  await expect(status(page, 'Saved')).toBeVisible();
  return { page, id };
}

const three = () => contentOf(['Kitchen', ask('Is the sink clean?'), ask('Is the floor clean?')], ['Entrance', ask('Is the door clean?')]);

test('makes a checklist from nothing, with everything a question can have, and shows it again', async ({ phone }) => {
  const page = await phone.open('/checklists');
  await signIn(page);
  const checklists = async () => ((await (await page.request.get('/api/bootstrap')).json()) as Bootstrap).checklists.map(({ name }) => name);
  await button(page, 'New checklist').click();
  await button(page, 'Blank').click();
  await expect(field(page, 'Name')).toBeFocused();
  await field(page, 'Name').fill('Delivery checks');
  await button(page, 'Create draft').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Delivery checks' })).toBeVisible();
  await expect(page.getByText('No questions yet. Draft. Saved')).toBeVisible();

  await button(page, 'Add section').click();
  await expect(field(page, 'Section name')).toBeFocused();
  await page.keyboard.type('Goods in');
  await button(page, 'Add question to Goods in').click();
  await expect(field(page, 'Question')).toBeFocused();
  await page.keyboard.type('Is the seal whole?');
  await toQuestions(page);
  await button(page, 'Add group to Goods in').click();
  await expect(field(page, 'Group name')).toBeFocused();
  await page.keyboard.type('Paperwork');
  await row(page, 2).click();
  const set = async (name: string, value: string) => field(page, name).fill(value);
  await set('Question', 'Which paper came with it?');

  // The answers.
  await choice(page, 'Answer type').selectOption({ label: 'List' });
  await choice(page, 'Answers').selectOption({ label: 'Compliant, Low, Medium, High' });
  await button(page, /^High/).click();
  await set('Answer', 'None at all');
  await page.getByRole('textbox', { name: 'Score' }).fill('5');
  await choice(page, 'Colour').selectOption({ label: 'Blue' });
  for (const name of ['Fails the whole audit', 'Comment required', 'Photo required']) await box(page, new RegExp(`^${name}`)).check();
  await button(page, 'Add answer').click();
  await expect(field(page, 'Answer')).toBeFocused();
  await page.keyboard.type('Not needed');

  // The parts that are folded away.
  await button(page, /^Automatic action/).click();
  await box(page, /^Create an action/).check();
  await box(page, /^Action is required/).check();
  await choice(page, 'Default fixer').selectOption({ label: 'Amara Osei' });
  await set('Default text', 'Ask the driver for the paper');
  await button(page, /^Show only if/).click();
  await box(page, /^Depends on another answer/).check();
  await choice(page, 'Question to check').selectOption({ label: '1. Is the seal whole?' });
  await choice(page, 'Condition').selectOption({ label: 'is not' });
  await choice(page, 'Answer to match').selectOption({ label: 'N/A' });
  await button(page, /^Help and links/).click();
  await set('Help', 'Look for the number at the top');
  await page.getByLabel('Choose an example picture').setInputFiles({ name: 'Paper.jpg', mimeType: 'image/jpeg', buffer: await fridge(page, 'Paper', 800, 600) });
  await expect(page.getByRole('img', { name: 'Example picture' })).toBeVisible();
  await page.getByRole('textbox', { name: 'Web address' }).fill('javascript:alert(1)');
  await page.keyboard.press('Enter');
  await expect(page.getByText('Start with https:// and a site name.')).toBeVisible();
  await page.getByRole('textbox', { name: 'Web address' }).fill('https://papers.example/how');
  await page.keyboard.press('Enter');
  await button(page, /^Required, score and defaults/).click();
  await box(page, /^Required/).uncheck();
  await button(page, 'Raise weight').click();
  await choice(page, 'Default answer').selectOption({ label: 'Low' });
  await set('Default comment', 'As last time');
  await choice(page, 'Question colour').selectOption({ label: 'Amber' });
  await button(page, /^Group, tags and email/).click();
  await expect(choice(page, 'Group')).toHaveValue(/./);
  await button(page, 'New tag').click();
  await page.getByRole('textbox', { name: 'Code' }).fill('Paper');
  await page.getByRole('textbox', { name: 'Description', exact: true }).fill('Papers of a delivery');
  await page.keyboard.press('Enter');
  await expect(button(page, 'Paper Papers of a delivery')).toHaveAttribute('aria-pressed', 'true');
  await choice(page, 'Email when it fails').selectOption({ label: 'Amara Osei' });
  await expect(status(page, 'Saved')).toBeVisible();
  await expectNoSidewaysScroll(page);

  // A number with limits, which has no answers to choose from.
  await toQuestions(page);
  await button(page, 'Add question to Goods in').click();
  await set('Question', 'How warm is it?');
  await choice(page, 'Answer type').selectOption({ label: 'Temperature' });
  await set('Above', '-1.5');
  await box(page, /^Photo required/).check();
  await expect(status(page, 'Saved')).toBeVisible();
  const id = idOf(page);
  const { content } = await draftOf(page, id);
  expect(await checklists()).not.toContain('Delivery checks');

  await page.reload();
  await expect(status(page, 'Saved')).toBeVisible();
  await row(page, 2).click();
  await expect(field(page, 'Question')).toHaveValue('Which paper came with it?');
  await expect(choice(page, 'Answer type')).toHaveValue('list');
  await expect(choice(page, 'Answers')).toHaveValue('own');
  await button(page, /^None at all/).click();
  await expect(field(page, 'Answer')).toHaveValue('None at all');
  await expect(page.getByRole('textbox', { name: 'Score' })).toHaveValue('5');
  await expect(choice(page, 'Colour').locator('option:checked')).toHaveText('Blue');
  for (const name of ['Counts as failed', 'Fails the whole audit', 'Comment required', 'Photo required']) await expect(box(page, new RegExp(`^${name}`))).toBeChecked();
  await button(page, /^Automatic action/).click();
  await expect(box(page, /^Create an action/)).toBeChecked();
  await expect(button(page, 'None at all')).toHaveAttribute('aria-pressed', 'true');
  await expect(box(page, /^Action is required/)).toBeChecked();
  await expect(choice(page, 'Default fixer').locator('option:checked')).toHaveText('Amara Osei');
  await expect(field(page, 'Default text')).toHaveValue('Ask the driver for the paper');
  await button(page, /^Show only if/).click();
  await expect(choice(page, 'Question to check').locator('option:checked')).toHaveText('1. Is the seal whole?');
  await expect(choice(page, 'Condition')).toHaveValue('not');
  await expect(choice(page, 'Answer to match').locator('option:checked')).toHaveText('N/A');
  await button(page, /^Help and links/).click();
  await expect(field(page, 'Help')).toHaveValue('Look for the number at the top');
  await expect(page.getByRole('img', { name: 'Example picture' })).toHaveJSProperty('complete', true);
  await expect(page.getByText('https://papers.example/how')).toBeVisible();
  await button(page, /^Required, score and defaults/).click();
  await expect(box(page, /^Required/)).not.toBeChecked();
  await expect(box(page, /^Active/)).toBeChecked();
  await expect(settings(page).getByText('2', { exact: true })).toBeVisible();
  await expect(choice(page, 'Default answer').locator('option:checked')).toHaveText('Low');
  await expect(field(page, 'Default comment')).toHaveValue('As last time');
  await expect(choice(page, 'Question colour').locator('option:checked')).toHaveText('Amber');
  await button(page, /^Group, tags and email/).click();
  await expect(choice(page, 'Group').locator('option:checked')).toHaveText('Paperwork');
  await expect(button(page, 'Paper Papers of a delivery')).toHaveAttribute('aria-pressed', 'true');
  await expect(choice(page, 'Email when it fails').locator('option:checked')).toHaveText('Amara Osei');
  await toQuestions(page);
  await row(page, 3).click();
  await expect(field(page, 'Above')).toHaveValue('-1.5');
  await expect(field(page, 'Unit')).toHaveValue('°C');
  await expect(box(page, /^Photo required/)).toBeChecked();
  // Looking changes nothing.
  expect((await draftOf(page, id)).content).toEqual(content);

  await button(page, 'Publish changes').click();
  await expect(page.getByText('Published as version 1. Phones update by themselves.')).toBeVisible();
  await expect(button(page, 'Published')).toBeVisible();
  expect(await checklists()).toContain('Delivery checks');
  await button(page, 'Published').click();
  await expect(page.getByText('Phones already use this as version 1. Nothing has changed since.')).toBeVisible();
  await page.goto('/');
  await startAudit(page, 'Delivery checks');
  await expect(question(page, 1)).toContainText('Is the seal whole?');
});

test('does everything with the keyboard, and the person stays where they are', async ({ phone, browserName }) => {
  test.skip(browserName === 'webkit' || test.info().project.name === 'chromium-390', 'A phone has no keyboard for this');
  const { page, id } = await openChecklist(phone, three());
  const press = async (name: string | RegExp, key = 'Enter') => {
    await button(page, name).focus();
    await page.keyboard.press(key);
  };
  const saved = async () => {
    await expect(status(page, 'Saved')).toBeVisible();
    return (await draftOf(page, id)).content;
  };

  // From the list of questions to the question itself and through its fields.
  await row(page, 2).focus();
  await page.keyboard.press('Enter');
  await expect(row(page, 2)).toBeFocused();
  await expect(row(page, 2)).toHaveAttribute('aria-pressed', 'true');

  // Moving, also over the end of the section. The button keeps the focus.
  await press('Move question down');
  await expect(button(page, 'Move question down')).toBeFocused();
  await expect(page.getByText('Now question 2, in Entrance.')).toBeAttached();
  await expect(field(page, 'Section name')).toHaveValue('Entrance');
  expect((await saved()).sections.map((section) => questionsOf({ sections: [section] }).length)).toEqual([1, 2]);
  await page.keyboard.press('Enter');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 2, name: 'Question 3' })).toBeVisible();
  await expect(button(page, 'Move question down')).toBeFocused();
  expect(textsOf(await saved())).toEqual(['Is the sink clean?', 'Is the door clean?', 'Is the floor clean?']);

  // Copying goes on in the text of the copy.
  await press('Copy question');
  await expect(field(page, 'Question')).toBeFocused();
  await expect(page.getByRole('heading', { level: 2, name: 'Question 4' })).toBeVisible();
  await page.keyboard.press('ControlOrMeta+A');
  await page.keyboard.type('Is the mat clean?');

  // Deleting goes to the way to undo it, and that brings it back to where it was.
  await press('Delete question');
  await expect(page.getByText('Question 4 deleted.')).toBeVisible();
  await expect(button(page, 'Undo')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { level: 2, name: 'Question 4' })).toBeFocused();
  await expect(field(page, 'Question')).toHaveValue('Is the mat clean?');
  expect(textsOf(await saved())).toEqual(['Is the sink clean?', 'Is the door clean?', 'Is the floor clean?', 'Is the mat clean?']);

  // Answers.
  await press('Add answer');
  await expect(field(page, 'Answer')).toBeFocused();
  await page.keyboard.type('Not looked at');
  await press('Remove this answer');
  await expect(button(page, 'Undo')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(button(page, /^Not looked at/)).toBeVisible();
  await press(/^Not looked at/, ' ');
  await expect(button(page, /^Not looked at/)).toHaveAttribute('aria-expanded', 'true');

  // Sections: one open at a time, a new one, up, its name, and away again.
  await press(/^Kitchen/);
  await expect(button(page, 'Close Kitchen')).toBeFocused();
  await expect(field(page, 'Section name')).toHaveCount(1);
  await press('Add section');
  await expect(field(page, 'Section name')).toBeFocused();
  await page.keyboard.type('Yard');
  await press('Move Yard up');
  await press('Move Yard up');
  await expect(field(page, 'Section name')).toBeFocused();
  expect((await saved()).sections.map(({ name }) => name)).toEqual(['Yard', 'Kitchen', 'Entrance']);
  await press('Remove Yard');
  await expect(button(page, 'Undo')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(field(page, 'Section name')).toBeFocused();
  await expect(field(page, 'Section name')).toHaveValue('Yard');
  expect((await saved()).sections.map(({ name }) => name)).toEqual(['Yard', 'Kitchen', 'Entrance']);

  // Trying it, and back.
  await press('Try it');
  await expect(page.getByText('Practice, nothing is saved')).toBeVisible();
  await page.getByRole('link', { name: 'Close the practice' }).focus();
  await page.keyboard.press('Enter');
  await expect(button(page, 'Try it')).toBeFocused();
});

test('drags a question to another place, and into a section that is closed', async ({ phone }) => {
  const { page, id } = await openChecklist(phone, three());
  await toPicked(page, 1);
  const drag = async (number: number, to: { x: number; y: number }) => {
    const { x, y, width, height } = (await outline(page).getByRole('button', { name: `Drag question ${number}` }).boundingBox())!;
    await page.mouse.move(x + width / 2, y + height / 2);
    await page.mouse.down();
    await page.mouse.move(to.x, to.y, { steps: 8 });
    await page.mouse.up();
  };
  const middle = async (what: ReturnType<typeof button>, part = 0.5) => {
    const { x, y, width, height } = (await what.boundingBox())!;
    return { x: x + width / 2, y: y + height * part };
  };
  await drag(1, await middle(row(page, 2), 0.8));
  await expect(row(page, 1)).toContainText('Is the floor clean?');
  await expect(row(page, 2)).toHaveAttribute('aria-pressed', 'true');
  await drag(2, await middle(button(page, /^Entrance/)));
  await expect(field(page, 'Section name')).toHaveValue('Entrance');
  await expect(status(page, 'Saved')).toBeVisible();
  const { content } = await draftOf(page, id);
  expect(textsOf(content)).toEqual(['Is the floor clean?', 'Is the sink clean?', 'Is the door clean?']);
  expect(questionsOf({ sections: [content.sections[0]!] })).toHaveLength(1);
});

// Picks a question and goes back to the list of them, where its handle is now.
async function toPicked(page: Page, number: number) {
  await row(page, number).click();
  await toQuestions(page);
  await expect(row(page, number)).toHaveAttribute('aria-pressed', 'true');
}

test('asks what to keep when somebody else changed it too', async ({ phone }) => {
  const { page, id } = await openChecklist(phone, three());
  const clash = page.getByRole('alert').filter({ hasText: 'This checklist was changed somewhere else too' });
  const other = await phone.another(`/checklists/${id}`);
  await expect(status(other, 'Saved')).toBeVisible();
  const write = async (on: Page, text: string) => {
    if (!(await field(on, 'Question').isVisible())) await row(on, 1).click();
    await field(on, 'Question').fill(text);
  };
  const first = async () => textsOf((await draftOf(page, id)).content)[0];

  await write(other, 'From the other window');
  await expect(status(other, 'Saved')).toBeVisible();
  await write(page, 'From this window');
  await expect(clash).toContainText('Amara Osei saved other changes');
  await expect(status(page, 'Not saved')).toBeVisible();
  // It goes on being mine until I choose, and nothing of the other one is overwritten.
  await field(page, 'Question').fill('From this window, and more');
  expect(await first()).toBe('From the other window');
  await expectNoSidewaysScroll(page);
  await button(page, 'Keep mine').click();
  await expect(clash).toHaveCount(0);
  await expect(status(page, 'Saved')).toBeVisible();
  expect(await first()).toBe('From this window, and more');

  // And the other way round, which can be undone.
  await write(other, 'Again from the other window');
  await button(other, 'Use the other version').click();
  await expect(field(other, 'Question')).toHaveValue('From this window, and more');
  expect(await first()).toBe('From this window, and more');
  await button(other, 'Undo').click();
  await expect(field(other, 'Question')).toHaveValue('Again from the other window');
  await expect(status(other, 'Saved')).toBeVisible();
  expect(await first()).toBe('Again from the other window');
});

test('loses nothing on a bad line, after leaving the page, or when the sign-in runs out', async ({ server, phone }) => {
  const { page, id } = await openChecklist(phone, three());
  const text = async () => textsOf((await draftOf(page, id)).content)[0];
  const write = (words: string) => field(page, 'Question').fill(words);
  await row(page, 1).click();

  // The answer is lost on the way, and the same goes again.
  const lost = server.next(/\/draft$/, 'no reply');
  await write('One');
  await lost;
  await server.stop();
  await expect(page.getByText('Not saved. No connection.')).toBeVisible();
  await server.start();
  expect(await text()).toBe('One');
  await write('Two');
  await button(page, 'Save draft').click();
  await expect(status(page, 'Saved')).toBeVisible();
  expect(await text()).toBe('Two');
  await expect(page.getByText('This checklist was changed somewhere else too')).toHaveCount(0);

  // The server is not well.
  const unwell = server.next(/\/draft$/, { status: 503, message: 'The server is busy. Try again in a minute.' });
  await write('Three');
  await unwell;
  await expect(page.getByText('Not saved. The server is busy. Try again in a minute.')).toBeVisible();
  await button(page, 'Save draft').click();
  await expect(status(page, 'Saved')).toBeVisible();

  // No connection. Closing the window warns, and another page of the app takes nothing away.
  await server.stop();
  await write('Four');
  await expect(status(page, 'Not saved')).toBeVisible();
  const warned = page.waitForEvent('dialog');
  await page.close({ runBeforeUnload: true });
  const dialog = await warned;
  expect(dialog.type()).toBe('beforeunload');
  await dialog.dismiss();
  if (isPhone(page)) await button(page, 'Menu').click();
  await page.getByRole('link', { name: 'Checklists' }).click();
  await expect(page.getByText('Changes to Kitchen checks are not saved yet.')).toBeVisible();
  await server.start();
  await page.goBack();
  await expect(status(page, 'Saved')).toBeVisible();
  await expect(row(page, 1)).toContainText('Four');
  expect(await text()).toBe('Four');

  // Leaving at once, before it was saved.
  await row(page, 1).click();
  await write('Five');
  if (isPhone(page)) await button(page, 'Menu').click();
  await page.getByRole('link', { name: 'Checklists' }).click();
  await expect.poll(text).toBe('Five');

  // Signed out in between, and in again.
  await page.goBack();
  await row(page, 1).click();
  await phone.context!.clearCookies();
  await write('Six');
  await expect(page).toHaveURL(/\/sign-in/);
  await signIn(page);
  await expect(page).toHaveURL(new RegExp(`/checklists/${id}$`));
  await expect(status(page, 'Saved')).toBeVisible();
  await expect(row(page, 1)).toContainText('Six');
  expect(await text()).toBe('Six');
});

test('refuses to publish what is not ready, shows where, and publishes once', async ({ server, phone }) => {
  const content = three();
  const second = questionsOf(content)[1]!;
  second.answers[1]!.name = '';
  questionsOf(content)[2]!.text = '';
  const { page, id } = await openChecklist(phone, content, false);
  await toPicked(page, 1);
  await button(page, 'Publish changes').click();
  await expect(page.getByText('Not published yet. Question 2: ')).toBeVisible();
  // What was wrong is open, with the message at the field.
  await expect(field(page, 'Answer')).toBeFocused();
  await expect(field(page, 'Answer')).toHaveAccessibleDescription(/./);
  await page.keyboard.type('Dirty');
  await expect(page.getByText('Not published yet. Question 3: ')).toBeVisible();
  await button(page, 'Go to question 3').click();
  await expect(field(page, 'Question')).toBeFocused();
  await page.keyboard.type('Is the door clean?');
  await expect(page.getByText(/^Not published yet/)).toHaveCount(0);

  // The answer to the first try is lost, and the second one finds the same version.
  const lost = server.next(/\/publish$/, 'no reply');
  await button(page, 'Publish changes').click();
  await lost;
  await server.stop();
  await expect(page.getByText('The server gave no clear answer, so this may already be published. It is safe to publish again.')).toBeVisible();
  await server.start();
  await button(page, 'Publish changes').click();
  await expect(page.getByText(/version 1\./)).toBeVisible();
  expect((await draftOf(page, id)).published?.number).toBe(1);

  // Taking away what a rule needs says so at once, on the question that has the rule.
  await toQuestions(page);
  await change(page, id, withRule());
  await page.reload();
  await row(page, 1).click();
  await button(page, 'Delete question').click();
  await expect(page.getByText(/^Question 1: /)).toBeVisible();
  await expect(row(page, 1)).toContainText('To put right');
  await button(page, 'Undo').click();
  await toQuestions(page);
  await expect(outline(page).getByText('To put right')).toHaveCount(0);
});

test('shows what only the server found, until that is changed', async ({ phone }) => {
  // One name in Go when the case does not count, two in JavaScript.
  const content = three();
  const [, second] = questionsOf(content);
  second!.answers[0]!.name = 'İ';
  second!.answers[1]!.name = 'i';
  const { page, id } = await openChecklist(phone, content, false);
  await button(page, 'Publish changes').click();
  await expect(page.getByText('Not published yet. Question 2: Another answer has this name.')).toBeVisible();
  await expect(field(page, 'Answer')).toBeFocused();
  await expect(field(page, 'Answer')).toHaveAccessibleDescription('Another answer has this name.');
  await field(page, 'Answer').fill('No');
  await expect(page.getByText(/^Not published yet/)).toHaveCount(0);
  await button(page, 'Publish changes').click();
  await expect(page.getByText('Published as version 1. Phones update by themselves.')).toBeVisible();
  expect((await draftOf(page, id)).published?.number).toBe(1);
});

test('counts only the questions that are active, like the phone and the report', async ({ phone }) => {
  const { page, id } = await openChecklist(phone, contentOf(['Kitchen', ask('Is the sink clean?'), ask('Is the oven clean?', { active: false }), ask('Is the floor clean?')], ['Entrance', ask('Is the door clean?')]));
  const off = outline(page).getByRole('button', { name: /^Is the oven clean\?/ });
  const texts = async () => textsOf((await draftOf(page, id)).content);
  await expect(off).toContainText('Not active');
  await expect(row(page, 2)).toContainText('Is the floor clean?');

  // It can be moved like the others, and says where it is without a number.
  await off.click();
  await expect(settings(page).getByRole('heading', { level: 2, name: 'Question that is not active' })).toBeVisible();
  await button(page, 'Move question down').click();
  await expect(settings(page).getByRole('status').filter({ hasText: 'Now after question 2, in Kitchen.' })).toBeAttached();
  await expect(status(page, 'Saved')).toBeVisible();
  expect(await texts()).toEqual(['Is the sink clean?', 'Is the floor clean?', 'Is the oven clean?', 'Is the door clean?']);
  await button(page, 'Move question up').click();

  // The one after it comes next when it is deleted.
  await button(page, 'Delete question').click();
  await expect(page.getByText('Question deleted.')).toBeVisible();
  await expect(row(page, 2)).toHaveAttribute('aria-pressed', 'true');
  await button(page, 'Undo').click();
  await expect(field(page, 'Question')).toHaveValue('Is the oven clean?');
  await button(page, /^Required, score and defaults/).click();
  await box(page, /^Active/).check();
  await expect(settings(page).getByRole('heading', { level: 2, name: 'Question 2' })).toBeVisible();
  await toQuestions(page);
  await expect(row(page, 3)).toContainText('Is the floor clean?');
});

test('says what is lost before signing out, and asks once', async ({ server, phone }) => {
  const { page, id } = await openChecklist(phone, three());
  const text = async () => textsOf((await draftOf(page, id)).content)[0];
  const to = async (name: string) => {
    if (isPhone(page) && (await button(page, 'Menu').isVisible())) await button(page, 'Menu').click();
    await page.getByRole('link', { name, exact: true }).click();
  };
  const unsaved = page.getByText('Not saved: your changes to Kitchen checks. They are only in this window, and are lost when you sign out.');
  const unsent = page.getByText(/^Not sent yet: your settings\. It all stays on this device/);
  await row(page, 1).click();

  // No connection, and both kinds wait.
  await server.stop();
  await field(page, 'Question').fill('Is the tap clean?');
  await to('Settings');
  await page.getByLabel('Last name').fill('Okafor');
  await button(page, 'Save changes').click();
  await expect(page.getByText(/^Changes saved on this/)).toBeVisible();
  await button(page, 'Sign out').click();
  await expect(unsaved).toBeVisible();
  await expect(unsent).toBeVisible();
  await expect(button(page, 'Stay signed in')).toBeFocused();
  await expectNoSidewaysScroll(page);
  await button(page, 'Stay signed in').click();
  await expect(unsaved).toHaveCount(0);
  await server.start();
  await page.goBack();
  await expect(status(page, 'Saved')).toBeVisible();
  await expect(row(page, 1)).toContainText('Is the tap clean?');
  expect(await text()).toBe('Is the tap clean?');

  // Somebody else changed it too, so it cannot be saved. The person signs out anyway, and the browser asks nothing.
  await change(page, id, three(), false);
  await row(page, 1).click();
  await field(page, 'Question').fill('Is the drain clean?');
  await expect(status(page, 'Not saved')).toBeVisible();
  let asked = 0;
  page.on('dialog', (dialog) => {
    asked++;
    void dialog.accept();
  });
  await to('Settings');
  await button(page, 'Sign out').click();
  await expect(unsaved).toBeVisible();
  await expect(page.getByText(/^Not sent yet/)).toHaveCount(0);
  await button(page, 'Sign out anyway').click();
  await expect(page).toHaveURL(/\/sign-in$/);
  await expect(page.getByLabel('Email')).toBeVisible();
  expect(asked).toBe(0);
  await signIn(page);
  await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
  expect(await text()).toBe('Is the sink clean?');
});

test('keeps nothing of a practice run', async ({ server, phone }) => {
  const { page, id } = await openChecklist(phone, withRule());
  const before = await draftOf(page, id);
  const names = ['audits', 'answers', 'actions', 'files', 'blobs', 'thumbs', 'outbox'];
  const empty = await kept(page, ...names);
  await button(page, 'Try it').click();
  await expect(page.getByText('Practice, nothing is saved')).toBeVisible();
  const sent = server.stored.length;

  // The real screen: a rule shows its question, a comment and a photo stay, and a reason is asked for.
  await question(page, 1).getByRole('button', { name: 'Fail' }).click();
  await expect(question(page, 2)).toContainText('Was the food in it thrown away?');
  await question(page, 1).getByLabel(/^Comment/).fill('Only here');
  const [chooser] = await Promise.all([page.waitForEvent('filechooser'), question(page, 1).getByText('Add photo').click()]);
  await chooser.setFiles({ name: 'Fridge.jpg', mimeType: 'image/jpeg', buffer: await fridge(page, '9 °C', 800, 600) });
  await expect(question(page, 1).getByRole('img')).toBeVisible();
  await question(page, 1).getByRole('link', { name: 'Create action' }).click();
  await expect(page.getByText(/^In a real audit the form for the action opens here/)).toBeVisible();
  await button(page, 'Carry on').click();
  await answer(page, 2, 3, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await expect(page.getByText(/^This is where a real audit goes to sign off\. 3 of 3 answered/)).toBeVisible();
  await button(page, 'Close the practice').click();
  await expect(button(page, 'Try it')).toBeFocused();

  expect(await kept(page, ...names)).toEqual(empty);
  expect(server.stored.slice(sent).filter(({ line }) => !line.startsWith('GET'))).toEqual([]);
  expect(await draftOf(page, id)).toEqual(before);
  await button(page, 'Try it').click();
  await expect(question(page, 1).getByRole('button', { name: 'Fail' })).toHaveAttribute('aria-pressed', 'false');
});

test('gives every button and field room for a finger', async ({ phone }) => {
  const content = three();
  questionsOf(content)[1]!.links = ['https://papers.example/how'];
  const { page } = await openChecklist(phone, content, false);
  const small = () =>
    page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('main :is(button, select, input, textarea, a)')]
        .map((control) => ({ control: control.closest('label') ?? control, name: control.getAttribute('aria-label') ?? control.textContent }))
        .filter(({ control }) => control.checkVisibility() && control.getBoundingClientRect().height > 1)
        .filter(({ control }) => control.getBoundingClientRect().height < 48 || control.getBoundingClientRect().width < 48)
        .map(({ name }) => name),
    );
  expect(await small()).toEqual([]);
  await row(page, 2).click();
  await button(page, /^Fail/).click();
  for (const name of [/^Automatic action/, /^Show only if/, /^Help and links/, /^Required, score/, /^Group, tags/]) await button(page, name).click();
  await box(page, /^Create an action/).check();
  await box(page, /^Depends on another answer/).check();
  expect(await small()).toEqual([]);
  await expectNoSidewaysScroll(page);
  await button(page, 'On the phone').click();
  expect(await small()).toEqual([]);
  await expectNoSidewaysScroll(page);
});
