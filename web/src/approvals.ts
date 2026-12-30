import { named, sitesText, type Places } from './access';
import type { ApprovalPerson, ApprovalRow, ApprovalRule, ApprovalSetUp, SaveApprovalRule } from './api/types';
import { list } from './wording';

// The rules about who approves audits and fixes: what the form has in it, and what it says about it.

export function approvalDraft(kind: ApprovalRule['kind'], row: ApprovalRow | null): ApprovalRule {
  if (!row) return { kind, departmentIds: [], siteIds: [], checklistIds: [], approverId: '', standInId: '', signature: false };
  const { departmentIds, siteIds, checklistIds, approverId, standInId, signature } = row;
  return { kind, departmentIds, siteIds, checklistIds, approverId, standInId, signature };
}

// One more than the row had, so that a change of somebody else in between is not lost.
export const saveApprovalRule = (draft: ApprovalRule, row: ApprovalRow | null): SaveApprovalRule => ({ ...draft, rev: (row?.rev ?? 0) + 1 });

type Known = Pick<ApprovalSetUp, 'departments' | 'sites' | 'checklists'>;

export const checklistsText = ({ checklistIds }: Places, known: Known) => (checklistIds.length > 0 ? named(checklistIds, known.checklists, 'checklist') : 'Every checklist');

export const whereText = (rule: Places, known: Known) => (rule.departmentIds.length + rule.siteIds.length > 0 ? sitesText([rule], known) : 'Every site');

const atText = ({ departmentIds, siteIds }: Places, known: Known) =>
  list([
    ...(departmentIds.length > 0 ? [`at all sites of ${named(departmentIds, known.departments, 'department')}`] : []),
    ...(siteIds.length > 0 ? [`at ${named(siteIds, known.sites, 'site')}`] : []),
  ]) || 'at all sites';

// Such as "Food safety at Mill Road", to tell one rule from another.
export const aboutText = (rule: Places, known: Known) => `${checklistsText(rule, known)} ${atText(rule, known)}`;

// What a rule does, in one or two sentences. people are the ones who may approve everything that it is for.
export function approvalText(rule: ApprovalRule, known: Known, people: ApprovalPerson[], ownerName: string): string {
  const nameOf = (id: string) => people.find((one) => one.id === id)?.name ?? '';
  const approver = nameOf(rule.approverId);
  if (!approver) return 'Choose who approves to see here what this rule does.';
  const isOwner = people.some(({ id, owner }) => owner && id === rule.approverId);
  if (rule.kind === 'actions') {
    const what = rule.checklistIds.length > 0 ? `Every fix from ${named(rule.checklistIds, known.checklists, 'checklist')}` : 'Every fix';
    return `${what} ${atText(rule, known)} needs ${approver}${isOwner ? '' : `, and ${ownerName} when ${approver} fixed it`}.`;
  }
  const what = rule.checklistIds.length > 0 ? named(rule.checklistIds, known.checklists, 'checklist') : 'Every audit';
  const needs = `${what} ${atText(rule, known)} ${rule.checklistIds.length > 1 ? 'need' : 'needs'} ${approver}`;
  const signs = rule.signature ? ' Whoever approves it signs.' : '';
  if (isOwner && people.length === 1) return `${needs}.${signs} Nobody else may approve there, so an audit by ${approver} needs no approval.`;
  const instead = nameOf(rule.standInId) || (isOwner ? 'somebody else who may approve there' : ownerName);
  return `${needs}, and ${instead} when ${approver} did the audit.${signs}`;
}

// What to know when other rules count instead of this one. others are how they are called.
export function othersText(others: string[], counts: boolean): string {
  if (others.length === 0) return '';
  const names = list(others.length > 3 ? [...others.slice(0, 2), `${others.length - 2} more`] : others);
  const why = 'A rule that names more counts first, and of two that are equal the newest.';
  return counts
    ? `Where both fit, ${others.length === 1 ? 'another rule counts' : 'other rules count'} instead of this one: ${names}. ${why}`
    : `This rule does nothing as it is, because ${others.length === 1 ? 'another rule counts' : 'other rules count'} instead of it everywhere: ${names}. ${why}`;
}
