import type { Page } from '@playwright/test';
import type { Content, Draft, Published, Question, SavedDraft } from '../src/api/types';
import { newQuestion } from '../src/building';
import { newId } from '../src/ids';
import { expect } from './app';

// Checklists made by the server's own addresses, for tests that are about something else than making them.

export const ask = (text: string, part: Partial<Question> = {}): Question => ({ ...newQuestion(), text, ...part });

export const contentOf = (...sections: [name: string, ...Question[]][]): Content => ({
  sections: sections.map(([name, ...questions]) => ({ id: newId(), name, groups: [{ id: newId(), name: '', questions }] })),
});

// Two questions, and the second is only asked when the first one fails.
export function withRule(): Content {
  const [first, last] = [ask('Is the fridge at 5 °C or colder?'), ask('Is all paperwork up to date?')];
  const fail = first.answers.find(({ name }) => name === 'Fail')!.id;
  const hidden = ask('Was the food in it thrown away?', { showIf: { questionId: first.id, is: true, answerId: fail } });
  return contentOf(['Kitchen', first, hidden, last]);
}

async function call<Out>(page: Page, method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown): Promise<Out> {
  const response = await page.request.fetch(`/api/setup/checklists${path}`, { method, headers: { Origin: new URL(page.url()).origin }, ...(data === undefined ? {} : { data }) });
  expect(response.ok(), `${method} ${path}: ${response.status()}`).toBe(true);
  return (await response.json()) as Out;
}

export const draftOf = (page: Page, id: string) => call<Draft>(page, 'GET', `/${id}`);

// Needs somebody who is signed in.
export async function addChecklist(page: Page, name: string, content: Content, publish = true): Promise<string> {
  const id = newId();
  await call(page, 'PUT', `/${id}`, { name });
  await change(page, id, content, publish);
  return id;
}

export async function change(page: Page, id: string, content: Content, publish = true): Promise<void> {
  const { rev } = await draftOf(page, id);
  const saved = await call<SavedDraft>(page, 'PUT', `/${id}/draft`, { content, rev });
  if (publish) await call<Published>(page, 'POST', `/${id}/publish`, { rev: saved.rev });
}

export const idOfChecklist = async (page: Page, name: string) => (await call<{ id: string; name: string }[]>(page, 'GET', '')).find((one) => one.name === name)!.id;
