import type { Page } from '@playwright/test';
import type { AuditReport, Content, SendList } from '../src/api/types';
import { expect, expectNoSidewaysScroll, idOf, markFinished, question, sharePdf, sign, signIn, startAudit } from './app';
import { addChecklist, ask, change, contentOf } from './checklists';
import { mailFiles } from './mail';
import { pdfText } from './pdf';
import { installed, test } from './phone';

// What a checklist made in the builder does in an audit, each time with a server and a browser of its own.

const press = (page: Page, number: number, name: string) => question(page, number).getByRole('button', { name, exact: true });

async function give(page: Page, number: number, name: string) {
  await press(page, number, name).click();
  await expect(press(page, number, name)).toHaveAttribute('aria-pressed', 'true');
}

const reportOf = async (page: Page, id: string) => (await (await page.request.get(`/api/audits/${id}`)).json()) as AuditReport;

async function open(page: Page, content: Content) {
  const id = await addChecklist(page, 'Kitchen checks', content);
  await page.goto('/');
  await startAudit(page, 'Kitchen checks');
  return id;
}

test('asks a question only after the answer it depends on, and leaves what is hidden out of everything', async ({ phone, server }) => {
  const page = await phone.open();
  await signIn(page);
  await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
  const first = ask('Is the fridge at 5 °C or colder?', { defaultComment: 'Read on the display.', links: ['https://example.com/fridge'] });
  const fail = first.answers.find(({ name }) => name === 'Fail')!;
  const hidden = ask('Was the food in it thrown away?', { showIf: { questionId: first.id, is: true, answerId: fail.id }, emailOnFail: 'manager' });
  hidden.answers[1]!.failsAudit = true;
  hidden.action = { ...hidden.action, on: true, required: true, defaultText: 'Throw it away' };
  const paperwork = ask('Is all paperwork up to date?');
  paperwork.defaultAnswer = paperwork.answers[0]!.id;
  const floor = ask('Is the floor dry?', { emailOnFail: 'manager' });
  floor.defaultAnswer = floor.answers[0]!.id;
  await open(page, contentOf(['Kitchen', first, hidden, paperwork, floor]));
  const id = idOf(page);

  // Not answered yet is not shown, and the usual answers are there.
  await expect(press(page, 3, 'Pass')).toHaveAttribute('aria-pressed', 'true');
  await expect(question(page, 2)).toHaveCount(0);
  await expect(page.getByText('2 of 3 answered')).toBeVisible();
  await question(page, 1).getByRole('button', { name: 'How to check this' }).click();
  const link = question(page, 1).getByRole('link', { name: 'example.com' });
  await expect(link).toHaveAttribute('href', 'https://example.com/fridge');
  await expect(link).toHaveAttribute('target', '_blank');
  await expect(link).toHaveAttribute('rel', /noopener/);

  await give(page, 1, 'Fail');
  await expect(question(page, 1).getByLabel('Comment')).toHaveValue('Read on the display.');
  await expect(question(page, 2)).toContainText('Was the food in it thrown away?');
  await expect(page.getByText('3 of 4 answered')).toBeVisible();
  await give(page, 2, 'Fail');
  await page.getByRole('dialog').getByRole('link', { name: 'Create action' }).click();
  await page.getByRole('button', { name: 'Tom Lindqvist' }).click();
  await page.getByRole('button', { name: 'High' }).click();
  await page.getByLabel('Due date').fill(new Date(Date.now() + 86_400_000).toISOString().slice(0, 10));
  await page.getByRole('button', { name: 'Create action' }).click();
  await question(page, 2).getByLabel('Comment').fill('Still in there');

  // Hidden, back as it was, and hidden again.
  await give(page, 1, 'Pass');
  await expect(question(page, 2)).toHaveCount(0);
  await give(page, 1, 'Fail');
  await expect(press(page, 2, 'Fail')).toHaveAttribute('aria-pressed', 'true');
  await expect(question(page, 2).getByLabel('Comment')).toHaveValue('Still in there');
  await expect(question(page, 2).getByText('Throw it away')).toBeVisible();
  await give(page, 1, 'Pass');
  await expect(question(page, 2)).toHaveCount(0);
  await give(page, 4, 'Fail');

  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await expect(page.getByText('This audit failed')).toHaveCount(0);
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await expect(page.getByRole('heading', { name: 'This action falls away' })).toBeVisible();
  await expect(page.getByText('Throw it away')).toBeVisible();
  // The one that was changed is not the usual one any more.
  await expect(page.getByRole('heading', { name: '1 answer is still the usual one' })).toBeVisible();
  await expectNoSidewaysScroll(page);
  await page.getByRole('link', { name: /Is all paperwork up to date\?/ }).click();
  await expect(question(page, 3)).toBeInViewport();
  await page.goBack();
  await markFinished(page);

  await expect(page.getByText(/^Finished /)).toBeVisible();
  await expect(page.getByRole('heading', { name: 'What failed' })).toBeVisible();
  await expect(page.getByText('Is all paperwork up to date?')).toBeVisible();
  for (const text of ['Was the food in it thrown away?', 'Still in there', 'Throw it away']) await expect(page.getByText(text)).toHaveCount(0);
  const pdf = pdfText((await sharePdf(page)).data).join(' ');
  expect(pdf).toContain('Is the floor dry?');
  expect(pdf).toContain('67%');
  expect(pdf).not.toMatch(/thrown away|Still in there|Throw it away/);
  // The server keeps the hidden answer, and says nothing about it.
  const report = await reportOf(page, id);
  expect(report.answers).toHaveLength(3);
  expect([report.actions.length, report.outcome.result, report.outcome.critical.length]).toEqual([0, 'passed', 0]);

  // One email, about the question that failed and was asked.
  const emails = page.getByRole('region', { name: 'Report by email' });
  await expect(emails).toContainText('Saved as a file');
  await expect(emails).toContainText('tom@northside.example');
  const files = mailFiles(server.folder);
  expect(files).toHaveLength(1);
  expect(files[0]!.head).toMatch(/^To: <?tom@northside\.example>?$/m);
  expect(files[0]!.text).toContain('Is the floor dry?');
  expect(files[0]!.text).toContain(`/audits/${id}/report`);
  expect(files[0]!.raw).not.toMatch(/thrown away|Still in there/);
  const { sends } = (await (await page.request.get(`/api/audits/${id}/sends`)).json()) as SendList;
  expect(sends).toHaveLength(1);
});

test('keeps the version an audit was started with, also with no connection, and never changes a finished one', async ({ phone, server }) => {
  const page = await phone.open();
  await signIn(page);
  await expect(page.getByRole('link', { name: 'Start audit' })).toBeVisible();
  await installed(page);
  const before = contentOf(['Kitchen', ask('Is the old sink clean?'), ask('Is the old floor clean?')]);
  const checklist = await open(page, before);
  const audit = new URL(page.url()).pathname;
  await give(page, 1, 'Pass');

  // A new version comes while the phone has work that is not sent.
  await expect.poll(async () => (await reportOf(page, idOf(page))).answers?.length).toBe(1);
  await server.stop();
  await give(page, 2, 'Fail');
  await page.reload();
  await expect(question(page, 2)).toContainText('Is the old floor clean?');
  await server.start();
  await change(page, checklist, contentOf(['Kitchen', ask('Is the new sink clean?')]));
  await page.reload();
  await expect(question(page, 2)).toContainText('Is the old floor clean?');
  await expect(press(page, 2, 'Fail')).toHaveAttribute('aria-pressed', 'true');
  await page.goto('/');
  await startAudit(page, 'Kitchen checks');
  await expect(question(page, 1)).toContainText('Is the new sink clean?');

  await page.goto(audit);
  await expect(question(page, 1)).toContainText('Is the old sink clean?');
  await expect(question(page, 2)).toContainText('Is the old floor clean?');
  await page.getByRole('link', { name: 'Go to sign off' }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await markFinished(page);
  await expect(page.getByText(/^Finished /)).toBeVisible();
  await expect.poll(async () => (await reportOf(page, idOf(page))).status).toBe('finished');
  const finished = await reportOf(page, idOf(page));
  expect(finished.outcome.score).toBe(50);

  // The same questions with other scores and a rule, published twice.
  const [sink, floor] = before.sections[0]!.groups[0]!.questions;
  sink!.weight = 5;
  floor!.showIf = { questionId: sink!.id, is: true, answerId: sink!.answers[1]!.id };
  await change(page, checklist, before);
  await change(page, checklist, contentOf(['Kitchen', ask('Is the newest sink clean?')]));
  expect(await reportOf(page, finished.id)).toEqual(finished);
  await page.reload();
  await expect(page.getByText('Is the old floor clean?').first()).toBeVisible();
});
