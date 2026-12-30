import type { Page } from '@playwright/test';
import type { AuditDetails, Bootstrap, Finish, Me, ScheduleDetails, ScheduleWeek, WeekEntry } from '../src/api/types';
import { newId } from '../src/ids';
import { changeOf, newDraft } from '../src/scheduleForm';
import { expect } from './app';
import { get, put } from './given';

// Schedules, by their form and by the server's own addresses. The tests with them have a clock of their own.

export const section = (page: Page, name: string) => page.getByRole('region', { name, exact: true });
export const pick = (page: Page, group: string, name: string) => page.getByRole('group', { name: group }).getByRole('button', { name, exact: true });

type Fill = { title: string; checklist?: string; sites?: string[]; people?: string[]; often?: string };

export async function fillForm(page: Page, { title, checklist = 'Food safety', sites = ['Harbour Street'], people = ['Amara Osei'], often = 'Weekly' }: Fill) {
  await page.goto('/schedule/new');
  await page.getByLabel('Title').fill(title);
  await page.getByLabel('Checklist').selectOption({ label: checklist });
  for (const site of sites) await pick(page, 'Sites', site).click();
  for (const person of people) await pick(page, 'People', person).click();
  await pick(page, 'How often', often).click();
}

// A schedule every day from start on, for the person who is signed in. Gives its id.
export async function addSchedule(page: Page, start: string, part: Partial<ScheduleDetails> & { sites?: string[]; checklist?: string } = {}): Promise<string> {
  const { sites: names = ['Harbour Street'], checklist = 'Food safety', ...details } = part;
  const [{ checklists, sites }, me, id] = [await get<Bootstrap>(page, '/api/bootstrap'), await get<Me>(page, '/api/me'), newId()];
  const { rule, ...draft } = newDraft(start, '17:00');
  await put(page, `/api/schedules/${id}`, {
    ...changeOf({ ...draft, rule: { ...rule, frequency: 'daily' } }, '', 1),
    title: 'Daily check',
    checklistId: checklists.find(({ name }) => name === checklist)!.id,
    siteIds: names.map((name) => sites.find((site) => site.name === name)!.id),
    peopleIds: [me.id],
    ...details,
  });
  return id;
}

// Today shows what is planned once the server made the days, which is a job of its own.
export async function planned(page: Page, count: number): Promise<void> {
  await expect.poll(async () => (await get<Bootstrap>(page, '/api/bootstrap')).occurrences.length, { message: 'the days that are planned' }).toBe(count);
}

// What is planned in the week from a Monday on, by the name of its site.
export async function weekOf(page: Page, monday: string): Promise<(WeekEntry & { site: string; siteId: string })[]> {
  const { sites } = await get<ScheduleWeek>(page, `/api/schedule/week?from=${monday}`);
  return sites.flatMap(({ id, name, entries }) => entries.map((entry) => ({ ...entry, site: name, siteId: id })));
}

// Somebody did a planned audit at these times of its day, or only started it. The checklist has questions with a Pass.
export async function doPlanned(page: Page, { id, siteId, day }: { id: string; siteId: string; day: string }, checklist: string, from: string, until = ''): Promise<string> {
  const [{ checklists }, me, audit] = [await get<Bootstrap>(page, '/api/bootstrap'), await get<Me>(page, '/api/me'), newId()];
  const { versionId, content } = checklists.find(({ name }) => name === checklist)!;
  const startedAt = `${day}T${from}:00.000Z`;
  await put(page, `/api/audits/${audit}`, { checklistVersionId: versionId, siteId, auditorId: me.id, date: day, startedAt, occurrenceId: id, rev: 1 } satisfies AuditDetails);
  if (!until) return audit;
  const questions = content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions));
  for (const { id, answers } of questions) await put(page, `/api/audits/${audit}/answers/${id}`, { value: answers.find(({ name }) => name === 'Pass')!.id, comment: '', rev: 1 });
  const finishedAt = `${day}T${until}:00.000Z`;
  await put(page, `/api/audits/${audit}/finish`, {
    answers: Object.fromEntries(questions.map(({ id }) => [id, 1])),
    actions: {},
    files: {},
    summary: '',
    signature: { strokes: [], name: 'Amara Osei', signedAt: finishedAt },
    finishedAt,
    score: 100,
    result: 'passed',
  } satisfies Finish);
  return audit;
}
