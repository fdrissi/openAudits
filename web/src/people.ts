import type { PersonDetails, PersonRow, RoleDetails, RoleRow, RoleType, RuleDetails, RuleRow, SavePerson, SaveRole, SaveRule } from './api/types';
import { ownZone } from './timeZones';

// The forms for people, roles and access rules: what is in them, and what they send.

export type PersonDraft = Omit<SavePerson, 'rev'>;

export function personDraft(row: PersonRow | null): PersonDraft {
  const details: PersonDetails = row?.details ?? {
    firstName: '',
    lastName: '',
    email: '',
    jobTitle: '',
    shortName: '',
    roleId: '',
    timeZone: ownZone(),
    parts: ['app', 'results'],
    siteIds: [],
    checklistIds: [],
    tagIds: [],
    fixer: false,
    keepsAudits: false,
    needsApproval: false,
  };
  return { ...details, password: '', welcome: !row };
}

// One more than the row had, so that a change of somebody else in between is not lost.
export const savePerson = (draft: PersonDraft, row: PersonRow | null): SavePerson => ({ ...draft, rev: (row?.rev ?? 0) + 1 });

export type RoleDraft = Omit<RoleDetails, 'type'> & { type: RoleType | '' };

export function roleDraft(row: RoleRow | null): RoleDraft {
  if (!row) return { name: '', type: '', description: '', ruleIds: [] };
  const { name, type, description, ruleIds } = row;
  return { name, type, description, ruleIds };
}

export const saveRole = (draft: RoleDraft, row: RoleRow | null): SaveRole => ({ ...draft, type: draft.type as RoleType, rev: (row?.rev ?? 0) + 1 });

// What a new role of a type starts with: the rules of the first role that the company had of it. Ids go by time.
export function startingRules(roles: RoleRow[], type: RoleType | ''): string[] {
  const first = roles.filter((role) => role.type === type && !role.archived).sort((a, b) => (a.id < b.id ? -1 : 1))[0];
  return first?.ruleIds ?? [];
}

export function ruleDraft(row: RuleRow | null): RuleDetails {
  if (!row) return { name: '', kind: 'places', parts: [], permissions: [], departmentIds: [], siteIds: [], checklistIds: [] };
  const { name, kind, parts, permissions, departmentIds, siteIds, checklistIds } = row;
  return { name, kind, parts, permissions, departmentIds, siteIds, checklistIds };
}

export const saveRule = (draft: RuleDetails, row: RuleRow | null): SaveRule => ({ ...draft, rev: (row?.rev ?? 0) + 1 });

const ordered = (ids: string[]) => [...ids].sort();

// Whether a list of a form has other things in it than before, in whatever order they were picked.
export const picksChanged = (now: string[], before: string[]) => String(ordered(now)) !== String(ordered(before));

