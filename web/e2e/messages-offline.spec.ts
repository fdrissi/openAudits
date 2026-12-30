import type { Page } from '@playwright/test';
import { expect, signIn } from './app';
import { ben, messageOf, put, tell } from './given';
import { installed, kept, signal, test } from './phone';

// The messages on a phone, with and without a signal, from a Monday morning on. A server for each test.
const monday = '2027-01-18';
const at = (time: string) => new Date(`${monday}T${time}:00Z`);
test.use({ now: at('08:30') });

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name });
const confirm = (page: Page) => page.getByRole('button', { name: 'I have read this', exact: true });
const confirmed = (page: Page) => page.getByText(/^You confirmed this today at /);
const text = 'Please keep the fridge doors shut.';

test('one that was planned shows at its time with no signal, and what was done with it is sent once', async ({ server, phone, other }) => {
  server.addPerson(ben);
  const desk = await other.open();
  await signIn(desk);
  const id = await tell(desk, { to: ['Ben Hale'], mustConfirm: true }, monday);
  let page = await phone.open('/messages');
  await signIn(page, ben);
  await page.goto('/messages');
  await installed(page);
  await expect(page.getByText('No messages', { exact: true })).toBeVisible();
  await other.close();
  await server.stop();

  // Nine o'clock comes while the page is open.
  await page.clock.fastForward('20:00');
  await expect(page.getByText('No messages', { exact: true })).toBeVisible();
  await page.clock.fastForward('11:00');
  await button(page, /^Unread: Fridge doors/).click();
  await expect(page.getByText(text)).toBeVisible();
  await confirm(page).click();
  await expect(confirmed(page)).toBeVisible();
  await expect(page.getByText('It is saved here and sent when there is a signal.')).toBeVisible();
  // Reading and confirming are one thing to send.
  expect(await kept(page, 'outbox')).toEqual([1]);
  await phone.close();
  phone.now = at('09:10');
  page = await phone.open('/messages');
  await button(page, /Fridge doors/).click();
  await expect(confirmed(page)).toBeVisible();
  await phone.close();

  // The server stores it, and the phone does not hear of it.
  server.now = phone.now = other.now = at('09:20');
  await server.start();
  const stored = server.next(/^PUT .*\/days\//, 'no reply');
  page = await phone.open('/messages');
  await stored;
  await phone.close();
  page = await phone.open('/messages');
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  expect(server.taken(/^PUT .*\/days\//)).toBe(2);
  const manager = await other.open();
  const [reader] = (await messageOf(manager, id)).readers;
  // It carries the time of the phone, not the time it arrived.
  expect(reader!.confirmedAt! < at('09:05').toISOString()).toBe(true);
  expect(reader!.readAt! >= at('09:00').toISOString()).toBe(true);
});

test('two phones of one person write down one reading, the first', async ({ server, phone, other }) => {
  const page = await phone.open();
  await signIn(page);
  const id = await tell(page, { to: ['Amara Osei'], mustConfirm: true, startTime: '08:00' }, monday);
  await page.goto('/messages');
  await installed(page);
  const second = await other.open('/messages');
  await signIn(second);
  await second.goto('/messages');
  await phone.context!.setOffline(true);
  await button(page, /Fridge doors/).click();
  await confirm(page).click();
  await expect(confirmed(page)).toBeVisible();
  const first = await page.getByText(/^You confirmed this today at /).textContent();
  await second.clock.fastForward('12:00');
  await button(second, /Fridge doors/).click();
  await confirm(second).click();
  await expect(confirmed(second)).toBeVisible();
  await expect.poll(() => kept(second, 'outbox')).toEqual([0]);
  await phone.context!.setOffline(false);
  await signal(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  const message = await messageOf(second, id);
  expect([message.read, message.confirmed, message.people]).toEqual([1, 1, 1]);
  await second.reload();
  await button(second, /Fridge doors/).click();
  await expect(confirmed(second)).toHaveText(first!);
  expect(server.taken(/^PUT .*\/days\//)).toBeGreaterThan(1);
});

for (const [name, sent] of [
  ['still waits', false],
  ['was sent already', true],
] as const) {
  test(`one that is confirmed while an older answer is on its way stays confirmed, when that ${name}`, async ({ server, phone }) => {
    const page = await phone.open();
    await signIn(page);
    const id = await tell(page, { to: ['Amara Osei'], mustConfirm: true, startTime: '08:00' }, monday);
    await tell(page, { to: ['Amara Osei'], title: 'New rota', startTime: '08:00' }, monday);
    await tell(page, { to: ['Amara Osei'], title: 'Car park', startTime: '08:00' }, monday);
    await page.goto('/messages');
    await installed(page);
    await button(page, /Fridge doors/).click();
    await button(page, /New rota/).click();
    await expect.poll(() => kept(page, 'seen', 'outbox')).toEqual([2, 0]);

    let answer = () => {};
    const asked = server.next(/^GET \/api\/bootstrap/, { held: new Promise<void>((come) => (answer = come)) });
    await page.reload();
    await asked;
    // Things are sent one by one, so the confirmation waits behind this one for as long as that is held.
    let through = () => {};
    const reading = server.next(/^PUT .*\/days\//, { held: new Promise<void>((come) => (through = come)) });
    await button(page, /Car park/).click();
    await reading;
    await button(page, /Fridge doors/).click();
    await confirm(page).click();
    await expect(confirmed(page)).toBeVisible();
    if (sent) {
      through();
      await expect.poll(() => kept(page, 'seen', 'outbox')).toEqual([3, 0]);
    } else {
      expect(await kept(page, 'seen', 'outbox')).toEqual([3, 2]);
    }
    await page.evaluate(() => {
      const look = () => {
        if ([...document.querySelectorAll('button')].some(({ textContent }) => textContent === 'I have read this')) Object.assign(window, { askedAgain: true });
      };
      new MutationObserver(look).observe(document.body, { childList: true, subtree: true });
    });
    answer();
    // New rota did not change meanwhile, so it goes when the answer is there.
    await expect.poll(async () => (await kept(page, 'seen'))[0]).toBeLessThan(3);
    await expect(confirmed(page)).toBeVisible();
    through();
    await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
    expect((await messageOf(page, id)).confirmed).toBe(1);
    await expect(confirmed(page)).toBeVisible();
    expect(await page.evaluate(() => 'askedAgain' in window), 'asked to confirm again').toBe(false);
    // The next answer has it all.
    await page.reload();
    await expect.poll(() => kept(page, 'seen')).toEqual([0]);
    await button(page, /Fridge doors/).click();
    await expect(confirmed(page)).toBeVisible();
  });
}

test('only what still has to be sent says so without a signal', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await tell(page, { to: ['Amara Osei'], mustConfirm: true, startTime: '08:00' }, monday);
  await tell(page, { to: ['Amara Osei'], title: 'New rota', mustConfirm: true, startTime: '08:00' }, monday);
  await page.goto('/messages');
  await installed(page);
  const saved = page.getByText('It is saved here and sent when there is a signal.');
  const row = (title: string) => page.getByRole('listitem').filter({ has: button(page, new RegExp(title)) });
  await button(page, /Fridge doors/).click();
  await confirm(page).click();
  await expect.poll(() => kept(page, 'seen', 'outbox')).toEqual([1, 0]);
  await phone.context!.setOffline(true);
  await button(page, /New rota/).click();
  await confirm(page).click();
  await expect(confirmed(page)).toHaveCount(2);
  await expect(row('New rota').locator(saved)).toBeVisible();
  await expect(row('Fridge doors').locator(saved)).toHaveCount(0);
  await phone.context!.setOffline(false);
  await signal(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  await expect(saved).toHaveCount(0);
});

test('one that was stopped before says so once, and is gone', async ({ server, phone, other }) => {
  server.addPerson(ben);
  const desk = await other.open();
  await signIn(desk);
  const id = await tell(desk, { to: ['Ben Hale'], mustConfirm: true, startTime: '08:00' }, monday);
  const next = await tell(desk, { to: ['Ben Hale'], title: 'New rota', startTime: '08:00' }, monday);
  const page = await phone.open();
  await signIn(page, ben);
  await page.goto('/messages');
  await installed(page);
  await phone.context!.setOffline(true);
  await put(desk, `/api/messages/${id}/stopped`, {});
  await page.clock.fastForward('05:00');
  await button(page, /Fridge doors/).click();
  await confirm(page).click();
  await button(page, /New rota/).click();
  await expect.poll(() => kept(page, 'outbox')).toEqual([2]);
  await phone.context!.setOffline(false);
  await signal(page);
  const note = page.getByRole('region', { name: 'About a message' });
  await expect(note).toContainText('Fridge doors');
  await expect(note).toContainText('stopped');
  // The other one went, and this one does not come back.
  await expect.poll(async () => (await messageOf(desk, next)).read).toBe(1);
  await note.getByRole('button', { name: 'OK' }).click();
  await expect(note).toHaveCount(0);
  await page.reload();
  await expect.poll(() => kept(page, 'outbox', 'seen')).toEqual([0, 0]);
  await expect(button(page, /New rota/)).toBeVisible();
  await expect(button(page, /Fridge doors/)).toHaveCount(0);
  await expect(note).toHaveCount(0);
  expect((await messageOf(desk, id)).read).toBe(0);
});

test('the note about one that was stopped goes for good with OK, also while that message is open', async ({ server, phone, other }) => {
  server.addPerson(ben);
  const desk = await other.open();
  await signIn(desk);
  const id = await tell(desk, { to: ['Ben Hale'], startTime: '08:00' }, monday);
  await tell(desk, { to: ['Ben Hale'], title: 'New rota', startTime: '08:00' }, monday);
  const page = await phone.open();
  await signIn(page, ben);
  await page.goto('/messages');
  await expect(button(page, /^Unread: New rota/)).toBeVisible();
  await put(desk, `/api/messages/${id}/stopped`, {});
  await page.clock.fastForward('05:00');
  await button(page, /Fridge doors/).click();
  const note = page.getByRole('region', { name: 'About a message' });
  await expect(note).toContainText('stopped');
  await expect(page.getByText(text)).toBeVisible();
  const sent = () => server.stored.filter(({ line }) => line.startsWith(`PUT /api/messages/${id}/days/`)).length;
  expect(sent()).toBe(1);
  await note.getByRole('button', { name: 'OK' }).click();
  await expect(button(page, /Fridge doors/)).toHaveCount(0);
  // Long enough for it to be sent and refused once more.
  await page.waitForTimeout(2000);
  await expect(note).toHaveCount(0);
  expect(await kept(page, 'outbox', 'seen')).toEqual([0, 0]);
  expect(sent(), 'times it was sent').toBe(1);
  await expect(button(page, /New rota/)).toBeVisible();
  await expect(button(page, /Fridge doors/)).toHaveCount(0);
});

test('what was read in time still counts when the phone finds a signal after the end', async ({ server, phone, other }) => {
  server.addPerson(ben);
  let desk = await other.open();
  await signIn(desk);
  const id = await tell(desk, { to: ['Ben Hale'], mustConfirm: true, startTime: '08:00', endOn: monday }, monday);
  let page = await phone.open();
  await signIn(page, ben);
  await page.goto('/messages');
  await installed(page);
  await other.close();
  await server.stop();
  await button(page, /Fridge doors/).click();
  await confirm(page).click();
  await expect(confirmed(page)).toBeVisible();
  await phone.close();
  server.now = phone.now = other.now = new Date('2027-01-19T10:00:00Z');
  await server.start();
  page = await phone.open('/messages');
  await expect(page.getByText('No messages', { exact: true })).toBeVisible();
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  await expect(page.getByRole('region', { name: 'About a message' })).toHaveCount(0);
  desk = await other.open();
  const message = await messageOf(desk, id);
  expect([message.state, message.read, message.confirmed]).toEqual(['ended', 1, 1]);
});

test('unread ones come first, are counted in words, and one that is read stays where it is', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await tell(page, { to: ['Amara Osei'], title: 'Older', startTime: '07:00' }, monday);
  await tell(page, { to: ['Amara Osei'], title: 'Newer', startTime: '08:00' }, monday);
  await tell(page, { to: ['Amara Osei'], title: 'Tomorrow', startTime: '08:00' }, '2027-01-19');
  await page.reload();
  await page.getByRole('link', { name: 'Messages, 2 unread' }).click();
  const all = page.getByRole('main').getByRole('listitem');
  await expect(all).toHaveCount(2);
  await expect(all.first()).toContainText('Newer');
  await button(page, /^Unread: Newer/).click();
  await expect(page.getByText(text)).toBeVisible();
  await expect(all.first()).toContainText('Newer');
  await page.getByRole('link', { name: 'Back to Today' }).click();
  await page.getByRole('link', { name: 'Messages, 1 unread' }).click();
  await expect(all.first()).toContainText('Older');
  await expect(page.getByRole('region', { name: 'Read', exact: true })).toContainText('Newer');
});
