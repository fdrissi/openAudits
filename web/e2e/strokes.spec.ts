import type { Locator, Page } from '@playwright/test';
import type { AuditReport, Me } from '../src/api/types';
import { answer, expect, expectNoSidewaysScroll, idOf, question, sign, signIn, startAudit } from './app';
import { finishAudit, rule } from './approving';
import { addChecklist, ask, contentOf } from './checklists';
import { get } from './given';
import { names } from './looking';
import { test } from './phone';
import { addPhotos, fridge } from './pictures';

// Signing and drawing as fast as a hand does it, so that everything comes before the page is drawn again.

type Spot = [x: number, y: number];

const tooLittle = 'Draw your signature, a dot is not enough.';
const loop: Spot[] = [[0.2, 0.6], [0.3, 0.2], [0.4, 0.7], [0.5, 0.3], [0.6, 0.6], [0.8, 0.4]];
const tail: Spot[] = [[0.3, 0.8], [0.5, 0.85], [0.7, 0.8]];
const dot: Spot[] = [[0.5, 0.5]];

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true });
const pad = (page: Page, name = 'Signature box') => page.getByRole('img', { name, exact: true });

// Sends whole strokes in one go: down at the first place, a move to each other one, and up at the last, which no move
// has been to. other is a second finger that comes down, moves and leaves in the middle of each stroke. cancelled is
// what the browser says when it takes the finger away, with no place.
async function quick(on: Locator, strokes: Spot[][], { other = false, cancelled = false } = {}) {
  await on.scrollIntoViewIfNeeded();
  await on.evaluate(
    (element, { strokes, other, cancelled }) => {
      const { left, top, width, height } = element.getBoundingClientRect();
      // The browser only knows the fingers that are really there.
      element.setPointerCapture = () => {};
      const send = (type: string, [x, y]: number[], more: PointerEventInit = {}) =>
        element.dispatchEvent(new PointerEvent(`pointer${type}`, { bubbles: true, pointerId: 7, isPrimary: true, clientX: left + width * x!, clientY: top + height * y!, ...more }));
      for (const stroke of strokes) {
        send('down', stroke[0]!);
        stroke.slice(1, -1).forEach((spot, i) => {
          if (other && i === 1) for (const type of ['down', 'move', 'up']) send(type, [0.05, 0.05], { pointerId: 8, isPrimary: false });
          send('move', spot);
        });
        if (cancelled) send('cancel', [0, 0], { clientX: 0, clientY: 0 });
        else send('up', stroke.at(-1)!);
      }
    },
    { strokes, other, cancelled },
  );
}

// The same with the real mouse, without waiting for the page in between. The browser may join the moves of one moment.
async function flick(page: Page, on: Locator, stroke: Spot[], browserName: string) {
  await on.scrollIntoViewIfNeeded();
  const { x: left, y: top, width, height } = (await on.boundingBox())!;
  const at = ([x, y]: Spot) => ({ x: left + width * x, y: top + height * y });
  const [first, last] = [at(stroke[0]!), at(stroke.at(-1)!)];
  await page.mouse.move(first.x, first.y);
  if (browserName !== 'chromium') {
    await Promise.all([page.mouse.down(), ...stroke.slice(1).map(at).map(({ x, y }) => page.mouse.move(x, y)), page.mouse.up()]);
    return;
  }
  // Playwright's own mouse mixes up the order here when nobody waits for it.
  const browser = await page.context().newCDPSession(page);
  const send = (type: 'mousePressed' | 'mouseMoved' | 'mouseReleased', spot: { x: number; y: number }) =>
    browser.send('Input.dispatchMouseEvent', { type, ...spot, button: 'left', buttons: type === 'mouseReleased' ? 0 : 1, clickCount: 1 });
  await Promise.all([send('mousePressed', first), ...stroke.slice(1).map((spot) => send('mouseMoved', at(spot))), send('mouseReleased', last)]);
}

// The strokes on the screen, in parts of the box.
const inkOf = (on: Locator) =>
  on.locator('path').evaluateAll((paths) =>
    paths
      .slice(1)
      .flatMap((path) => path.getAttribute('d')!.split('M').slice(1))
      .map((stroke) => stroke.split('L')[1]!.split(' ').slice(1).map((point) => point.split(',').map(Number)))
      .map((points) => points.map(([x, y]) => [Math.round((x! / 356) * 100) / 100, Math.round((y! / 132) * 100) / 100])),
  );

async function toSignatureQuestion(page: Page) {
  await signIn(page);
  await addChecklist(page, 'Handover', contentOf(['Keys', ask('Signature of whoever takes the keys', { type: 'signature' })]));
  await page.reload();
  await startAudit(page, 'Handover');
  const id = idOf(page);
  await expect.poll(async () => (await page.request.get(`/api/audits/${id}`)).status()).toBe(200);
  return id;
}

const answered = async (page: Page, id: string) => {
  const value = (await get<AuditReport>(page, `/api/audits/${id}`)).answers[0]?.value;
  return typeof value === 'string' ? (JSON.parse(value) as number[][][]).map((stroke) => stroke.length) : null;
};

test('a signature question keeps every point of quick strokes', async ({ phone }) => {
  const page = await phone.open('/');
  const id = await toSignatureQuestion(page);
  await quick(pad(page), [loop]);
  await expect.poll(() => inkOf(pad(page))).toEqual([loop]);
  await expect.poll(() => answered(page, id)).toEqual([6]);
  // Three more before the first of them is saved.
  await quick(pad(page), [tail, loop, tail]);
  await expect.poll(() => inkOf(pad(page))).toEqual([loop, tail, loop, tail]);
  await expect.poll(() => answered(page, id)).toEqual([6, 3, 6, 3]);
  await page.reload();
  await expect.poll(() => inkOf(pad(page))).toEqual([loop, tail, loop, tail]);
});

test('a signature question takes a quick stroke of the mouse, to its very end', async ({ phone, browserName }) => {
  const page = await phone.open('/');
  const id = await toSignatureQuestion(page);
  await flick(page, pad(page), loop, browserName);
  await expect.poll(async () => (await inkOf(pad(page)))[0]?.at(-1)).toEqual(loop.at(-1)!.map((part) => expect.closeTo(part, 1)));
  await expect.poll(() => answered(page, id)).toHaveLength(1);
});

test('a signature question says that a dot is not enough, and keeps it for the line that comes', async ({ phone, browserName }) => {
  const page = await phone.open('/');
  const id = await toSignatureQuestion(page);
  const note = question(page, 1).getByText(tooLittle);
  await expect(button(page, 'Clear')).toBeDisabled();
  await quick(pad(page), [dot]);
  await expect(note).toBeVisible();
  await expect.poll(() => inkOf(pad(page))).toEqual([dot]);
  await expectNoSidewaysScroll(page);
  if (browserName === 'chromium') expect(await names(page)).toEqual([]);
  expect(await answered(page, id)).toBeNull();

  await button(page, 'Clear').click();
  await expect(note).toBeHidden();
  await expect(question(page, 1).getByText('Sign here')).toBeVisible();
  await expect(button(page, 'Clear')).toBeDisabled();

  await quick(pad(page), [dot, dot]);
  await expect(note).toBeVisible();
  await quick(pad(page), [loop]);
  await expect(note).toBeHidden();
  await expect.poll(() => answered(page, id)).toEqual([1, 1, 6]);
  await expect.poll(() => inkOf(pad(page))).toEqual([dot, dot, loop]);
  await button(page, 'Clear').click();
  await expect(question(page, 1).getByText('Sign here')).toBeVisible();
  await expect.poll(() => answered(page, id)).toBeNull();
});

test('a second finger does not touch the line of the first', async ({ phone }) => {
  const page = await phone.open('/');
  const id = await toSignatureQuestion(page);
  await quick(pad(page), [loop], { other: true });
  await expect.poll(() => inkOf(pad(page))).toEqual([loop]);
  await expect.poll(() => answered(page, id)).toEqual([6]);
  // What was drawn stays when the browser takes the first finger away.
  await quick(pad(page), [loop], { cancelled: true });
  await expect.poll(() => inkOf(pad(page))).toEqual([loop, loop.slice(0, -1)]);
});

test('the sign-off keeps quick strokes, and says that a dot is not enough', async ({ phone }) => {
  const page = await phone.open('/');
  await toSignatureQuestion(page);
  await sign(page);
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Sign off' })).toBeVisible();
  await quick(pad(page), [loop, tail, loop]);
  await expect.poll(() => inkOf(pad(page))).toEqual([loop, tail, loop]);
  await expect(page.getByRole('link', { name: 'Continue to review' })).toBeVisible();
  await page.reload();
  await expect.poll(() => inkOf(pad(page))).toEqual([loop, tail, loop]);

  await button(page, 'Clear').click();
  await expect(page.getByText('Sign here')).toBeVisible();
  await quick(pad(page), [dot]);
  await expect(page.getByText(tooLittle)).toBeVisible();
  await expect(button(page, 'Sign to continue')).toBeDisabled();
  await button(page, 'Clear').click();
  await expect(page.getByText(tooLittle)).toBeHidden();
  await expect(page.getByText('Sign here')).toBeVisible();
});

test('whoever approves and signs is told that a dot is not enough', async ({ phone, other, server }) => {
  server.makeAdmin('tom@northside.example');
  const page = await phone.open('/');
  await signIn(page);
  await rule(page, { signature: true }, 'Fire safety');
  await page.reload();
  await startAudit(page, 'Fire safety');
  await answer(page, 1, 10, 'Pass');
  const id = idOf(page);
  await finishAudit(page);
  await expect.poll(async () => (await get<AuditReport>(page, `/api/audits/${id}`)).status).toBe('waiting');
  const boss = await other.open('/');
  await signIn(boss, 'tom@northside.example');
  await boss.goto(`/audits/${id}/approve`);
  await quick(pad(boss), [dot]);
  await expect(boss.getByText(tooLittle)).toBeVisible();
  await quick(pad(boss), [loop]);
  await expect(boss.getByText(tooLittle)).toBeHidden();
  await expect.poll(() => inkOf(pad(boss))).toEqual([dot, loop]);
});

test('the saved signature in Settings keeps quick strokes, and says that a dot is not enough', async ({ phone }) => {
  const page = await phone.open('/');
  await signIn(page);
  await page.goto('/settings');
  const saved = pad(page, 'Saved signature');
  await quick(saved, [loop, tail]);
  await expect.poll(() => inkOf(saved)).toEqual([loop, tail]);
  await button(page, 'Clear').click();
  await quick(saved, [dot]);
  await expect(page.getByText(tooLittle)).toBeVisible();
  await expect(button(page, 'Save changes')).toBeHidden();
  await quick(saved, [tail]);
  await expect(page.getByText(tooLittle)).toBeHidden();
  await button(page, 'Save changes').click();
  await expect.poll(async () => (await get<Me>(page, '/api/me')).signature.map((stroke) => stroke.length)).toEqual([1, 3]);
});

for (const [tool, kind] of [['Pen', 'pen'], ['Arrow', 'arrow']] as const) {
  test(`a quick ${kind} on a photo goes to where the finger went`, async ({ phone, browserName }) => {
    const page = await phone.open('/');
    await signIn(page);
    await startAudit(page);
    const id = idOf(page);
    await question(page, 1).getByRole('button', { name: /^Comment on question 1/ }).click();
    await addPhotos(page, 1, { name: 'Fridge.jpg', body: await fridge(page, '8.4 °C', 1000, 1000) });
    await page.getByRole('button', { name: /^Photo 1 of question 1\b/ }).click();
    await page.getByRole('link', { name: 'Mark up' }).click();
    const photo = page.locator('[data-photo]');
    await expect(photo.getByRole('img')).toBeVisible();
    await button(page, tool).click();
    // Two before the page is drawn again, one with a second finger in it, and one with the real mouse.
    await quick(photo, [loop, tail]);
    await quick(photo, [loop], { other: true });
    await flick(page, photo, tail, browserName);
    await expect(photo.locator('path')).toHaveCount(4);
    await button(page, 'Attach to question 1').click();

    await expect.poll(async () => (await page.request.get(`/api/audits/${id}`)).status()).toBe(200);
    const file = async () => (await get<AuditReport>(page, `/api/audits/${id}`)).files?.[0];
    await expect.poll(async () => (await file())?.marks.length).toBe(4);
    const { width, height, marks } = (await file())!;
    const ends = (spots: Spot[]) => [spots[0]!, spots.at(-1)!];
    const inPhoto = (spots: Spot[]) => (kind === 'pen' ? spots : ends(spots)).map(([x, y]) => [expect.closeTo(x * width, -1), expect.closeTo(y * height, -1)]);
    expect(marks.map((mark) => mark.kind)).toEqual([kind, kind, kind, kind]);
    expect(marks.slice(0, 3).map(({ points }) => points)).toEqual([inPhoto(loop), inPhoto(tail), inPhoto(loop)]);
    // The browser may join moves of the real mouse. Where it began and ended stays.
    expect(ends(marks[3]!.points as Spot[])).toEqual(ends(tail).map(([x, y]) => [expect.closeTo(x * width, -1), expect.closeTo(y * height, -1)]));
  });
}
