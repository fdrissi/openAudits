import type { Locator, Page } from '@playwright/test';
import type { Content, FieldValue } from '../src/api/types';
import { newId } from '../src/ids';
import { addChecklist, ask, contentOf } from './checklists';
import { giveReport, put } from './given';

// Audits whose figures add up on paper, for the pages that show them.

export const monday = new Date('2027-01-18T09:00:00Z');

// The cells of each row, without the names of the columns.
export const cellsOf = (table: Locator) => table.getByRole('row').evaluateAll((rows) => rows.slice(1).map((row) => [...row.children].map((cell) => (cell as HTMLElement).innerText.replace(/\s+/g, ' ').trim()).filter(Boolean)));

// What a screen reader reads of each row of a chart.
export const wordsOf = (page: Page, name: string) =>
  page
    .getByRole('list', { name, exact: true })
    .getByRole('listitem')
    .evaluateAll((all) =>
      all.map((one) => {
        const texts: string[] = [];
        for (const walk = document.createTreeWalker(one, NodeFilter.SHOW_TEXT); walk.nextNode(); ) texts.push(walk.currentNode.textContent!.trim());
        return texts.filter(Boolean).join(' ');
      }),
    );

// Three audits from 1 to 18 January with 75%, 50% and 100%, and two in the same days of December with 100% and 75%.
// One more was at the end of December. The first question is critical. fieldsOf has the extra fields of a shift.
export async function someRounds(page: Page, fieldsOf: (shift: string) => FieldValue[] = () => []): Promise<{ content: Content; audits: string[] }> {
  await put(page, `/api/setup/report-tags/${newId()}`, { code: 'HYG', description: 'Hygiene', checklistId: '' });
  const cold = ask('Is the fridge cold?');
  cold.answers.find(({ name }) => name === 'Fail')!.failsAudit = true;
  const content = contentOf(['Kitchen', { ...cold, critical: true }, ask('Is the floor dry?', { tags: ['HYG'] })], ['Bar', ask('Is the ice clean?', { tags: ['HYG'] }), ask('Is the till shut?')]);
  await addChecklist(page, 'Kitchen round', content);
  const audits: string[] = [];
  for (const given of [
    { on: '2026-12-03', site: 'Mill Road', failed: [2], shift: '' },
    { on: '2026-12-10', shift: 'Late' },
    { on: '2026-12-29', site: 'Mill Road', failed: [3, 4], shift: '' },
    { on: '2027-01-05', site: 'Mill Road', auditor: 'Tom Lindqvist', skipped: [4], shift: '' },
    { on: '2027-01-11', auditor: 'Priya Nair', failed: [1, 2], shift: 'Late' },
    { on: '2027-01-18', failed: [1], shift: 'Early' },
  ]) {
    const { shift, ...rest } = given;
    audits.push(await giveReport(page, { checklist: 'Kitchen round', ...rest, fields: fieldsOf(shift) }));
  }
  return { content, audits };
}
