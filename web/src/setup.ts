import type { DepartmentDetails, FixerDetails, FixerRow, PriorityDetails, PriorityRow, SiteDetails, SiteRow, TagCategoryDetails, TagCategoryRow } from './api/types';
import { emailsIn } from './send';
import { ownZone } from './timeZones';

// The forms that set up the company: what is in them, and what they send.

// What is wrong, by the name of the field.
export type Problems = Partial<Record<string, string>>;

type Emails = 'to' | 'cc' | 'bcc';
type Coordinates = 'latitude' | 'longitude';

// Coordinates and emails are text while they are typed.
export type SiteDraft = Omit<SiteDetails, Emails | Coordinates> & Record<Emails | Coordinates, string>;

export function siteDraft(row: SiteRow | null): SiteDraft {
  if (!row) {
    const text = { name: '', code: '', address: '', postcode: '', latitude: '', longitude: '', to: '', cc: '', bcc: '' };
    return { ...text, departmentId: '', timeZone: ownZone(), tagIds: [], usualFixerId: '' };
  }
  const { name, departmentId, code, address, postcode, timeZone, latitude, longitude, to, cc, bcc, tagIds, usualFixerId } = row;
  const emails = { to: to.join(', '), cc: cc.join(', '), bcc: bcc.join(', ') };
  return { name, departmentId, code, address, postcode, timeZone, latitude: String(latitude ?? ''), longitude: String(longitude ?? ''), ...emails, tagIds, usualFixerId };
}

export function siteDetails(draft: SiteDraft): SiteDetails {
  const { latitude, longitude, to, cc, bcc } = draft;
  return { ...draft, latitude: coordinate(latitude), longitude: coordinate(longitude), to: emailsIn(to), cc: emailsIn(cc), bcc: emailsIn(bcc) };
}

const coordinate = (text: string) => (text.trim() ? Number(text) : null);

// What the server cannot say: it never gets a text that is no number. It has the rules for all the rest.
export function siteProblems({ latitude, longitude }: SiteDraft): Problems {
  const wrong = (text: string) => Number.isNaN(coordinate(text) ?? 0);
  return {
    ...(wrong(latitude) && { latitude: 'Type a number, such as 51.5072.' }),
    ...(wrong(longitude) && { longitude: 'Type a number, such as -0.1276.' }),
  };
}

export type FixerDraft = Omit<FixerDetails, 'cc'> & { cc: string };

export function fixerDraft(row: FixerRow | null): FixerDraft {
  if (!row) return { userId: '', name: '', email: '', cc: '', departmentId: '', approvalRequired: false, isDefault: false };
  const { userId, name, email, cc, departmentId, approvalRequired, isDefault } = row;
  return { userId, name, email, cc: cc.join(', '), departmentId, approvalRequired, isDefault };
}

export const fixerDetails = (draft: FixerDraft): FixerDetails => ({ ...draft, cc: emailsIn(draft.cc) });

// every stands for every checklist, because nothing is chosen at first.
export const every = 'every';

export type PriorityDraft = Omit<PriorityDetails, 'dueInDays'> & { dueInDays: number | null };

export function priorityDraft(row: PriorityRow | null): PriorityDraft {
  if (!row) return { checklistId: '', name: '', departmentId: '', dueInDays: null, colour: 'grey', isDefault: false };
  const { checklistId, name, departmentId, dueInDays, colour, isDefault } = row;
  return { checklistId: checklistId || every, name, departmentId, dueInDays, colour, isDefault };
}

// What the server cannot say: it never gets a form without a checklist or without days.
export function priorityProblems({ checklistId, name, dueInDays }: PriorityDraft): Problems {
  return {
    ...(!checklistId && { checklistId: 'Pick a checklist.' }),
    ...(!name.trim() && { name: 'Type a name.' }),
    ...((dueInDays === null || dueInDays > 365) && { dueInDays: 'Type a whole number from 0 to 365.' }),
  };
}

export const priorityDetails = (draft: PriorityDraft): PriorityDetails => ({ ...draft, checklistId: draft.checklistId === every ? '' : draft.checklistId, dueInDays: draft.dueInDays ?? 0 });

export function categoryDraft(row: TagCategoryRow | null): TagCategoryDetails {
  if (!row) return { name: '', description: '', shownOn: 'sites', active: true, tags: [] };
  const { name, description, shownOn, active, tags } = row;
  return { name, description, shownOn, active, tags };
}

// Such as "07:00 to 17:00".
export function hoursText({ usualStart, usualFinish }: Pick<DepartmentDetails, 'usualStart' | 'usualFinish'>): string {
  if (usualStart && usualFinish) return `${usualStart} to ${usualFinish}`;
  if (usualStart) return `From ${usualStart}`;
  return usualFinish ? `Until ${usualFinish}` : 'Not set';
}

// Such as "1 site" and "5,000 sites".
export const counted = (n: number, one: string, many = `${one}s`) => `${n.toLocaleString('en-GB')} ${n === 1 ? one : many}`;

// What can be chosen for a field: the ones in use, and the one that is there already.
export function choices(rows: { id: string; name: string; archived: boolean }[], chosen: string): { value: string; label: string }[] {
  return rows.filter(({ id, archived }) => !archived || id === chosen).map(({ id, name, archived }) => ({ value: id, label: archived ? `${name} (archived)` : name }));
}

export const departmentName = (departments: { id: string; name: string }[], departmentId: string) => departments.find(({ id }) => id === departmentId)?.name ?? 'All departments';

// How many open actions a fixer has.
export const openText = ({ openActions }: Pick<FixerRow, 'openActions'>) => (openActions === 0 ? 'None open' : `${openActions.toLocaleString('en-GB')} open`);
