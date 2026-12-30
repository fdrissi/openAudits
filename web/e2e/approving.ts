import type { Page } from '@playwright/test';
import type { ApprovalSetUp, Bootstrap, Decide, SaveApprovalRule } from '../src/api/types';
import { newId } from '../src/ids';
import { expect, sign } from './app';
import { get, put } from './given';
import type { Mail } from './mail';

export const approveLink = ({ text }: Mail) => /https?:\/\/\S+\/approve#[\w-]+/.exec(text)![0];
export const decide = (page: Page, id: string, round: number, decision: Decide) => put(page, `/api/audits/${id}/approvals/${round}`, decision);

// A rule for every site, as somebody who may set up makes it, for one checklist or for all of them.
export async function rule(page: Page, given: Partial<SaveApprovalRule>, checklist = ''): Promise<void> {
  const { checklists } = await get<ApprovalSetUp>(page, '/api/setup/approvals');
  const { people } = await get<Bootstrap>(page, '/api/bootstrap');
  await put(page, `/api/setup/approvals/${newId()}`, {
    kind: 'audits',
    departmentIds: [],
    siteIds: [],
    checklistIds: checklist ? [checklists.find(({ name }) => name === checklist)!.id] : [],
    approverId: people.find(({ name }) => name === 'Tom Lindqvist')!.id,
    standInId: '',
    signature: false,
    rev: 1,
    ...given,
  } satisfies SaveApprovalRule);
}

// From the last answer of the audit on screen to the page that sends its report.
export async function finishAudit(page: Page): Promise<void> {
  await page.getByRole('link', { name: /^(Go to sign off|Sign off)/ }).click();
  await sign(page);
  await page.getByRole('link', { name: 'Continue to review' }).click();
  await page.getByRole('button', { name: 'Mark as finished', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Send report' })).toBeVisible();
}
