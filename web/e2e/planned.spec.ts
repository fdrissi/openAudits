import type { Page } from '@playwright/test';
import type { AuditReport, Bootstrap, Occurrence, ScheduleDetails, ScheduleView } from '../src/api/types';
import { changeOf, draftOf } from '../src/scheduleForm';
import { answer, expect, expectNoSidewaysScroll, finish, idOf, question, signIn, startAudit } from './app';
import { get, put } from './given';
import { installed, kept, signal, test, type Phone } from './phone';
import type { OwnServer } from './server';
import { addPhotos, fridge } from './pictures';
import { addSchedule, fillForm, planned, section } from './schedules';

// Planned audits from Today on, with a signal and without one, on a Monday morning.
const monday = '2027-01-18';
const at = (time: string) => new Date(`${monday}T${time}:00Z`);
test.use({ now: at('09:00') });

const ben = 'ben@northside.example';
const row = (page: Page) => page.getByRole('link', { name: /Opening checks/ });
const start = (page: Page) => page.getByRole('button', { name: 'Start audit' });
const about = (page: Page) => page.getByRole('note', { name: 'About this audit' });
const onServer = (page: Page, id: string) => get<AuditReport>(page, `/api/audits/${id}`);
const occurrence = async (page: Page, day = monday): Promise<Occurrence> => (await get<Bootstrap>(page, '/api/bootstrap')).occurrences.find((one) => one.day === day)!;

// Today again, with what the server has now.
async function backToToday(page: Page) {
  await page.goto('/');
  await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible();
}

async function startPlanned(page: Page): Promise<string> {
  await row(page).first().click();
  await start(page).click();
  await expect(question(page, 1)).toBeVisible();
  return idOf(page);
}

async function change(page: Page, id: string, part: Partial<ScheduleDetails>) {
  const now = await get<ScheduleView>(page, `/api/schedules/${id}`);
  await put(page, `/api/schedules/${id}`, { ...changeOf(draftOf(now), monday, now.rev + 1), ...part });
}

// The server is there again, and the second phone has no signal until the first has sent everything. Otherwise it
// may try by itself before.
async function sendInTurn(server: OwnServer, first: Phone, second: Phone) {
  await second.context!.setOffline(true);
  await server.start();
  const page = first.context!.pages()[0]!;
  await signal(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  await second.context!.setOffline(false);
  await signal(second.context!.pages()[0]!);
}

async function removeAudit(page: Page) {
  await page.getByRole('button', { name: /^Front of house, / }).click();
  await page.getByRole('button', { name: 'Remove this audit' }).click();
  await page.getByRole('button', { name: 'Remove audit' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible();
}

// An installed app that has one schedule from today on, for these people.
async function withSchedule(phone: Phone, part: Parameters<typeof addSchedule>[2] = {}): Promise<string> {
  const page = await phone.open();
  await signIn(page);
  await installed(page);
  const id = await addSchedule(page, monday, { checklist: 'Opening checks', ...part });
  await planned(page, 15);
  await backToToday(page);
  await expect(row(page).first()).toBeVisible();
  return id;
}

test('plans an audit in the form and does it from Today', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await fillForm(page, { title: 'Opening of the kiosk', checklist: 'Opening checks', sites: ['Station Kiosk'], often: 'Daily' });
  await page.getByLabel('Description').fill('Ask for the key first.');
  await page.getByLabel('Start date').fill(monday);
  await page.getByLabel('Finish by').fill('15:00');
  await page.getByRole('button', { name: 'Create schedule' }).click();
  await expect(page.getByText('Opening of the kiosk is planned.')).toBeVisible();
  await planned(page, 15);

  await backToToday(page);
  await expect(page.getByText('1 due today')).toBeVisible();
  await expect(row(page)).toHaveText([/Not started.*Station Kiosk, due by 15:00.*12 questions/, /due Tue 19 January by 15:00/, /due Wed 20 January/, /due Thu 21 January/]);
  await expectNoSidewaysScroll(page);
  await row(page).first().click();
  await expect(page.getByRole('heading', { name: 'Opening of the kiosk' })).toBeVisible();
  await expect(page.getByText('Ask for the key first.')).toBeVisible();
  await expect(page.getByText('Today by 15:00')).toBeVisible();
  await expectNoSidewaysScroll(page);
  await start(page).click();
  await expect(question(page, 1)).toBeVisible();
  const id = idOf(page);
  await answer(page, 1, 3, 'Pass');
  await backToToday(page);
  await expect(row(page).first()).toContainText('Station Kiosk, due by 15:00');
  await expect(row(page).first()).toContainText('3 of 12 answered');
  await expect(page.getByText('1 due today')).toBeVisible();
  await expect.poll(async () => await occurrence(page)).toMatchObject({ state: 'started', auditId: id, startedBy: 'Amara Osei' });

  await row(page).first().click();
  await answer(page, 4, 12, 'Pass');
  await finish(page);
  await expect(about(page)).toHaveCount(0);
  await expect.poll(async () => (await occurrence(page)).state).toBe('done');
  const { site, date, auditor, plan } = await onServer(page, id);
  expect([site.name, date, auditor.name, plan]).toEqual(['Station Kiosk', monday, 'Amara Osei', expect.objectContaining({ title: 'Opening of the kiosk', day: monday })]);
  await backToToday(page);
  await expect(page.getByText('1 finished')).toBeVisible();
  await expect(row(page).first()).toContainText('Finished');
});

test('one that locks is started in time with no signal, sent hours after the lock, and counts', async ({ server, phone }) => {
  await withSchedule(phone, { finishBy: '11:00', locks: true });
  await phone.close();
  await server.stop();

  let page = await phone.open();
  await expect(page.getByText(/^Offline/)).toBeVisible();
  const id = await startPlanned(page);
  await answer(page, 1, 12, 'Pass');
  // Tapped again from another way in, the same audit opens.
  await backToToday(page);
  await expect(row(page).first()).toContainText('12 of 12 answered');
  await phone.close();

  server.now = phone.now = at('20:00');
  page = await phone.open(`/audits/${id}`);
  await finish(page);
  await backToToday(page);
  await expect(row(page).first()).toContainText('Waiting to send');
  await server.start();
  await signal(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  expect(await occurrence(page)).toMatchObject({ state: 'done', auditId: id });
  const { plan } = await onServer(page, id);
  expect([plan?.apart, plan?.clockOff]).toEqual([undefined, undefined]);
});

test('two people start the same one with no signal: the first to arrive has it, and the other keeps everything', async ({ server, phone, other }) => {
  server.addPerson(ben);
  const id = await withSchedule(phone);
  const amara = phone.context!.pages()[0]!;
  const { people } = await get<Bootstrap>(amara, '/api/bootstrap');
  await change(amara, id, { peopleIds: people.filter(({ name }) => ['Amara Osei', 'Ben Hale'].includes(name)).map((one) => one.id) });
  await backToToday(amara);
  const theirs = await other.open();
  await signIn(theirs, ben);
  await installed(theirs);
  await expect(row(theirs).first()).toBeVisible();

  await server.stop();
  const first = await startPlanned(amara);
  await answer(amara, 1, 2, 'Pass');
  const second = await startPlanned(theirs);
  await answer(theirs, 1, 1, 'Pass');
  await answer(theirs, 2, 2, 'Fail');
  await addPhotos(theirs, 2, { name: 'Door.jpg', body: await fridge(theirs, 'Door', 800, 600) });
  await expect(about(theirs)).toHaveCount(0);

  await sendInTurn(server, phone, other);
  await expect(about(theirs)).toHaveText('Amara Osei started this one first. This audit is kept, but it does not count for the schedule. You can finish it, or remove it.');
  await expect.poll(() => kept(theirs, 'outbox')).toEqual([0]);
  const { answers, files } = await onServer(theirs, second);
  expect([answers.length, files.length]).toEqual([2, 1]);
  expect(await occurrence(theirs)).toMatchObject({ state: 'started', auditId: first, alsoStarted: ['Ben Hale'] });

  // The first one hears of it too.
  await backToToday(amara);
  await row(amara).first().click();
  await expect(about(amara)).toHaveText('Ben Hale started it too. This audit is the one that counts for the schedule.');
  await expectNoSidewaysScroll(amara);
  await backToToday(theirs);
  await expect(theirs.getByText('Not counted for the schedule. Amara Osei started this one first.')).toBeVisible();
  await expect(theirs.getByText('Started by Amara Osei')).toBeVisible();
  await expectNoSidewaysScroll(theirs);

  // It can be removed, which leaves the first as it is.
  await theirs.getByRole('link', { name: /Not counted/ }).click();
  await removeAudit(theirs);
  await expect.poll(async () => (await occurrence(theirs)).alsoStarted ?? []).toEqual([]);
  expect(await occurrence(theirs)).toMatchObject({ state: 'started', auditId: first });
  await row(theirs).first().click();
  await expect(theirs.getByText('Amara Osei started this one first.')).toBeVisible();
  await expect(start(theirs)).toHaveCount(0);
});

test('the one that was kept apart counts once the first is removed, and its report says nothing of it', async ({ server, phone, other }) => {
  server.addPerson(ben);
  const id = await withSchedule(phone);
  const amara = phone.context!.pages()[0]!;
  const { people } = await get<Bootstrap>(amara, '/api/bootstrap');
  await change(amara, id, { peopleIds: people.filter(({ name }) => ['Amara Osei', 'Ben Hale'].includes(name)).map((one) => one.id) });
  const theirs = await other.open();
  await signIn(theirs, ben);
  await installed(theirs);
  await expect(row(theirs).first()).toBeVisible();
  await backToToday(amara);
  await server.stop();
  await startPlanned(amara);
  const second = await startPlanned(theirs);
  await sendInTurn(server, phone, other);
  await expect(about(theirs)).toContainText('Amara Osei started this one first.');

  await removeAudit(amara);
  await expect.poll(() => occurrence(amara)).toMatchObject({ state: 'started', auditId: second, startedBy: 'Ben Hale' });
  await answer(theirs, 1, 12, 'Pass');
  await finish(theirs);
  await expect.poll(() => kept(theirs, 'outbox')).toEqual([0]);
  await expect(about(theirs)).toHaveCount(0);
  expect(await occurrence(theirs)).toMatchObject({ state: 'done', auditId: second });
  const { plan } = await onServer(theirs, second);
  expect([plan?.day, plan?.apart, plan?.startedBy]).toEqual([monday, undefined, undefined]);
  await backToToday(theirs);
  await expect(theirs.getByText('1 finished')).toBeVisible();
  await expect(row(theirs).first()).toContainText('Finished');
  await expect(theirs.getByText(/Not counted for the schedule/)).toHaveCount(0);
});

// Ben, who sets nothing up, and Amara have the same schedule. Gives the page of each.
async function forBoth(server: OwnServer, phone: Phone, other: Phone, part: Partial<ScheduleDetails> = {}) {
  server.addPerson(ben);
  const id = await withSchedule(phone);
  const amara = phone.context!.pages()[0]!;
  const { people } = await get<Bootstrap>(amara, '/api/bootstrap');
  await change(amara, id, { peopleIds: people.filter(({ name }) => ['Amara Osei', 'Ben Hale'].includes(name)).map((one) => one.id), ...part });
  const theirs = await other.open();
  await signIn(theirs, ben);
  await installed(theirs);
  await expect(row(theirs).first()).toBeVisible();
  return { amara, theirs };
}

test('hands one over from the phone, and the other person does it', async ({ server, phone, other }) => {
  const { amara, theirs } = await forBoth(server, phone, other, { swaps: true });
  const sheet = theirs.getByRole('dialog');
  const hand = theirs.getByRole('button', { name: 'Hand over' });

  await row(theirs).first().click();
  await hand.click();
  await expect(sheet.getByLabel('Who does it').getByRole('option')).toHaveText(['Pick a person', 'Amara Osei']);
  await sheet.getByLabel('Who does it').selectOption({ label: 'Amara Osei' });
  await sheet.getByRole('button', { name: 'Hand over' }).click();
  await expect(sheet).toHaveCount(0);
  await expect(theirs.getByText('Amara Osei does this one now.')).toBeVisible();
  await expect(start(theirs)).toHaveCount(0);
  await expectNoSidewaysScroll(theirs);
  const url = theirs.url();
  const id = url.split('/').pop()!;
  await backToToday(theirs);
  await expect(row(theirs).first()).toContainText('due Tue 19 January');

  // The one of tomorrow too, and that one is taken back.
  await row(theirs).first().click();
  await hand.click();
  await sheet.getByLabel('Who does it').selectOption({ label: 'Amara Osei' });
  await sheet.getByRole('button', { name: 'Hand over' }).click();
  await theirs.getByRole('button', { name: 'Take it back' }).click();
  await expect(theirs.getByText('It can be started from Tue 19 January.')).toBeVisible();
  await backToToday(theirs);
  await expect(row(theirs).first()).toContainText('due Tue 19 January');

  // Also from an address that was open before.
  await backToToday(amara);
  const audit = await startPlanned(amara);
  await answer(amara, 1, 12, 'Pass');
  await finish(amara);
  await expect.poll(async () => (await onServer(amara, audit)).status).toBe('finished');
  expect(await occurrence(amara)).toMatchObject({ id, state: 'done', auditId: audit, startedBy: 'Amara Osei' });
  await theirs.goto(url);
  await expect(theirs.getByText('Amara Osei did this one.')).toBeVisible();
});

test('handing over needs a connection, and one started after it went to somebody else says who has it', async ({ server, phone, other }) => {
  const { amara, theirs } = await forBoth(server, phone, other, { swaps: true });
  const [today, tomorrow] = [await occurrence(amara), await occurrence(amara, '2027-01-19')];
  await other.context!.setOffline(true);
  await row(theirs).first().click();
  await expect(theirs.getByText('Handing over needs a connection.')).toBeVisible();
  await expect(theirs.getByRole('button', { name: 'Hand over' })).toBeDisabled();

  // Tom gets today's, and tomorrow's is skipped, while Ben has no signal.
  const tom = (await get<Bootstrap>(amara, '/api/bootstrap')).people.find(({ name }) => name === 'Tom Lindqvist')!;
  await put(amara, `/api/occurrences/${today.id}/person`, { personId: tom.id, rev: 1 });
  await put(amara, `/api/occurrences/${tomorrow.id}/skipped`, { skipped: true, reason: 'Closed for repairs', rev: 1 });
  await start(theirs).click();
  await answer(theirs, 1, 2, 'Pass');
  const audit = idOf(theirs);
  await theirs.clock.setFixedTime(new Date('2027-01-19T09:00:00Z'));
  await theirs.goto(`/start/${tomorrow.id}`);
  await start(theirs).click();
  await answer(theirs, 1, 1, 'Pass');

  await other.context!.setOffline(false);
  await signal(theirs);
  await expect(about(theirs)).toContainText('This one was skipped in the schedule: Closed for repairs. This audit is kept, but it does not count for the schedule.');
  await theirs.goto(`/audits/${audit}`);
  await expect(about(theirs)).toContainText('The schedule gives this one to Tom Lindqvist. This audit is kept');
  // The note comes with the schedule, which may be before the last answer has gone out.
  await expect.poll(async () => (await onServer(theirs, audit)).answers.length).toBe(2);
  expect((await get<{ state: string }>(amara, `/api/occurrences/${today.id}`)).state).toBe('planned');
  await expectNoSidewaysScroll(theirs);
});

test('cannot be started before it opens or after its lock, also on a screen that was open all the time', async ({ phone, server }) => {
  await withSchedule(phone, { startTime: '10:00', finishBy: '11:00', locks: true });
  let page = phone.context!.pages()[0]!;
  await expect(row(page).first()).toContainText('Not open yet');
  await row(page).first().click();
  await expect(page.getByText('It can be started from Mon 18 January at 10:00.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Not open yet' })).toBeDisabled();
  await phone.close();

  await server.stop();
  server.now = phone.now = at('10:55');
  await server.start();
  page = await phone.open();
  await expect(row(page).first()).toContainText('Not started');
  await row(page).first().click();
  await expect(start(page)).toBeEnabled();
  await page.clock.fastForward('10:00');
  await start(page).click();
  await expect(page.getByText('It was locked on Mon 18 January at 11:00, because nobody had started it by then.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Cannot be started' })).toBeDisabled();
  expect(await kept(page, 'audits', 'outbox')).toEqual([0, 0]);
  await backToToday(page);
  await expect(row(page).first()).toContainText('Locked');
  await expect(page.getByText(/due today/)).toHaveCount(0);
});

test('one started after a lock that the phone had not heard of is kept with the reason, and the wrong clock is noted', async ({ server, phone, other }) => {
  const id = await withSchedule(phone, { finishBy: '10:00' });
  await phone.close();
  // The phone is off while the schedule changes. Its clock is an hour behind.
  const desk = await other.open();
  await signIn(desk);
  await change(desk, id, { locks: true });
  await expect.poll(async () => (await occurrence(desk)).locks).toBe(true);
  await server.stop();
  server.now = at('11:30');
  phone.now = at('10:30');
  let page = await phone.open();
  await expect(row(page).first()).toContainText('Late');
  const audit = await startPlanned(page);
  await answer(page, 1, 1, 'Pass');
  await server.start();
  await signal(page);
  await expect(about(page)).toContainText('It was started after the schedule locked it. This audit is kept, but it does not count for the schedule.');
  await expect(about(page)).toContainText('The clock of the phone was 60 minutes behind when this audit was sent.');
  await expect.poll(async () => (await onServer(page, audit)).answers.length).toBe(1);
  expect((await occurrence(page)).state).toBe('planned');

  // The report has it too, from the server.
  await page.goto(`/audits/${audit}`);
  await answer(page, 2, 12, 'Pass');
  await finish(page);
  await expect(about(page)).toHaveText(/^It was started after the schedule locked it\. This audit is kept, but it does not count for the schedule\.The clock/);
});

test('an audit that is removed gives its place back, also when the server never heard of it', async ({ server, phone }) => {
  await withSchedule(phone);
  const page = phone.context!.pages()[0]!;
  const remove = async () => {
    await removeAudit(page);
    await expect(row(page).first()).toContainText('Not started');
  };
  const before = await startPlanned(page);
  await expect.poll(async () => (await occurrence(page)).auditId).toBe(before);
  // The start-up data still says that it was started.
  await backToToday(page);
  await server.stop();
  await row(page).first().click();
  await remove();
  const unheard = await startPlanned(page);
  await remove();
  const last = await startPlanned(page);
  expect(new Set([before, unheard, last]).size).toBe(3);

  await server.start();
  await signal(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  expect(await occurrence(page)).toMatchObject({ state: 'started', auditId: last });
  await expect(about(page)).toHaveCount(0);
  expect((await get<{ audits: unknown[] }>(page, '/api/audits')).audits).toHaveLength(1);
});

test('a schedule that is changed keeps the one that is under way, and the form names it', async ({ phone, server }) => {
  const id = await withSchedule(phone);
  const page = phone.context!.pages()[0]!;
  await server.stop();
  const audit = await startPlanned(page);
  await server.start();
  await signal(page);
  await expect.poll(async () => (await occurrence(page)).auditId).toBe(audit);

  await page.goto(`/schedule/${id}`);
  await page.getByLabel('The change counts from').fill(monday);
  await page.getByLabel('Finish by').fill('13:00');
  await expect(section(page, 'Summary')).toContainText('Harbour Street, Mon 18 January, started');
  await page.getByRole('button', { name: 'Save changes' }).click();
  await expect(page.getByText('Daily check is changed.')).toBeVisible();
  await expect.poll(async () => (await occurrence(page, '2027-01-19')).finishBy).toBe('13:00');
  expect(await occurrence(page)).toMatchObject({ state: 'started', auditId: audit, finishBy: '17:00' });
  await page.goto(`/audits/${audit}`);
  await answer(page, 1, 12, 'Pass');
  await finish(page);
  await expect.poll(async () => (await occurrence(page)).state).toBe('done');
});

test('stopping names the one that is under way first, also when it is pressed before that is known', async ({ phone }) => {
  const id = await withSchedule(phone);
  const page = phone.context!.pages()[0]!;
  const audit = await startPlanned(page);
  await expect.poll(async () => (await occurrence(page)).auditId).toBe(audit);
  await page.goto(`/schedule/${id}`);
  await page.getByLabel('The change counts from').fill(monday);
  await expect(section(page, 'Summary')).toContainText('Harbour Street, Mon 18 January, started');

  // The time stands still, so the sheet does not ask by itself before the press.
  await page.clock.pauseAt(at('09:30'));
  await page.getByRole('button', { name: 'Stop this schedule' }).click();
  const sheet = page.getByRole('dialog');
  await sheet.getByRole('button', { name: 'Stop schedule' }).click();
  await expect(sheet).toContainText('Harbour Street, Mon 18 January, started');
  await expect(sheet).toContainText('Read what is new above, then press Stop schedule again.');
  await expectNoSidewaysScroll(page);
  expect((await get<ScheduleView>(page, `/api/schedules/${id}`)).stoppedFrom).toBe('');
  await sheet.getByRole('button', { name: 'Stop schedule' }).click();
  await expect(page.getByText('Daily check stops.')).toBeVisible();
  expect(await occurrence(page)).toMatchObject({ state: 'started', auditId: audit });
});

test('says when an archived checklist or site stops what was planned', async ({ phone }) => {
  const id = await withSchedule(phone);
  const page = phone.context!.pages()[0]!;
  const { checklists } = await get<Bootstrap>(page, '/api/bootstrap');
  await put(page, `/api/setup/checklists/${checklists.find(({ name }) => name === 'Opening checks')!.id}/archived`, { archived: true });
  await backToToday(page);
  await expect(row(page).first()).toContainText('Archived');
  await row(page).first().click();
  await expect(page.getByText('The checklist is archived, so this audit cannot be started.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Cannot be started' })).toBeDisabled();
  await page.goto(`/schedule/${id}`);
  await expect(page.getByText('No new audits: its checklist is archived')).toBeVisible();
});

test('opens and sends what the version before left, in its order', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  await phone.close();
  await server.stop();
  page = await phone.open();
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answer(page, 1, 2, 'Pass');
  await page.goto('/sign-in');
  // The version before knew nothing of planned audits.
  await page.evaluate(async () => {
    const name = (await indexedDB.databases()).find(({ name }) => name?.startsWith('audit-'))!.name!;
    const db = await new Promise<IDBDatabase>((done) => (indexedDB.open(name).onsuccess = (e) => done((e.target as IDBOpenDBRequest).result)));
    const store = db.transaction('bootstrap', 'readwrite').objectStore('bootstrap');
    const row = await new Promise<Record<string, unknown>>((done) => (store.get('last').onsuccess = (e) => done((e.target as IDBRequest).result)));
    delete row.occurrences;
    await new Promise((done) => (store.put(row).onsuccess = done));
    db.close();
  });
  await phone.close();
  page = await phone.open();
  await expect(row(page)).toContainText('2 of 12 answered');
  await server.start();
  await signal(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  expect(server.stored.filter(({ line }) => line.startsWith('PUT')).map(({ line, status }) => [/\/(answers|audits)\/[\w-]*$/.exec(line)?.[1], status])).toEqual([['audits', 200], ['answers', 200], ['answers', 200]]);
  expect((await onServer(page, id)).plan).toBeUndefined();
});
