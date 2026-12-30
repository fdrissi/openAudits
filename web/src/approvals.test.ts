import { expect, test } from 'vitest';
import type { ApprovalRule } from './api/types';
import { aboutText, approvalText, othersText } from './approvals';

const place = (id: string, name: string) => ({ id, name, archived: false, departmentId: '' });
const known = {
  departments: [place('d1', 'Cafes')],
  sites: [place('s1', 'Mill Road'), place('s2', 'Harbour Street'), place('s3', 'Station Kiosk'), place('s4', 'Quay')],
  checklists: [place('c1', 'Food safety'), place('c2', 'Fire safety')],
};
const amara = { id: 'amara', name: 'Amara Osei', owner: true };
const tom = { id: 'tom', name: 'Tom Lindqvist', owner: false };
const joel = { id: 'joel', name: 'Joel Marsh', owner: false };
const rule = (change: Partial<ApprovalRule>): ApprovalRule => ({ kind: 'audits', departmentIds: [], siteIds: [], checklistIds: [], approverId: 'tom', standInId: '', signature: false, ...change });
const text = (change: Partial<ApprovalRule>, people = [amara, tom, joel]) => approvalText(rule(change), known, people, 'Amara Osei');

test('what a rule for audits does', () => {
  expect(text({ checklistIds: ['c1'], siteIds: ['s1', 's2'], standInId: 'joel' })).toBe('Food safety at Mill Road and Harbour Street needs Tom Lindqvist, and Joel Marsh when Tom Lindqvist did the audit.');
  expect(text({})).toBe('Every audit at all sites needs Tom Lindqvist, and Amara Osei when Tom Lindqvist did the audit.');
  expect(text({ checklistIds: ['c1', 'c2'], departmentIds: ['d1'], siteIds: ['s4'], signature: true })).toBe(
    'Food safety and Fire safety at all sites of Cafes and at Quay need Tom Lindqvist, and Amara Osei when Tom Lindqvist did the audit. Whoever approves it signs.',
  );
  expect(text({ siteIds: ['s1', 's2', 's3', 's4'], approverId: 'amara' })).toBe('Every audit at Mill Road, Harbour Street and 2 more sites needs Amara Osei, and somebody else who may approve there when Amara Osei did the audit.');
});

test('a rule of an owner who is alone', () => {
  expect(text({ approverId: 'amara' }, [amara])).toBe('Every audit at all sites needs Amara Osei. Nobody else may approve there, so an audit by Amara Osei needs no approval.');
});

test('a rule without an approver, or with one who may not approve there', () => {
  expect(text({ approverId: '' })).toContain('Choose who approves');
  expect(text({ approverId: 'priya' })).toContain('Choose who approves');
});

test('what a rule for fixes does', () => {
  expect(text({ kind: 'actions', checklistIds: ['c1'] })).toBe('Every fix from Food safety at all sites needs Tom Lindqvist, and Amara Osei when Tom Lindqvist fixed it.');
  expect(text({ kind: 'actions', approverId: 'amara', siteIds: ['s1'] })).toBe('Every fix at Mill Road needs Amara Osei.');
});

test('other rules that count instead', () => {
  expect(othersText([], true)).toBe('');
  expect(othersText([aboutText(rule({ siteIds: ['s1'] }), known)], true)).toBe(
    'Where both fit, another rule counts instead of this one: Every checklist at Mill Road. A rule that names more counts first, and of two that are equal the newest.',
  );
  expect(othersText(['A', 'B', 'C', 'D'], false)).toContain('does nothing as it is, because other rules count instead of it everywhere: A, B and 2 more.');
});
