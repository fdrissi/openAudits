import type { Page, Request } from '@playwright/test';
import type { Bootstrap, Me, PeopleList } from '../src/api/types';
import { newId } from '../src/ids';
import { answer, expect, idOf, question, signIn, startAudit } from './app';
import { approveLink, rule } from './approving';
import { addChecklist, ask, contentOf } from './checklists';
import { addFixer, dayFromNow, fix, get, giveActions, giveReport, linkIn, mailsTo, put, tell } from './given';
import { byKeyboard, contrasts, cutWords, names, setText } from './looking';
import { test, type Phone } from './phone';
import { addPhotos, fridge } from './pictures';
import { addSchedule, pick } from './schedules';
import type { OwnServer } from './server';

// Every page of the app, once each. The list comes from the router itself, so a page that is new and has no address
// here makes the test fail.

const tom = 'tom@northside.example';
const nora = 'nora@northside.example';
const given = 'four blue doors on a hill';

type Route = { path?: string; index?: boolean; children?: Route[] };

// The addresses that the app knows.
async function routesOf(page: Page): Promise<string[]> {
  const found = await page.evaluate(() => {
    type Fiber = { memoizedProps: { router?: { routes: unknown[] } } | null; child: Fiber | null };
    const root = document.getElementById('root')!;
    const key = Object.keys(root).find((key) => key.startsWith('__reactContainer$'))!;
    let fiber = (root as unknown as Record<string, Fiber | null>)[key] ?? null;
    while (fiber && !fiber.memoizedProps?.router) fiber = fiber.child;
    const plain = (routes: unknown[]): unknown[] => (routes as { path?: string; index?: boolean; children?: unknown[] }[]).map(({ path, index, children }) => ({ path, index, children: children && plain(children) }));
    return fiber && plain(fiber.memoizedProps!.router!.routes);
  });
  const paths = (routes: Route[], above: string): string[] =>
    routes.flatMap(({ path = '', index, children }) => {
      const here = path.startsWith('/') ? path : [above, path].filter(Boolean).join('/');
      const below = children ? paths(children, here) : [];
      // A route with one for its own address among those below it is the frame of them.
      return path && !children?.some(({ index }) => index) ? [here, ...below] : index ? [here, ...below] : below;
    });
  expect(found, 'the router of the app').toBeTruthy();
  return paths(found as Route[], '');
}

// The two that are for a phone. A wide screen has a page of its own for the same.
const onWide: Record<string, string> = { '/audits': '/reports', '/insights': '/trends' };

const person = async (page: Page, search: string) => (await get<PeopleList>(page, `/api/people?search=${search}`)).people[0]!;

// What the pages need to have something in them, and the addresses that have a part of their own in them.
async function prepare(page: Page, server: OwnServer): Promise<Record<string, string[] | null>> {
  server.makeAdmin(tom);
  await signIn(page);
  await addFixer(page, 'Cold Store Repairs', 'cold@repairs.example', true);
  const photo = await fridge(page, '9.0 °C', 800, 600);
  const [open, fixed] = await giveActions(page, [{ question: 'Is the grease trap empty?', due: -2, to: 'cold@repairs.example', photo }, { question: 'Are the gloves changed?', due: 3 }]);
  await fix(page, fixed!, 'A new box is there.', photo);
  await addChecklist(page, 'Kitchen round', contentOf(['Kitchen', ask('Is the fridge cold?'), ask('Is the floor clean?')]));
  for (const [days, failed] of [[20, []], [9, [1]], [1, [1, 2]]] as const) await giveReport(page, { checklist: 'Kitchen round', days, failed: [...failed], photo, comment: 'It reads 9 °C.' });
  const { checklists } = await get<Bootstrap>(page, '/api/bootstrap');
  const round = checklists.find(({ name }) => name === 'Kitchen round')!;
  const schedule = await addSchedule(page, dayFromNow(0), { title: 'Closing round' });
  await expect.poll(async () => (await get<Bootstrap>(page, '/api/bootstrap')).occurrences.length).toBeGreaterThan(0);
  const planned = (await get<Bootstrap>(page, '/api/bootstrap')).occurrences[0]!.id;
  await tell(page, { to: ['Amara Osei', 'Joel Marsh'], title: 'New cleaning product', text: 'Use the blue bottle from today.', mustConfirm: true });
  await rule(page, { approverId: (await get<Me>(page, '/api/me')).id }, 'Opening checks');
  await rule(page, {}, 'Fire safety');
  // Somebody new, who gets a link to choose a password.
  const joel = await person(page, 'joel');
  await put(page, `/api/people/${newId()}`, { ...joel.details!, email: nora, firstName: 'Nora', lastName: 'Marsh', fixer: false, rev: 1, password: '', welcome: true });
  const waiting = await giveReport(page, { checklist: 'Opening checks', auditor: 'Joel Marsh' });
  await giveReport(page, { checklist: 'Fire safety', failed: [1], comment: 'The door does not close.' });
  // One that is on this phone and not finished.
  await page.goto('/');
  await startAudit(page);
  await answer(page, 1, 2, 'Pass');
  await question(page, 3).getByRole('button', { name: 'Fail', exact: true }).click();
  await addPhotos(page, 3, { name: 'Fridge.jpg', body: photo });
  const audit = idOf(page);
  const bootstrap = await get<Bootstrap>(page, '/api/bootstrap');
  const third = bootstrap.checklists.find(({ name }) => name === 'Food safety')!.content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions))[2]!.id;
  await page.getByRole('button', { name: 'Photo 1 of question 3', exact: true }).click();
  const picture = await page.getByRole('link', { name: 'Mark up' }).getAttribute('href');
  const dates = `from=${dayFromNow(-30)}&to=${dayFromNow(0)}`;
  const mailTo = async (address: string) => {
    await expect.poll(() => mailsTo(server.folder, address).length, { message: `an email to ${address}` }).toBeGreaterThan(0);
    return mailsTo(server.folder, address)[0]!;
  };
  return {
    '/start/:id': [`/start/${planned}`],
    '/audits/:id': [`/audits/${audit}`],
    '/audits/:id/action/:questionId': [`/audits/${audit}/action/${third}`],
    '/audits/:id/photo/:fileId': [picture!],
    '/audits/:id/sign-off': [`/audits/${audit}/sign-off`],
    '/audits/:id/review': [`/audits/${audit}/review`],
    '/audits/:id/report': [`/audits/${waiting}/report`],
    '/audits/:id/approve': [`/audits/${waiting}/approve`],
    '/audits/:id/send': [`/audits/${waiting}/send`],
    '/actions': ['/actions', '/actions?show=open', '/actions?show=waiting'],
    '/actions/:id': [`/actions/${open}`, `/actions/${fixed}`],
    '/trends/questions/:checklistId/:questionId': [`/trends/questions/${round.id}/${round.content.sections[0]!.groups[0]!.questions[0]!.id}`],
    '/reports': ['/reports', `/reports?${dates}`],
    '/trends': ['/trends', `/trends?period=dates&${dates}`],
    '/schedule/:id': [`/schedule/${schedule}`],
    '/checklists/:id': [`/checklists/${round.id}`],
    '/report-design': ['/report-design', '/report-design?part=email'],
    // Only for the browser of the server, with a key that works once. The report of an audit shows the same.
    '/print/marks': null,
    '/print/:id': null,
    '*': ['/nowhere'],
    '/password': [/https?:\/\/\S+\/password#\S+/.exec((await mailTo(nora)).text)![0], '/password#not-a-link'],
    // Two pages of their own, for whoever comes from an email.
    '/fix': [linkIn(await mailTo('cold@repairs.example')), '/fix#not-a-link'],
    '/approve': [approveLink(await mailTo(tom)), '/approve#not-a-link'],
  };
}

async function everyPage(phone: Phone, server: OwnServer, look: (page: Page, percent: number) => Promise<string[]>, sizes = [100]) {
  const page = await phone.open('/');
  page.setDefaultTimeout(10_000);
  const own = await prepare(page, server);
  await page.goto('/');
  const routes = await routesOf(page);
  expect(routes.length).toBeGreaterThan(50);
  expect(Object.keys(own).filter((path) => !routes.includes(path)), 'addresses here that the app does not have').toEqual(['/fix', '/approve']);
  const wrong: Record<string, string[]> = {};
  const waiting = new Set<Request>();
  page.on('request', (request) => waiting.add(request));
  page.on('requestfinished', (request) => waiting.delete(request));
  page.on('requestfailed', (request) => waiting.delete(request));
  // Nothing is on its way any more. What comes from the server moves the rest of the page.
  const settled = async (address: string) => {
    let quiet = 0;
    const look = async () => {
      await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
      quiet = waiting.size === 0 ? quiet + 1 : 0;
      return quiet;
    };
    await expect.poll(look, { message: `${address} is still loading`, intervals: [30] }).toBeGreaterThan(2);
  };
  // Large text gets the layout of a smaller screen.
  const wide = (percent: number) => (page.viewportSize()!.width * 100) / percent >= 768;
  const check = async (address: string, percent: number) => {
    await setText(page, percent);
    await page.goto('about:blank');
    await page.goto(address);
    await expect(page.locator('h1').filter({ visible: true }).first(), address).toBeVisible();
    await settled(address);
    const { pathname } = new URL(address, server.url);
    // A link of an email goes on to the action or the audit that it is about.
    expect(new URL(page.url()).pathname.replace(/^(\/fix|\/approve)\/.+/, '$1'), 'the page that opened').toBe((wide(percent) && onWide[pathname]) || pathname);
    const found = await look(page, percent);
    if (found.length) wrong[`${address} at ${percent}%`] = found;
    // The form behind the button that adds a row belongs to the page.
    const add = page.locator('#add').filter({ visible: true });
    if (await add.count()) {
      await add.click();
      await settled(address);
      const more = (await look(page, percent)).filter((one) => !found.includes(one));
      if (more.length) wrong[`${address} with its form at ${percent}%`] = more;
    }
  };
  for (const route of [...routes, '/fix', '/approve']) {
    expect(route.includes(':') && own[route] === undefined, `${route} needs an address here`).toBe(false);
    // Only for somebody with a password that somebody else set.
    if (route === '/new-password') continue;
    for (const address of own[route] === undefined ? [route] : (own[route] ?? [])) for (const percent of sizes) await check(address, percent);
  }
  const { id, rev, details } = await person(page, 'joel');
  await put(page, `/api/people/${id}`, { ...details!, rev: rev + 1, password: given, welcome: false });
  await page.context().clearCookies();
  await page.goto('/sign-in');
  await signIn(page, details!.email, given);
  for (const percent of sizes) await check('/new-password', percent);
  expect(wrong).toEqual({});
}

test.setTimeout(240_000);

test('every page has names for a screen reader and enough contrast', async ({ phone, server }) => {
  await everyPage(phone, server, async (page) => [...(await names(page)), ...(await contrasts(page))]);
});

test('every page can be used with the keyboard alone, and shows where the focus is', async ({ phone, server }) => {
  await everyPage(phone, server, byKeyboard);
});

test('every page can be read with text of one and a half times and twice the size', async ({ phone, server }) => {
  // A long name that is shortened with text of the usual size may be shortened with large text too. It is whole where it is opened.
  const usual = new Set<string>();
  const nameOf = (cut: string) => /^"(.*)" is \d+ pixels/.exec(cut)?.[1] ?? cut;
  const look = async (page: Page, percent: number) => {
    const wrong = await cutWords(page);
    if (percent > 100) return wrong.filter((cut) => !usual.has(nameOf(cut)));
    for (const cut of wrong) usual.add(nameOf(cut));
    return wrong.filter((cut) => !cut.includes('truncate') && !cut.includes('line-clamp'));
  };
  await everyPage(phone, server, look, [100, 150, 200]);
});

test('the longest form can be read with large text while everything in it is open', async ({ phone }) => {
  const page = await phone.open('/');
  page.setDefaultTimeout(10_000);
  await signIn(page);
  await setText(page, 200);
  await page.goto('/schedule/new');
  await pick(page, 'How often', 'Custom').click();
  for (const name of ['Email before it is due', 'Notify someone else', 'Allow early start']) await page.getByRole('checkbox', { name }).click();
  for (const end of ['After a number of times', 'On a date']) {
    await page.getByLabel('Ends').selectOption({ label: end });
    expect(await cutWords(page), end).toEqual([]);
  }
});
