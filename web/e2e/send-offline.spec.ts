import type { Page } from '@playwright/test';
import type { SendList } from '../src/api/types';
import { answer, expect, idOf, sign, signIn, startAudit } from './app';
import { mailFiles } from './mail';
import { pdfText } from './pdf';
import { installed, kept, test } from './phone';

// The report by email from a phone that has no signal, is closed half way or is not heard, with a server and a
// browser for each test. The server has no mail server, unless a test says so, and keeps each email as a file.

const day = 86_400_000;
const today = (page: Page) => page.getByRole('heading', { level: 1, name: 'Today' });
const sendsOf = async (page: Page, id: string) => ((await (await page.request.get(`/api/audits/${id}/sends`)).json()) as SendList).sends;
const emails = (page: Page) => page.getByRole('region', { name: 'Report by email' });

// Does an audit and finishes it, up to the screen that sends its report.
async function done(page: Page): Promise<string> {
  await startAudit(page, 'Opening checks');
  const id = idOf(page);
  await answer(page, 1, 12, 'Pass');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await page.getByRole('button', { name: 'Mark as finished' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Send report' })).toBeVisible();
  return id;
}

async function send(page: Page, subject: string) {
  await page.getByLabel('Subject').fill(subject);
  await page.getByRole('button', { name: 'Send to 2 people' }).click();
  await expect(page).toHaveURL(/\/report$/);
}

test('sends the report that was asked for with no signal, after the app was closed', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  await phone.close();
  await server.stop();
  page = await phone.open();
  const id = await done(page);
  await expect(page.getByText('You are offline. The report goes out when you reconnect.')).toBeVisible();
  await page.getByLabel('Message').fill('Hello,\nall is well.');
  await send(page, 'Sent with no signal');
  await expect(emails(page)).toContainText('Waiting to send');
  await expect(emails(page)).toContainText('tom@northside.example');
  expect(await kept(page, 'sends')).toEqual([1]);
  await phone.close();

  // The server stores that the audit is finished, and the phone does not hear of it.
  await server.start();
  const stored = server.next(/^PUT .*\/finish$/, 'no reply');
  page = await phone.open();
  await stored;
  expect(server.taken(/^PUT .*\/sends\//)).toBe(0);
  await phone.close();

  // This time it hears of it, and is closed while the email leaves.
  const leaving = server.next(/^PUT .*\/sends\//, 'stuck');
  page = await phone.open();
  await leaving;
  expect(await kept(page, 'outbox', 'sends')).toEqual([1, 1]);
  await phone.close();
  expect(server.taken(/^PUT .*\/sends\//)).toBe(0);

  page = await phone.open(`/audits/${id}/report`);
  await expect(emails(page)).toContainText('Saved as a file');
  await expect(emails(page)).toContainText('No mail server was set up, so nobody got this email.');
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  expect(server.taken(/^PUT .*\/finish$/)).toBe(2);
  expect(server.taken(/^PUT .*\/sends\//)).toBe(1);
  const [mail, ...more] = mailFiles(server.folder);
  expect(more).toEqual([]);
  expect(mail!.head).toContain('Subject: Sent with no signal');
  expect(mail!.head).toMatch(/^To: <?tom@northside\.example>?$/m);
  expect(mail!.head).toMatch(/^Cc: <?office@northside\.example>?$/m);
  expect(mail!.text.replaceAll('\r', '')).toContain('Hello,\nall is well.');
  expect(pdfText(mail!.pdf!).join(' ')).toContain('Opening checks');
});

test('sends one email when the phone does not hear that the server has it', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  const id = await done(page);
  const stored = server.next(/^PUT .*\/sends\//, 'no reply');
  await send(page, 'Not heard');
  await stored;
  await phone.close();
  page = await phone.open(`/audits/${id}/report`);
  await expect(emails(page)).toContainText('Saved as a file');
  await expect.poll(() => kept(page, 'outbox', 'sends')).toEqual([0, 1]);
  expect(server.taken(/^PUT .*\/sends\//)).toBe(2);
  expect(await sendsOf(page, id)).toHaveLength(1);
  expect(mailFiles(server.folder)).toHaveLength(1);
});

test('keeps an email that waits for as long as it takes, also after its audit was sent', async ({ server, phone }) => {
  let page = await phone.open();
  await signIn(page);
  await installed(page);
  const id = await done(page);
  await expect.poll(() => kept(page, 'outbox', 'reports')).toEqual([0, 1]);
  await server.stop();
  await send(page, 'After a month');
  await expect(emails(page)).toContainText('Waiting to send');
  const all = ['outbox', 'sends', 'audits', 'answers', 'reports'];
  expect(await kept(page, ...all)).toEqual([1, 1, 1, 12, 1]);
  for (const days of [31, 5000]) {
    await phone.close();
    phone.now = new Date(Date.now() + days * day);
    page = await phone.open();
    await expect(today(page)).toBeVisible();
    // The clean-up runs a while after the app opened.
    await page.clock.fastForward(11_000);
    await page.clock.fastForward(1000);
    expect(await kept(page, 'outbox', 'sends')).toEqual([1, 1]);
  }
  await phone.close();
  phone.now = null;
  await server.start();
  page = await phone.open(`/audits/${id}/report`);
  await expect(emails(page)).toContainText('Saved as a file');
  expect(mailFiles(server.folder).map(({ head }) => /^Subject: (.*)$/m.exec(head)![1])).toEqual(['After a month']);

  // Nothing waits any more, so after a month it goes with its audit.
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  await phone.close();
  phone.now = new Date(Date.now() + 31 * day);
  page = await phone.open();
  await expect(today(page)).toBeVisible();
  await page.clock.fastForward(11_000);
  await expect.poll(() => kept(page, ...all)).toEqual([0, 0, 0, 0, 0]);
});

test('keeps an email that the server refuses, with the reason, until the person decides', async ({ server, phone }) => {
  const page = await phone.open();
  await signIn(page);
  const id = await done(page);
  const refusal = server.next(/^PUT .*\/sends\//, { status: 422, message: 'This email does not fit.' }, 2);
  await send(page, 'Refused');
  const refused = page.getByRole('region', { name: 'Could not be sent' });
  await expect(refused).toContainText('The email "Refused" to 2 people. It is still on this phone.');
  await expect(refused).toContainText('This email does not fit.');
  await page.reload();
  await refused.getByRole('button', { name: 'Try again' }).click();
  await refusal;
  await expect(refused).toContainText('This email does not fit.');
  await refused.getByRole('button', { name: 'Try again' }).click();
  await expect(refused).toHaveCount(0);
  await expect(emails(page)).toContainText('Saved as a file');

  void server.next(/^PUT .*\/sends\//, { status: 422, message: 'This email does not fit.' });
  await page.getByRole('link', { name: 'Send by email' }).click();
  await send(page, 'Not wanted');
  await refused.getByRole('button', { name: 'Do not send it' }).click();
  await expect(refused).toHaveCount(0);
  expect(await kept(page, 'outbox')).toEqual([0]);
  expect((await sendsOf(page, id)).map(({ subject }) => subject)).toEqual(['Refused']);
});

test('sends again with no signal, once, and only to the person that it did not reach', async ({ server, phone, mail }) => {
  mail.refuses.add('office@northside.example');
  const page = await phone.open();
  await signIn(page);
  await installed(page);
  const saved = await page.request.put('/api/connections/mail', { data: mail.settings, headers: { Origin: server.url } });
  expect(saved.status()).toBe(200);
  const id = await done(page);
  await send(page, 'For two');
  await expect(emails(page)).toContainText('Not sent to 1 of 2');
  await expect(emails(page)).toContainText('tom@northside.example, sent');
  expect(mail.took.map(({ to }) => to)).toEqual([['tom@northside.example']]);

  await server.stop();
  const again = page.getByRole('button', { name: 'Send again to office@northside.example' });
  await again.dblclick();
  await expect(again).toHaveCount(0);
  await expect(emails(page).getByRole('listitem').first()).toContainText('Waiting to send');
  mail.refuses.clear();
  await server.start();
  await page.evaluate(() => dispatchEvent(new Event('online')) as unknown as void);
  await expect(emails(page).getByRole('listitem').first()).toContainText('Sent');
  expect(mail.took.map(({ to }) => to)).toEqual([['tom@northside.example'], ['office@northside.example']]);
  expect(await sendsOf(page, id)).toHaveLength(2);
  await expect(page.getByRole('button', { name: /^Send again/ })).toHaveCount(0);
});
