import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import type { AuditEditing, AuditReport, EditAudit, ExtraFieldDetails, Me, SetUp } from '../src/api/types';
import { newId } from '../src/ids';
import { answer, expect, expectNoSidewaysScroll, expectTableFits, finish, idOf, question, sharePdf, sign, signIn, startAudit } from './app';
import { addChecklist, ask, contentOf } from './checklists';
import { dayFromNow, get, put } from './given';
import { pdfText } from './pdf';
import { installed, kept, signal, test } from './phone';
import { addSchedule } from './schedules';
import { sheetRows } from './zip';

// Extra fields and report tags, from Rules to the report and the export. Each test has a server and a browser of its own.

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: true });
const choice = (page: Page, name: string) => page.getByRole('combobox', { name });
const onServer = (page: Page, id: string) => get<AuditReport>(page, `/api/audits/${id}`);
const valuesOf = ({ fields = [] }: AuditReport) => Object.fromEntries(fields.map(({ label, value }) => [label, value]));

// A field made by the server's own address. Gives its id.
async function addField(page: Page, label: string, part: Partial<ExtraFieldDetails> = {}): Promise<string> {
  const id = newId();
  await put(page, `/api/setup/fields/${id}`, { checklistId: '', departmentId: '', name: label, label, type: 'text', choices: [], inList: false, required: false, ...part } satisfies ExtraFieldDetails);
  return id;
}

const short = () => contentOf(['Kitchen', ask('Is the fridge cold?'), ask('Is the floor dry?')]);

test('asks for a required field at the start, and has it in the report, the lists, the filters and the export', async ({ phone }, info) => {
  const page = await phone.open('/rules/fields');
  await signIn(page);
  await addChecklist(page, 'Kitchen round', short());
  await expect(page.getByText('No extra fields yet.')).toBeVisible();
  await button(page, 'Add extra field').click();
  await button(page, 'Save').click();
  await expect(page.getByText('Pick a checklist.')).toBeVisible();
  await choice(page, 'Checklist').selectOption('Every checklist');
  await page.getByRole('textbox', { name: 'Field name' }).fill('shift');
  await page.getByRole('textbox', { name: 'Label', exact: true }).fill('Shift');
  await choice(page, 'Type').selectOption('List');
  await page.getByRole('textbox', { name: 'Choices' }).fill('Early, Late');
  await page.getByRole('checkbox', { name: /^Show in the audit list/ }).check();
  await page.getByRole('checkbox', { name: /^Required/ }).check();
  await expectNoSidewaysScroll(page);
  await button(page, 'Save').click();
  await expect(page.getByText('Shift saved.')).toBeVisible();
  await expect(page.getByRole('table', { name: 'Extra fields' })).toContainText('Required, shown in the audit list');
  await expectTableFits(page, 'Extra fields');
  await addField(page, 'Covers', { type: 'number', inList: true });
  await addField(page, 'Manager on duty');
  const shift = (await get<SetUp>(page, '/api/setup')).extraFields.find(({ label }) => label === 'Shift')!.id;

  await page.goto('/');
  await page.getByRole('link', { name: 'Start audit' }).click();
  await button(page, /^Kitchen round/).click();
  await page.getByRole('group', { name: 'Site' }).getByRole('button', { name: 'Harbour Street' }).click();
  await page.getByLabel('Covers').fill('many');
  await button(page, 'Start audit').click();
  await expect(page.getByText('Choose one from the list.')).toBeVisible();
  await expect(page.getByText('Type a number, such as 12 or 12.5.')).toBeVisible();
  await expect(page.locator('[aria-invalid=true]').first()).toBeFocused();
  await choice(page, 'Shift').selectOption('Late');
  await page.getByLabel('Covers').fill('12,50');
  await expectNoSidewaysScroll(page);
  await button(page, 'Start audit').click();
  await answer(page, 1, 2, 'Pass');
  const id = idOf(page);
  await finish(page);

  const paper = pdfText((await sharePdf(page)).data).join(' ');
  for (const words of ['Shift Late', 'Covers 12.5', 'Manager on duty Not filled in']) expect(paper).toContain(words);
  await expect(page.getByText('Not filled in')).toBeVisible();
  expect(valuesOf(await onServer(page, id))).toEqual({ Shift: 'Late', Covers: '12.5', 'Manager on duty': '' });

  // In the list only the fields that say so.
  await page.goto('/audits');
  await expect(page.getByRole('link', { name: /Kitchen round/ }).first()).toBeVisible();
  await expect(page.getByText('Shift: Late, Covers: 12.5').filter({ visible: true })).toBeVisible();
  await page.goto('/reports');
  await button(page, 'More filters').click();
  await choice(page, 'Shift').selectOption('Early');
  await expect(page.getByText('0 reports', { exact: true })).toBeVisible();
  await choice(page, 'Shift').selectOption('Late');
  await expect(page.getByText('1 report', { exact: true })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`f\\.${shift}=Late`));
  await page.reload();
  await expect(choice(page, 'Shift')).toHaveValue('Late');
  await expect(page.getByText('1 report', { exact: true })).toBeVisible();
  await expectNoSidewaysScroll(page);

  await button(page, 'Export').click();
  const arriving = page.waitForEvent('download');
  await button(page, 'Export Excel file').click();
  const path = info.outputPath('reports.xlsx');
  await (await arriving).saveAs(path);
  const [head, only] = sheetRows(path);
  const cell = (name: string) => only![head!.indexOf(name)];
  expect([cell('Shift'), cell('Covers'), cell('Manager on duty')]).toEqual(['Late', 12.5, 'Not filled in']);

  await button(page, 'More for Kitchen round, Harbour Street').click();
  await button(page, 'Edit details').click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Shift').selectOption('Early');
  await dialog.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText('0 reports', { exact: true })).toBeVisible();
  await page.goto(`/audits/${id}/report`);
  await expect(page.getByText(/^Details changed on .* by Amara Osei: Shift, from Late to Early$/)).toBeVisible();
});

test('asks for a required field with no server, and says when the server could not keep a value', async ({ phone, server }) => {
  let page = await phone.open();
  await signIn(page);
  await addChecklist(page, 'Kitchen round', short());
  await addField(page, 'Shift', { type: 'list', choices: ['Early', 'Late'], required: true });
  await addField(page, 'Email of the manager', { type: 'email' });
  await page.reload();
  await expect(page.getByRole('heading', { level: 1, name: 'Today' })).toBeVisible();
  await installed(page);
  await phone.close();
  await server.stop();

  page = await phone.open();
  await expect(page.getByText(/^Offline/)).toBeVisible();
  await page.getByRole('link', { name: 'Start audit' }).click();
  await button(page, /^Kitchen round/).click();
  await page.getByRole('group', { name: 'Site' }).getByRole('button', { name: 'Harbour Street' }).click();
  await button(page, 'Start audit').click();
  await expect(page.getByText('Choose one from the list.')).toBeVisible();
  await choice(page, 'Shift').selectOption('Late');
  await page.getByLabel('Email of the manager').fill('duty@northside.example');
  await button(page, 'Start audit').click();
  await answer(page, 1, 2, 'Pass');
  const id = idOf(page);

  // It can be changed until the audit is finished. A phone with older rules may send what does not fit.
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await choice(page, 'Shift').selectOption('Early');
  await expect(page.getByLabel('Email of the manager')).toHaveValue('duty@northside.example');
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await page.evaluate(async () => {
    const info = (await indexedDB.databases()).find(({ name }) => name?.startsWith('audit-'));
    const db = await new Promise<IDBDatabase>((done) => (indexedDB.open(info!.name!).onsuccess = (e) => done((e.target as IDBOpenDBRequest).result)));
    const audits = db.transaction('audits', 'readwrite').objectStore('audits');
    await new Promise<void>((done) => {
      audits.getAll().onsuccess = (e) => {
        const [audit] = (e.target as IDBRequest<{ fields: { type: string; value: string }[] }[]>).result;
        Object.assign(audit!.fields.find(({ type }) => type === 'email')!, { type: 'text', value: 'nobody' });
        audits.put(audit).onsuccess = () => done();
      };
    });
    db.close();
  });
  await page.reload();
  await button(page, 'Mark as finished').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Send report' })).toBeVisible();
  await server.start();
  await signal(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  expect(valuesOf(await onServer(page, id))).toEqual({ Shift: 'Early', 'Email of the manager': '' });
  await page.goto(`/audits/${id}/report`);
  await expect(page.getByText(/Email of the manager.*Type an email address, such as name@company\.example\./)).toBeVisible();
  expect(pdfText((await sharePdf(page)).data).join(' ')).not.toContain('Type an email address');
});

test('asks at sign off for a field that is required since the audit was started', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addChecklist(page, 'Kitchen round', short());
  await page.goto('/');
  await startAudit(page, 'Kitchen round');
  await answer(page, 1, 2, 'Pass');
  const id = idOf(page);
  await addField(page, 'Shift', { required: true });
  await addField(page, 'Weather');
  await page.reload();
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await expect(page.getByRole('heading', { name: 'About this audit' })).toBeVisible();
  await expect(page.getByLabel('Weather')).toHaveCount(0);
  await sign(page);
  await button(page, 'Continue to review').click();
  await expect(page.getByText('Fill this in.')).toBeVisible();
  await expect(page.getByLabel('Shift')).toBeFocused();
  await page.goto(`/audits/${id}/review`);
  await expect(button(page, 'Mark as finished')).toHaveCount(0);
  await page.getByRole('link', { name: 'Fill in what is missing' }).click();
  await page.getByLabel('Shift').fill('Early');
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await button(page, 'Mark as finished').click();
  await expect(page.getByRole('heading', { level: 1, name: 'Send report' })).toBeVisible();
  await expect(async () => expect(valuesOf(await onServer(page, id))).toEqual({ Shift: 'Early' })).toPass();
});

test('asks for a required field before a planned audit starts', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addField(page, 'Shift', { type: 'list', choices: ['Early', 'Late'], required: true });
  await addSchedule(page, dayFromNow(0), { checklist: 'Opening checks' });
  await expect.poll(async () => (await get<{ occurrences: unknown[] }>(page, '/api/bootstrap')).occurrences.length).toBeGreaterThan(0);
  await page.goto('/');
  await page.getByRole('link', { name: /Opening checks/ }).first().click();
  await button(page, 'Start audit').click();
  await expect(page.getByText('Choose one from the list.')).toBeVisible();
  await choice(page, 'Shift').selectOption('Early');
  await expectNoSidewaysScroll(page);
  await button(page, 'Start audit').click();
  await expect(question(page, 1)).toBeVisible();
  const id = idOf(page);
  await expect(async () => expect(valuesOf(await onServer(page, id))).toEqual({ Shift: 'Early' })).toPass();
});

test('never breaks a word of a label in the report, and has short ones beside their value', async ({ phone }) => {
  const page = await phone.open();
  await signIn(page);
  await addChecklist(page, 'Kitchen round', short());
  const above = ['Probe temperature (C)', 'EQUIPMENT ID', 'Name of the person who opened up'];
  const beside = ['Shift', 'Equipment', 'MAXIMUM', 'Van and bay number'];
  for (const label of [...above, ...beside]) await addField(page, label);
  await page.goto('/');
  await startAudit(page, 'Kitchen round');
  await answer(page, 1, 2, 'Pass');
  const id = idOf(page);
  await finish(page);
  await expect.poll(() => kept(page, 'outbox')).toEqual([0]);
  const { rev, date, auditor } = await get<AuditEditing>(page, `/api/audits/${id}/details`);
  await put(page, `/api/audits/${id}/details`, { rev, auditorId: auditor.id, inChargeId: auditor.id, date } satisfies EditAudit);
  await page.goto(`/audits/${id}/report`);

  const names = page.locator('article header dt');
  const look = () =>
    names.evaluateAll((all) =>
      all.map((name) => {
        const text = name.firstChild!;
        const broken = [...text.textContent!.matchAll(/\S+/g)].filter(({ 0: word, index }) => {
          const range = document.createRange();
          range.setStart(text, index);
          range.setEnd(text, index + word.length);
          return range.getClientRects().length > 1;
        });
        return { name: text.textContent!, broken: broken.map(([word]) => word), above: name.getBoundingClientRect().bottom <= name.nextElementSibling!.getBoundingClientRect().top };
      }),
    );
  await expect(names).toHaveCount(12);
  const seen = async () => {
    const all = await look();
    expect(all.flatMap(({ broken }) => broken)).toEqual([]);
    expect(all.filter((one) => one.above).map(({ name }) => name).sort()).toEqual([...above].sort());
    expect(all.map(({ name }) => name)).toEqual(expect.arrayContaining(['In charge', ...beside]));
  };
  await seen();
  // As wide as the paper is between its margins.
  await page.setViewportSize({ width: 673, height: 1000 });
  await page.emulateMedia({ media: 'print' });
  await seen();
});

test('Enter in the search for a time zone in Settings chooses the only match, and saves nothing', async ({ phone }) => {
  const page = await phone.open('/settings');
  await signIn(page);
  const zones = page.getByRole('group', { name: 'Time zone', exact: true });
  const search = zones.getByRole('searchbox', { name: 'Search a city or region' });
  const chosen = zones.getByRole('button', { pressed: true });
  const save = button(page, 'Save changes');
  const saved = async () => (await get<Me>(page, '/api/me')).timeZone;
  await expect(chosen).toContainText('Europe/London');
  // Several match, and London is one of them.
  await search.fill('europe');
  expect(await zones.getByRole('button').count()).toBeGreaterThan(1);
  await search.press('Enter');
  await search.fill('');
  await expect(chosen).toContainText('Europe/London');
  await expect(save).toHaveCount(0);

  await search.fill('bangk');
  await expect(chosen).toHaveCount(0);
  await search.press('Enter');
  await expect(chosen).toContainText('Asia/Bangkok');
  await expect(search).toBeFocused();
  await expect(save).toBeVisible();
  await expect(page.getByText(/^Changes saved on this /)).toHaveCount(0);
  expect(await kept(page, 'outbox')).toEqual([0]);
  expect(await saved()).toBe('Europe/London');
  await save.click();
  await expect(page.getByText(/^Changes saved on this /)).toBeVisible();
  await expect.poll(saved).toBe('Asia/Bangkok');
});

test('puts a tag on a question, and has its code in the report and the export', async ({ phone }, info) => {
  const page = await phone.open('/rules/tags');
  await signIn(page);
  await button(page, 'Add report tag').click();
  await choice(page, 'Checklist').selectOption('Every checklist');
  await page.getByLabel('Code').fill('FS');
  await page.getByLabel('Description').fill('Food safety');
  await button(page, 'Save').click();
  await expect(page.getByText('FS saved.')).toBeVisible();
  const checklist = await addChecklist(page, 'Kitchen round', short());

  await page.goto(`/checklists/${checklist}`);
  await page.getByRole('region', { name: 'Questions', exact: true }).getByRole('button', { name: /^1(?!\d)/ }).click();
  await button(page, /^Group, tags and email/).click();
  await button(page, 'FS Food safety').click();
  await button(page, 'New tag').click();
  await page.getByLabel('Code').fill('COLD');
  await button(page, 'Add tag').click();
  await expect(page.getByText('Type a description.')).toBeVisible();
  await page.getByRole('textbox', { name: 'Description', exact: true }).fill('Cold chain');
  await button(page, 'Add tag').click();
  await expect(button(page, 'COLD Cold chain')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('header').getByText(/(^|\. )Saved$/)).toBeVisible();
  await expectNoSidewaysScroll(page);
  const { rev } = await get<{ rev: number }>(page, `/api/setup/checklists/${checklist}`);
  const published = await page.request.post(`/api/setup/checklists/${checklist}/publish`, { data: { rev }, headers: { Origin: new URL(page.url()).origin } });
  expect(published.ok()).toBe(true);
  expect((await get<SetUp>(page, '/api/setup')).reportTags.filter(({ code }) => code === 'COLD')).toMatchObject([{ checklistId: checklist, description: 'Cold chain' }]);
  await page.goto('/rules/tags');
  await expect(page.getByRole('table', { name: 'Report tags' })).toContainText('Kitchen round');
  await expectNoSidewaysScroll(page);
  await expectTableFits(page, 'Report tags');

  // Not in a report whose design does not ask for them.
  const audit = async () => {
    await page.goto('/');
    await startAudit(page, 'Kitchen round');
    await answer(page, 1, 2, 'Pass');
    await finish(page);
    return pdfText((await sharePdf(page)).data).join(' ');
  };
  expect(await audit()).not.toMatch(/COLD|\bFS\b/);
  await page.goto('/report-design');
  await button(page, 'Kitchen round').click();
  await page.getByRole('checkbox', { name: /^Tags/ }).check();
  await expect(page.getByRole('group', { name: 'Report preview' })).toContainText('COLD');
  await button(page, 'Save changes').click();
  await expect(page.getByText(/^Design saved for Kitchen round\./)).toBeVisible();
  expect(await audit()).toMatch(/Is the fridge cold\? FS, COLD/);

  await page.goto('/reports');
  await button(page, 'Export').click();
  await button(page, /^Every answer/).click();
  await page.getByRole('dialog').getByRole('button', { name: 'CSV', exact: true }).click();
  const arriving = page.waitForEvent('download');
  await button(page, 'Export CSV file').click();
  const path = info.outputPath('answers.csv');
  await (await arriving).saveAs(path);
  const rows = readFileSync(path, 'utf8').trimEnd().split('\r\n');
  expect(rows[0]).toContain('Tags');
  expect(rows.filter((row) => row.includes('"FS, COLD"'))).toHaveLength(2);
});
