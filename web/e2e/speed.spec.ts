import { createHash } from 'node:crypto';
import { writeFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import type {
  ActionChoices,
  ActionDetail,
  ActionList,
  AuditChoices,
  AuditDetails,
  AuditList,
  Bootstrap,
  ChecklistRow,
  FileDetails,
  Finish,
  Me,
  MessageChoices,
  MessageList,
  PeopleSetUp,
  PhotoList,
  ReportDesign,
  ResultChoices,
  SavePerson,
  SaveRole,
  SaveRule,
  ScheduleList,
  ScheduleWeek,
  SetUp,
  Trends,
} from '../src/api/types';
import { dayAfter } from '../src/dates';
import { usualDesign } from '../src/design';
import { newId } from '../src/ids';
import { changeOf, newDraft } from '../src/scheduleForm';
import { get, put } from './given';
import { answer, expect, markFinished, question, sign, signIn, startAudit, test } from './app';
import { addChecklist, ask, contentOf } from './checklists';
import { pdfText } from './pdf';
import { installed, kept, Phone } from './phone';
import { fridge } from './pictures';
import { item, title, word } from './word';

// How long things may take, on a phone four times slower than this computer, with 2,000 audits on the server.
const taps = 30;

const percentile = (times: number[], p: number) => times.toSorted((a, b) => a - b)[Math.ceil((p / 100) * times.length) - 1]!;

function report(what: string, times: number[], limit: number) {
  const line = `${what}: median ${percentile(times, 50).toFixed(0)} ms, p95 ${percentile(times, 95).toFixed(0)} ms, limit ${limit} ms`;
  console.log(line);
  test.info().annotations.push({ type: 'speed', description: line });
}

// Clicks, and gives the time from the click until the browser has drawn what was waited for.
function clickAndTime(page: Page, click: string, until: string): Promise<number> {
  return page.evaluate(
    ([click, until]) =>
      new Promise<number>((done) => {
        const element = document.querySelector<HTMLElement>(click!)!;
        const start = performance.now();
        const look = () => {
          if (!document.querySelector(until!)) return false;
          observer.disconnect();
          // The frame with the change is on screen when the next one starts.
          requestAnimationFrame(() => setTimeout(() => done(performance.now() - start)));
          return true;
        };
        const observer = new MutationObserver(look);
        observer.observe(document.body, { subtree: true, childList: true, attributes: true });
        element.click();
        look();
      }),
    [click, until],
  );
}

// A hundred requests one after the other, from the page itself, so that only the server and the browser count.
function askAll(page: Page, path: string[] | ((i: number) => string)): Promise<number[]> {
  return page.evaluate(async (paths) => {
    const times: number[] = [];
    for (const path of paths) {
      const start = performance.now();
      const response = await fetch(path);
      await response.json();
      times.push(performance.now() - start);
    }
    return times;
  }, Array.from({ length: 100 }, (_, i) => (typeof path === 'function' ? path(i) : path[i % path.length]!)));
}

// The addresses of the pages of the list of audits, one after the other, up to most of them.
async function pagesOf(page: Page, filter: string, most: number): Promise<string[]> {
  const pages = [`/api/audits?${filter}`];
  while (pages.length < most) {
    const { next } = await get<AuditList>(page, pages.at(-1)!);
    if (!next) break;
    pages.push(`/api/audits?${new URLSearchParams([...new URLSearchParams(filter), ['after', next]])}`);
  }
  return pages;
}

async function askForLists(page: Page) {
  const [pages, finished] = [await pagesOf(page, '', 40), await pagesOf(page, 'status=finished', 20)];
  return askAll(page, [pages[0]!, ...pages, finished.at(-1)!, '/api/audits?search=mill+road', '/api/audits?search=amara+food']);
}

// What Overview, Trends, Insights and Photos ask for, each with its name.
async function figuresOf(page: Page): Promise<[string, Parameters<typeof askAll>[1]][]> {
  const { checklists, sites } = await get<ResultChoices>(page, '/api/results/choices');
  const { questions } = await get<Trends>(page, '/api/results/trends?period=year');
  const { total } = await get<PhotoList>(page, '/api/photos');
  const last = Math.floor((Math.min(total, 5_000) - 1) / 60);
  const [checklist, site] = [`checklist=${checklists[0]!.id}`, `site=${sites[0]!.id}`];
  return [
    ['Latest audits by site', ['/api/results/sites?', '/api/results/sites?page=2']],
    ['Audits planned next', () => '/api/schedule/next'],
    ['Repeat failures', ['/api/results/repeats?first=1', '/api/results/repeats?page=2']],
    ['Trends of a month or a quarter', ['period=month', 'period=quarter', `period=quarter&${checklist}`, `period=quarter&${site}`].map((query) => `/api/results/trends?${query}`)],
    [ofYear, ['period=year', `period=year&${checklist}`, 'period=dates&from=2026-01-01&to=2026-12-31'].map((query) => `/api/results/trends?${query}`)],
    ['A question over a year', () => `/api/results/questions/${questions[0]!.checklistId}/${questions[0]!.questionId}?period=year`],
    ['Insights', ['week', 'month', 'quarter'].map((period) => `/api/results/insights?period=${period}`)],
    ['Choices for the figures and the photos', ['/api/results/choices', '/api/photos/choices']],
    [`${total} photos`, (i) => `/api/photos?${['page=0', `page=${last}`, 'failed=1', 'days=30', site, checklist][i % 6]!}`],
    ['The photos that can be chosen at once', () => '/api/photos/ids?'],
  ];
}

// What the page of the messages asks for.
async function messagesOf(page: Page): Promise<[string, Parameters<typeof askAll>[1]][]> {
  const { messages, total } = await get<MessageList>(page, '/api/messages');
  const { places } = await get<MessageChoices>(page, '/api/messages/places');
  const last = Math.max(0, Math.ceil(total / 50) - 1);
  const one = messages.find(({ frequency }) => frequency === 'daily');
  return [
    [`${total} messages`, (i) => `/api/messages?${['page=0', `page=${last}`, 'search=round+1', 'state=published'][i % 4]!}`],
    ['Whom a message can go to', ['/api/messages/places', ...places.map(({ id }) => `/api/messages/places/${id}`)]],
    ...(one ? [[`A message to ${one.people} people`, [`/api/messages/${one.id}`, `/api/messages/${one.id}?day=${one.startOn}`]] as [string, string[]]] : []),
    ['Emails that could not be sent', () => '/api/emails/failed'],
  ];
}
const ofYear = 'Trends of a year of all sites';
const limitOf = (name: string) => (name === ofYear ? 200 : 50);

test('answers and opens a checklist of 100 questions quickly', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  await startAudit(page, 'Hundred questions');
  const cdp = await context.newCDPSession(page);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate: 4 });

  const ids = await page.locator('section[aria-label^="Question "]').evaluateAll((all) => all.map((section) => section.id));
  const times: number[] = [];
  for (let i = 0; i < taps; i++) {
    const button = `[id="${ids[i % ids.length]}"] [data-answer] button:nth-child(${1 + (Math.floor(i / ids.length) % 2) * 2})`;
    times.push(await clickAndTime(page, button, `${button}[aria-pressed="true"]`));
    await page.waitForTimeout(80);
  }
  report('Tap on an answer', times, 100);
  expect(percentile(times, 95)).toBeLessThanOrEqual(100);

  const opening: number[] = [];
  const path = new URL(page.url()).pathname;
  for (let i = 0; i < 5; i++) {
    await clickAndTime(page, 'a[aria-label="Save and close"]', `a[href="${path}"]`);
    await page.waitForTimeout(300);
    opening.push(await clickAndTime(page, `a[href="${path}"]`, 'section[aria-label^="Question "]'));
    await expect(question(page, 1)).toBeAttached();
  }
  report('Open an audit of 100 questions', opening, 500);
  expect(percentile(opening, 95)).toBeLessThanOrEqual(500);
});

// On a computer instead of a phone, and as slow as the rest.
test('types in a checklist of 200 questions without waiting', async ({ page, context }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/');
  await signIn(page);
  await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
  const questions = Array.from({ length: 200 }, (_, i) => ask(`Is point number ${i + 1} as it should be?`));
  for (let i = 1; i < 200; i += 3) questions[i]!.showIf = { questionId: questions[i - 1]!.id, is: true, answerId: questions[i - 1]!.answers[1]!.id };
  const parts = Array.from({ length: 10 }, (_, i) => [`Part ${i + 1}`, ...questions.slice(i * 20, i * 20 + 20)] as [string, ...typeof questions]);
  const id = await addChecklist(page, 'Long checklist', contentOf(...parts), false);
  await page.goto(`/checklists/${id}`);
  await page.getByRole('button', { name: /^2(?!\d)/ }).first().click();
  const text = page.getByRole('textbox', { name: 'Question', exact: true });
  await expect(text).toHaveValue(/number 2 /);
  await text.evaluate((field: HTMLTextAreaElement) => {
    field.focus();
    field.setSelectionRange(field.value.length, field.value.length);
  });
  await (await context.newCDPSession(page)).send('Emulation.setCPUThrottlingRate', { rate: 4 });
  await page.evaluate(() => {
    const times: number[] = [];
    Object.assign(window, { times });
    let pressed = 0;
    document.addEventListener('keydown', ({ timeStamp }) => (pressed = timeStamp), true);
    // The frame after this one has the letter in it, and all else that changes with it.
    document.addEventListener('input', () => requestAnimationFrame(() => setTimeout(() => times.push(performance.now() - pressed))), true);
  });
  // Long enough that it is also saved a few times on the way.
  const more = ' Look at the seal, the door and the lamp.';
  for (const [i, key] of [...more].entries()) {
    await page.keyboard.press(key === ' ' ? 'Space' : key);
    await page.waitForTimeout(i % 14 === 13 ? 1200 : 60);
  }
  await expect(text).toHaveValue(`Is point number 2 as it should be?${more}`);
  await expect(page.getByRole('button', { name: /^2(?!\d)/ }).first()).toContainText('the lamp.');
  const times = await page.evaluate(() => (window as unknown as { times: number[] }).times);
  expect(times).toHaveLength(more.length);
  report('Typing in a checklist of 200 questions', times, 100);
  expect(percentile(times, 95)).toBeLessThanOrEqual(100);
  await expect(page.locator('header').getByText(/Saved$/)).toBeVisible();
});

test('lists 200 checklists quickly', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  const all = (await (await page.request.get('/api/setup/checklists')).json()) as ChecklistRow[];
  expect(all.length).toBeGreaterThanOrEqual(200);
  const times = await askAll(page, () => '/api/setup/checklists');
  report(`List of ${all.length} checklists`, times, 50);
  expect(percentile(times, 95)).toBeLessThanOrEqual(50);
});

// From the choice of the file until its preview is on screen.
test('reads a file of 1,000 questions quickly', async ({ page, context }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/');
  await signIn(page);
  await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
  const texts = Array.from({ length: 1000 }, (_, i) => `Is point number ${i + 1} clean, complete and in good order?`);
  const parts = Array.from({ length: 20 }, (_, i) => [`Part ${i + 1}`, ...texts.slice(i * 50, i * 50 + 50)] as [string, ...string[]]);
  const id = await addChecklist(page, 'Thousand questions', contentOf(...parts.map(([name, ...own]) => [name, ...own.map((text) => ask(text))] as Parameters<typeof contentOf>[0])), false);
  const files = {
    Excel: { name: 'Points.xlsx', buffer: await (await page.request.get(`/api/setup/checklists/${id}/file?type=xlsx`)).body() },
    Word: { name: 'Points.docx', buffer: word(...parts.flatMap(([name, ...own]) => [title(name), ...own.map(item)])) },
  };
  await (await context.newCDPSession(page)).send('Emulation.setCPUThrottlingRate', { rate: 4 });
  for (const [kind, file] of Object.entries(files)) {
    const times: number[] = [];
    for (let i = 0; i < 5; i++) {
      await page.goto('/checklists');
      await page.getByRole('button', { name: 'New checklist', exact: true }).click();
      await page.getByRole('button', { name: 'From a file', exact: true }).click();
      const input = page.getByLabel('Choose the file with the questions');
      await input.evaluate((input) => {
        const took = new Promise<number>((done) => {
          input.addEventListener('change', () => {
            const start = performance.now();
            const observer = new MutationObserver(() => {
              if (!/Show all 1,0\d\d rows/.test(document.querySelector('main')!.textContent)) return;
              observer.disconnect();
              requestAnimationFrame(() => setTimeout(() => done(performance.now() - start)));
            });
            observer.observe(document.body, { subtree: true, childList: true });
          }, { capture: true, once: true });
        });
        Object.assign(window, { took });
      });
      await input.setInputFiles({ ...file, mimeType: 'application/octet-stream' });
      times.push(await page.evaluate(() => (window as unknown as { took: Promise<number> }).took));
    }
    report(`Preview of a file of 1,000 questions, ${kind}, ${Math.round(file.buffer.length / 1024)} KB`, times, 1000);
    expect(percentile(times, 95)).toBeLessThanOrEqual(1000);
  }
});

test('lists 2,000 audits quickly, also while a PDF is made', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  const alone = await askForLists(page);
  report('List of audits', alone, 50);
  expect(percentile(alone, 95)).toBeLessThanOrEqual(50);
  const undecided = await askAll(page, [...(await pagesOf(page, 'status=waiting', 3)), '/api/audits?status=sent_back', '/api/audits?status=waiting&search=mill+road']);
  report('List of audits that wait or were sent back', undecided, 50);
  expect(percentile(undecided, 95)).toBeLessThanOrEqual(50);
  const { sites, checklists, auditors } = await get<AuditChoices>(page, '/api/audits/choices');
  const narrow = ['days=30', `site=${sites[7]!.id}`, `checklist=${checklists[0]!.id}&result=failed`, `auditor=${auditors[0]!.id}&days=90`, 'result=not_failed&search=mill', 'archived=1'];
  const narrowed = await askAll(page, narrow.map((filter) => `/api/audits?${filter}`));
  report('List of audits with filters', narrowed, 50);
  expect(percentile(narrowed, 95)).toBeLessThanOrEqual(50);
  const around = await askAll(page, ['/api/audits/choices', '/api/audits/ids?', '/api/audits/ids?result=failed', '/api/audits/export/size?days=30', '/api/downloads']);
  report('Choices, all that match and the size of an export', around, 50);
  expect(percentile(around, 95)).toBeLessThanOrEqual(50);
  const storages = await askAll(page, () => '/api/connections/storage');
  report('List of storages with 20,000 photos', storages, 50);
  expect(percentile(storages, 95)).toBeLessThanOrEqual(50);

  const { audits } = (await (await page.request.get('/api/audits?search=hundred&status=finished')).json()) as AuditList;
  const start = performance.now();
  const address = `/api/audits/${audits[0]!.id}/report.pdf`;
  expect((await page.request.get(address)).status()).toBe(202);
  report('List of audits while a PDF is made', await askForLists(page), 50);
  await expect.poll(async () => (await page.request.get(address)).status(), { intervals: [100], timeout: 15_000 }).toBe(200);
  const took = performance.now() - start;
  report('PDF of 100 questions', [took], 10_000);
  expect(took).toBeLessThanOrEqual(10_000);
  expect(pdfText(await (await page.request.get(address)).body()).join(' ')).toMatch(/ 1 Point 1 .* 100 Point /);
});

test('lists 20,000 actions quickly, and opens the list on a phone', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
  const { counts } = (await (await page.request.get('/api/actions?tab=open')).json()) as ActionList;
  expect(counts.open + counts.waiting + counts.done).toBeGreaterThanOrEqual(20_000);
  for (const [whose, mine] of [['everyone', ''], ['one person', '&mine=1']]) {
    const times = await askAll(page, (i) => `/api/actions?tab=${['overdue', 'open', 'waiting', 'done'][i % 4]!}&from=${i % 3 === 2 ? 50 : 0}${mine}`);
    report(`Actions of ${whose}, 20,000 in all`, times, 50);
    expect(percentile(times, 95)).toBeLessThanOrEqual(50);
  }
  const choices = (await (await page.request.get('/api/actions/choices')).json()) as ActionChoices;
  const [site, fixer, priority] = [`site=${choices.sites[0]!.id}`, `fixer=${encodeURIComponent(choices.fixers.at(-1)!.id)}`, `priority=${choices.priorities[0]!}`];
  const narrowed = ['', 'search=point', 'search=point+7', 'search=no+such+thing', site, fixer, priority, `search=point&${fixer}&${priority}`, `${site}&${priority}`];
  const filtered = await askAll(page, (i) => `/api/actions?tab=${['all', 'overdue', 'open', 'done'][i % 4]!}&${narrowed[i % narrowed.length]!}`);
  report('Actions with a search and filters', filtered, 50);
  expect(percentile(filtered, 95)).toBeLessThanOrEqual(50);
  const chosen = await askAll(page, () => '/api/actions/choices');
  report('What actions can be narrowed down to', chosen, 50);
  expect(percentile(chosen, 95)).toBeLessThanOrEqual(50);

  // One file after the other is made for as long as the lists are asked for.
  for (const kind of ['csv', 'xlsx']) {
    const files: number[] = [];
    let asking = true;
    const exporting = (async () => {
      while (asking) {
        const start = performance.now();
        const file = await page.request.get(`/api/actions/export?tab=done&type=${kind}`);
        expect(file.status()).toBe(200);
        expect((await file.body()).length).toBeGreaterThan(100_000);
        files.push(performance.now() - start);
      }
    })();
    const meanwhile = await askAll(page, (i) => `/api/actions?tab=${['overdue', 'open', 'waiting', 'done'][i % 4]!}`);
    asking = false;
    await exporting;
    report(`Actions while a file of ${counts.done} is made (${kind})`, meanwhile, 50);
    expect(percentile(meanwhile, 95)).toBeLessThanOrEqual(50);
    report(`The file (${kind})`, files, 5_000);
    expect(percentile(files, 95)).toBeLessThanOrEqual(5_000);
  }

  const own = (await (await page.request.get('/api/actions/mine')).json()) as ActionDetail[];
  const kept = await askAll(page, () => '/api/actions/mine');
  report(`The ${own.length} open actions that a phone keeps`, kept, 50);
  expect(percentile(kept, 95)).toBeLessThanOrEqual(50);

  await (await context.newCDPSession(page)).send('Emulation.setCPUThrottlingRate', { rate: 4 });
  const opening: number[] = [];
  // Today lists late actions too, so the list is known by its own buttons.
  for (let i = 0; i < 10; i++) {
    opening.push(await clickAndTime(page, 'nav a[href="/actions"]', 'body:has([aria-label="Show"]) main a[href^="/actions/"]'));
    await page.getByRole('link', { name: 'Today', exact: true }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible();
  }
  report('Open the list of actions', opening, 500);
  expect(percentile(opening, 95)).toBeLessThanOrEqual(500);
});

test('lists 5,000 sites quickly, and opens the list to start an audit at one', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  const { tagCategories } = (await (await page.request.get('/api/setup')).json()) as SetUp;
  const tags = tagCategories.flatMap((category) => category.tags.map((tag) => tag.id));
  const sites = await askAll(page, (i) => {
    const tag = `tag=${tags[i % tags.length]}`;
    return `/api/setup/sites?${['page=0', `page=${i}`, 'search=bridge+street', tag, `search=street+1&${tag}`][i % 5]!}`;
  });
  report('List of 5,000 sites, with search and tag', sites, 50);
  expect(percentile(sites, 95)).toBeLessThanOrEqual(50);
  const setUp = await askAll(page, () => '/api/setup');
  report('Departments, fixers and tags of 5,000 sites', setUp, 50);
  expect(percentile(setUp, 95)).toBeLessThanOrEqual(50);
  // Not a list with pages: it holds every site, for a phone with no signal.
  const start = await page.request.get('/api/bootstrap');
  const { sites: all } = (await start.json()) as Bootstrap;
  expect(all.length).toBeGreaterThanOrEqual(5000);
  const wire = await page.evaluate(async () => {
    const { url } = await fetch('/api/bootstrap', { cache: 'reload' }).then(async (r) => (await r.arrayBuffer(), r));
    return (performance.getEntriesByName(url).at(-1) as PerformanceResourceTiming).encodedBodySize;
  });
  const size = (bytes: number) => `${Math.round(bytes / 1024)} KB`;
  expect(wire).toBeLessThan((await start.body()).length / 4);
  report(`Start-up data with ${all.length} sites, ${size((await start.body()).length)}, ${size(wire)} over the wire`, await askAll(page, () => '/api/bootstrap'), 200);

  const cdp = await context.newCDPSession(page);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate: 4 });
  const opening: number[] = [];
  for (let i = 0; i < 5; i++) {
    await page.goto('/');
    await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
    opening.push(await clickAndTime(page, 'a[href="/start"]', '[aria-label="Site"] button'));
  }
  report('Open the sites to start an audit', opening, 500);
  expect(percentile(opening, 95)).toBeLessThanOrEqual(500);
});

// The heaviest report the app is made for, sent as a phone sends it: one thing after the other, except for the four
// largest photos, which come from four phones at once.
test('takes in large photos while it lists audits, and makes a PDF with 30 photos', async ({ page, baseURL }) => {
  test.setTimeout(60_000);
  await page.goto('/');
  await signIn(page);
  const get = async <T>(path: string) => (await (await page.request.get(path)).json()) as T;
  const put = async (path: string, data: unknown, headers = {}) => {
    const response = await page.request.put(path, { data, headers: { Origin: baseURL!, ...headers } });
    expect(response.ok(), `${path}: ${response.status()}`).toBe(true);
  };
  const { checklists, sites } = await get<Bootstrap>('/api/bootstrap');
  const { id: auditorId } = await get<Me>('/api/me');
  const { versionId, content } = checklists.find(({ name }) => name === 'Hundred questions')!;
  const questions = content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions));
  const auditId = newId();
  const now = new Date().toISOString();
  await put(`/api/audits/${auditId}`, { checklistVersionId: versionId, siteId: sites[0]!.id, auditorId, date: now.slice(0, 10), startedAt: now, rev: 1 } satisfies AuditDetails);
  for (const [i, { id, answers }] of questions.entries()) {
    await put(`/api/audits/${auditId}/answers/${id}`, { value: answers[i < 30 ? 1 : 0]!.id, comment: i < 30 ? 'Not in order, see the photo.' : '', rev: 1 });
  }

  const files: Finish['files'] = {};
  const photos: { id: string; body: Buffer; sha256: string }[] = [];
  for (let i = 0; i < 30; i++) {
    const [width, height] = i < 4 ? [4000, 3000] : [2048, 1536];
    const body = await fridge(page, `No. ${i + 1}`, width, height);
    const [id, sha256] = [newId(), createHash('sha256').update(body).digest('hex')];
    const details: FileDetails = { auditId, questionId: questions[i]!.id, kind: 'photo', name: `No ${i + 1}.jpg`, size: body.length, sha256, width, height, marks: [], takenAt: now, rev: 1 };
    await put(`/api/files/${id}`, details);
    files[id] = { rev: 1, sha256 };
    photos.push({ id, body, sha256 });
  }
  const send = ({ id, body, sha256 }: (typeof photos)[number]) => put(`/api/files/${id}/content`, body, { 'Content-Type': 'application/octet-stream', 'X-Content-Sha256': sha256 });
  let left = 4;
  const heavy = photos.slice(0, 4).map((photo) => send(photo).then(() => left--));
  const during: number[] = [];
  while (left > 0) during.push(...(await askForLists(page)));
  await Promise.all(heavy);
  report(`List of audits while 4 photos of 12 MP are taken in (${during.length} lists)`, during, 50);
  expect(percentile(during, 95)).toBeLessThanOrEqual(50);
  for (const photo of photos.slice(4)) await send(photo);

  const finish: Finish = {
    answers: Object.fromEntries(questions.map(({ id }) => [id, 1])),
    actions: {},
    files,
    summary: 'Thirty points are not in order.',
    signature: { strokes: [], name: 'Amara Osei', signedAt: now },
    finishedAt: now,
    score: 70,
    result: 'failed',
  };
  const start = performance.now();
  await put(`/api/audits/${auditId}/finish`, finish);
  const address = `/api/audits/${auditId}/report.pdf`;
  await expect.poll(async () => (await page.request.get(address)).status(), { intervals: [100], timeout: 15_000 }).toBe(200);
  const took = performance.now() - start;
  const pdf = await (await page.request.get(address)).body();
  report(`PDF of 100 questions with 30 photos, ${(pdf.length / 2 ** 20).toFixed(1)} MB`, [took], 10_000);
  expect(took).toBeLessThanOrEqual(10_000);
  expect(pdf.length).toBeLessThanOrEqual(15 * 2 ** 20);
  const pages = pdfText(pdf);
  const text = pages.join(' ');
  for (const number of [1, 15, 30]) expect(text).toMatch(new RegExp(` Question ${number} `));
  // Findings with one photo each: three to a page.
  expect(pages.some((page) => [1, 2, 3].every((number) => new RegExp(` Question ${number}\\b`).test(page)))).toBe(true);
  writeFileSync('e2e/shots/thirty-photos.pdf', pdf);

  // The same with large photos, made again for a design that somebody changed.
  const size = (photoSize: ReportDesign['photoSize']) => put(`/api/checklists/${checklists.find(({ name }) => name === 'Hundred questions')!.id}/design`, { ...usualDesign, photoSize });
  await size('large');
  const again = performance.now();
  await put(`/api/audits/${auditId}/rebuilt`, undefined);
  await expect.poll(async () => (await page.request.get(address)).status(), { intervals: [100], timeout: 15_000 }).toBe(200);
  const tookLarge = performance.now() - again;
  await size('medium');
  const big = await (await page.request.get(address)).body();
  report(`The same with large photos, ${(big.length / 2 ** 20).toFixed(1)} MB`, [tookLarge], 10_000);
  expect(tookLarge).toBeLessThanOrEqual(10_000);
  expect(big.length).toBeLessThanOrEqual(15 * 2 ** 20);
  expect(pdfText(big).length).toBeGreaterThan(pages.length);
  writeFileSync('e2e/shots/thirty-photos-large.pdf', big);
});

test('lists 200 schedules with a year behind them quickly, and opens one of 200 planned audits', async ({ page, context }) => {
  await page.goto('/');
  await signIn(page);
  const { occurrences, sites } = (await (await page.request.get('/api/bootstrap')).json()) as Bootstrap;
  expect(occurrences.length).toBeGreaterThanOrEqual(200);
  const { total, schedules } = (await (await page.request.get('/api/schedules')).json()) as ScheduleList;
  expect(total).toBeGreaterThanOrEqual(200);
  const lists = await askAll(page, (i) => `/api/schedules?${['page=0', `page=${i % 4}`, 'search=round+1', 'search=street+weekly', 'stopped=true'][i % 5]!}`);
  report(`List of ${total} schedules`, lists, 50);
  expect(percentile(lists, 95)).toBeLessThanOrEqual(50);
  const me = (await (await page.request.get('/api/me')).json()) as Me;
  const week = (await (await page.request.get('/api/schedule/week')).json()) as ScheduleWeek;
  expect(week.total).toBeGreaterThanOrEqual(200);
  const narrowed = ['', `page=${Math.floor((week.total - 1) / 50)}`, 'search=mill', `person=${me.id}`, 'state=late', 'state=late&page=2'];
  const weeks = await askAll(page, (i) => `/api/schedule/week?from=${dayAfter(week.from, (i % 9) * -7)}&${narrowed[i % narrowed.length]!}`);
  report(`A week at ${week.total} sites`, weeks, 50);
  expect(percentile(weeks, 95)).toBeLessThanOrEqual(50);
  const views = await askAll(page, (i) => `/api/schedules/${schedules[i % schedules.length]!.id}`);
  report('One schedule', views, 50);
  expect(percentile(views, 95)).toBeLessThanOrEqual(50);
  // What the form asks while somebody fills it in: a schedule every day at the 50 sites that have the most planned already.
  const busy = [...new Set([...occurrences.map(({ siteId }) => siteId), ...sites.map(({ id }) => id)])].slice(0, 50);
  const day = new Date(Date.now() + 86_400_000).toISOString().slice(0, 10);
  const { rule, ...draft } = newDraft(day, '17:00');
  const body = { ...changeOf({ ...draft, rule: { ...rule, frequency: 'daily' } }, '', 1), title: 'Daily check', checklistId: occurrences[0]!.checklistId, siteIds: busy, peopleIds: [me.id] };
  const looks = await page.evaluate(
    async ([path, body]) => {
      const times: number[] = [];
      for (let i = 0; i < 100; i++) {
        const start = performance.now();
        const response = await fetch(path!, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body });
        const { clashes } = (await response.json()) as { clashes: unknown[] };
        if (!clashes.length) throw new Error('no clashes');
        times.push(performance.now() - start);
      }
      return times;
    },
    [`/api/schedules/${newId()}/look`, JSON.stringify(body)],
  );
  report('Clashes of a schedule every day at 50 sites', looks, 100);
  expect(percentile(looks, 95)).toBeLessThanOrEqual(100);

  await (await context.newCDPSession(page)).send('Emulation.setCPUThrottlingRate', { rate: 4 });
  const [today, one]: number[][] = [[], []];
  for (let i = 0; i < 10; i++) {
    await page.getByRole('link', { name: 'Audits', exact: true }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Audits' })).toBeVisible();
    today!.push(await clickAndTime(page, 'nav a[href="/"]', 'main a[href^="/start/"]'));
    one!.push(await clickAndTime(page, 'main a[href^="/start/"]', 'main dl'));
    await page.goBack();
  }
  report(`Open Today with ${occurrences.length} planned audits`, today!, 500);
  report('Open a planned audit', one!, 500);
  expect(Math.max(...today!, ...one!)).toBeLessThanOrEqual(500);
});

test('gives the figures and the photos of 2,000 audits quickly', async ({ page }) => {
  test.setTimeout(60_000);
  await page.goto('/');
  await signIn(page);
  for (const [name, path] of await figuresOf(page)) {
    const times = await askAll(page, path);
    report(name, times, limitOf(name));
    expect.soft(percentile(times, 95), name).toBeLessThanOrEqual(limitOf(name));
  }
});

test('lists the messages and the emails that failed quickly', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  for (const [name, path] of await messagesOf(page)) {
    const times = await askAll(page, path);
    report(name, times, 50);
    expect.soft(percentile(times, 95), name).toBeLessThanOrEqual(50);
  }
});

test('scrolls through 5,000 photos without a jump, and keeps only a few of them in the page', async ({ page, context }) => {
  test.setTimeout(120_000);
  await page.goto('/');
  await signIn(page);
  await page.goto('/photos');
  const tiles = page.getByRole('main').getByRole('listitem');
  await expect(tiles.first()).toBeVisible();
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
    await expect.poll(() => page.locator('main img').evaluateAll((all) => all.every((image) => (image as HTMLImageElement).complete && (image as HTMLImageElement).naturalWidth > 0))).toBe(true);
    await page.screenshot({ path: `e2e/shots/photos-much-${width}.png` });
  }
  const cdp = await context.newCDPSession(page);
  await cdp.send('Performance.enable');
  const memory = async () => {
    await cdp.send('HeapProfiler.collectGarbage');
    const { metrics } = await cdp.send('Performance.getMetrics');
    return metrics.find(({ name }) => name === 'JSHeapUsedSize')!.value / 2 ** 20;
  };
  // Goes down a screen at a time until so many photos were seen, and gives how many were in the page at most, how long
  // each step took, and the photos that were not where they had been.
  const goDown = (until: number) =>
    page.evaluate(async (until) => {
      const all = ((window as unknown as { places?: Map<string, number> }).places ??= new Map<string, number>());
      const drawn = () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
      const [moved, times]: [string[], number[]] = [[], []];
      let most = 0;
      while (all.size < until) {
        const start = performance.now();
        scrollBy(0, innerHeight);
        await drawn();
        times.push(performance.now() - start);
        const now = document.querySelectorAll<HTMLElement>('[id^="photo-"]');
        most = Math.max(most, now.length);
        for (const one of now) {
          const top = Math.round(one.getBoundingClientRect().top + scrollY);
          if (Math.abs((all.get(one.id) ?? top) - top) > 1) moved.push(one.id);
          all.set(one.id, top);
        }
      }
      return { moved, times, most };
    }, until);
  const before = await goDown(1_000);
  const early = await memory();
  const after = await goDown(5_000);
  const late = await memory();
  console.log(`Photos in the page: at most ${Math.max(before.most, after.most)}. Memory: ${early.toFixed(1)} MB after 1,000 photos, ${late.toFixed(1)} MB after 5,000`);
  expect([...before.moved, ...after.moved]).toEqual([]);
  expect(Math.max(before.most, after.most)).toBeLessThanOrEqual(60);
  // The words of the photos stay, 1 KB or so for each. The pictures do not.
  expect(late - early).toBeLessThan(12);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate: 4 });
  const { times } = await goDown(5_200);
  report('A screen further in the photos', times, 100);
  expect(percentile(times, 95)).toBeLessThanOrEqual(100);
  await cdp.send('Emulation.setCPUThrottlingRate', { rate: 1 });

  // The last one that was open gets the focus where the list was.
  const shown = tiles.filter({ visible: true }).nth(10).getByRole('button');
  await shown.scrollIntoViewIfNeeded();
  const id = await shown.getAttribute('id');
  const at = await page.evaluate(() => scrollY);
  await shown.click();
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.locator(`[id="${id}"]`)).toBeFocused();
  expect(await page.evaluate(() => scrollY)).toBe(at);
});

// What somebody with a smaller scope asks for is looked for in the same 5,000 sites, 2,000 audits and 20,000 actions.
test('is as quick for people who have 60 sites, or one department', async ({ page, browser, baseURL }) => {
  test.setTimeout(60_000);
  await page.goto('/');
  await signIn(page);
  const { roles, departments } = await get<PeopleSetUp>(page, '/api/people/set-up');
  const admin = roles.find(({ type, name }) => type === 'admin' && name === 'Admin')!;
  const { sites } = await get<ActionChoices>(page, '/api/actions/choices');
  // Some of the 60 have audits planned, and the others have audits done.
  const planned = (await get<ScheduleWeek>(page, '/api/schedule/week')).sites.slice(0, 25).map(({ id }) => id);
  const done = sites.map(({ id }) => id).filter((id) => !planned.includes(id));
  const [ruleId, roleId] = [newId(), newId()];
  await put(page, `/api/access-rules/${ruleId}`, { name: 'One department', kind: 'places', parts: [], permissions: [], departmentIds: [departments[0]!.id], siteIds: [], checklistIds: [], rev: 1 } satisfies SaveRule);
  await put(page, `/api/roles/${roleId}`, { name: 'Admin of one department', type: 'admin', description: '', ruleIds: [...admin.ruleIds, ruleId], rev: 1 } satisfies SaveRole);
  const people = [
    { who: '60 sites', email: 'sixty@northside.example', roleId: admin.id, siteIds: [...planned, ...done.slice(0, 35)] },
    { who: 'a department', email: 'department@northside.example', roleId, siteIds: [] },
  ];
  const [first, own] = ['nine wet stones by the quay', 'four slow trains in the rain'];
  for (const { who, email, ...has } of people) {
    await put(page, `/api/people/${newId()}`, {
      ...{ firstName: 'Sam', lastName: 'Reed', email, jobTitle: '', shortName: 'SR', timeZone: 'Europe/London', checklistIds: [], tagIds: [], fixer: false, keepsAudits: false, needsApproval: false },
      ...has,
      parts: ['app', 'web', 'results'],
      rev: 1,
      password: first,
      welcome: false,
    } satisfies SavePerson);
    const context = await browser.newContext({ baseURL: baseURL! });
    const theirs = await context.newPage();
    await theirs.goto('/');
    await signIn(theirs, email, first);
    await put(theirs, '/api/me/password', { old: first, password: own });
    const { all: total } = await get<AuditList>(theirs, '/api/audits');
    expect(total).toBeGreaterThanOrEqual(100);
    expect(total).toBeLessThan(2000);
    const { counts } = await get<ActionList>(theirs, '/api/actions?tab=open');
    expect(counts.done).toBeGreaterThanOrEqual(500);
    const theirSites = (await get<Bootstrap>(theirs, '/api/bootstrap')).sites;
    const week = await get<ScheduleWeek>(theirs, '/api/schedule/week');
    expect(week.total).toBeGreaterThan(0);
    const what: [string, Parameters<typeof askAll>[1]][] = [
      ['Who is signed in', () => '/api/me'],
      [`${total} audits`, [...(await pagesOf(theirs, '', 2)), '/api/audits?search=mill+road', ...(await pagesOf(theirs, 'status=finished', 3)).slice(-1), '/api/audits?search=amara+food']],
      ['Choices for audits', () => '/api/audits/choices'],
      [`${counts.open + counts.waiting + counts.done} actions`, (i) => `/api/actions?tab=${['overdue', 'open', 'waiting', 'done', 'all'][i % 5]!}&${['', 'search=point', 'search=no+such+thing', 'mine=1'][i % 4]!}`],
      ['Choices for actions', () => '/api/actions/choices'],
      [`A week at ${week.total} sites`, (i) => `/api/schedule/week?from=${dayAfter(week.from, (i % 9) * -7)}&${['', 'search=mill', 'state=late'][i % 3]!}`],
      ['Schedules', (i) => `/api/schedules?${['page=0', 'search=round+1', 'stopped=true'][i % 3]!}`],
      [`${theirSites.length} sites`, (i) => `/api/setup/sites?${['page=0', 'page=1', 'search=bridge+street'][i % 3]!}`],
      ['Choices in the forms for people', () => '/api/people/set-up'],
      ['Start-up data', () => '/api/bootstrap'],
      ...(await figuresOf(theirs)),
      ...(await messagesOf(theirs)),
    ];
    for (const [name, path] of what) {
      const times = await askAll(theirs, path);
      report(`For ${who}: ${name}`, times, limitOf(name));
      expect.soft(percentile(times, 95), name).toBeLessThanOrEqual(limitOf(name));
    }
    await context.close();
  }
});

// The app as it is opened from the home screen: the browser starts, and everything comes from the phone.
test('opens the installed app again quickly, with a month of audits on the phone', async ({ playwright, baseURL, viewport, userAgent, hasTouch, isMobile, deviceScaleFactor, locale }) => {
  test.setTimeout(60_000);
  const phone = new Phone(playwright.chromium, { baseURL, viewport, userAgent, hasTouch, isMobile, deviceScaleFactor, locale });
  try {
    let page = await phone.open();
    await signIn(page);
    await installed(page);
    await startAudit(page, 'Opening checks');
    await answer(page, 1, 12, 'Pass');
    await page.getByRole('link', { name: 'Go to sign off' }).click();
    await sign(page);
    await page.getByRole('link', { name: 'Continue to review' }).click();
    await markFinished(page);
    await expect.poll(() => kept(page, 'outbox', 'reports')).toEqual([0, 1]);
    // The same audit 60 times, as if they were done here and sent.
    await page.evaluate(async () => {
      const { name } = (await indexedDB.databases()).find(({ name }) => name?.startsWith('audit-'))!;
      const db = await new Promise<IDBDatabase>((done) => (indexedDB.open(name!).onsuccess = (e) => done((e.target as IDBOpenDBRequest).result)));
      const change = db.transaction(['audits', 'answers', 'reports', 'rows'], 'readwrite');
      const done = new Promise((done) => (change.oncomplete = done));
      const ids = Array.from({ length: 60 }, () => crypto.randomUUID());
      for (const table of change.objectStoreNames) {
        const store = change.objectStore(table);
        store.getAll().onsuccess = (e) => {
          const all = (e.target as IDBRequest<Record<string, unknown>[]>).result;
          const own = table === 'rows' ? all.slice(0, 1) : all;
          for (const id of ids) for (const row of own) store.put({ ...row, ...(table === 'answers' ? { auditId: id } : { id }) });
        };
      }
      await done;
      db.close();
    });
    expect(await kept(page, 'audits', 'answers')).toEqual([61, 732]);

    const times: number[] = [];
    for (let i = 0; i < 5; i++) {
      await phone.close();
      page = await phone.open('about:blank');
      const cdp = await page.context().newCDPSession(page);
      await cdp.send('Emulation.setCPUThrottlingRate', { rate: 4 });
      await page.goto('/', { waitUntil: 'commit' });
      times.push(
        await page.evaluate(
          () =>
            new Promise<number>((done) => {
              const look = () => {
                if (!document.querySelector('main a[href^="/audits/"]')) return void requestAnimationFrame(look);
                requestAnimationFrame(() => setTimeout(() => done(performance.now())));
              };
              look();
            }),
        ),
      );
    }
    report('Open the installed app again', times, 1500);
    expect(Math.max(...times)).toBeLessThanOrEqual(1500);
    expect(phone.errors).toEqual([]);
  } finally {
    await phone.close();
  }
});
