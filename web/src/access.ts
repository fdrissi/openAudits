import type { Access, May, Part, PeopleSetUp, PersonDetails, RoleRow, RuleRow } from './api/types';
import { counted } from './setup';
import { list } from './wording';

// What a person may do, as the forms for people, roles and access rules say it.

type Permission = { value: May; label: string; does: string; part: Part | ''; withPart: boolean };

// The ones that a rule can give. withPart says that a rule about its part gives it too.
export const permissions: Permission[] = [
  { value: 'do_audits', label: 'Do audits', does: 'does audits', part: 'app', withPart: true },
  { value: 'remove_audits', label: 'Delete their own audits', does: 'deletes their own audits', part: 'app', withPart: false },
  { value: 'set_up', label: 'Set things up', does: 'sets things up', part: 'web', withPart: true },
  { value: 'manage_people', label: 'Manage people', does: 'manages people', part: 'web', withPart: false },
  { value: 'see_results', label: 'See reports', does: 'sees reports', part: 'results', withPart: true },
  { value: 'see_all_actions', label: 'See all actions', does: 'sees all actions', part: 'results', withPart: true },
  { value: 'approve_actions', label: 'Approve fixes', does: 'approves fixes', part: '', withPart: false },
  { value: 'approve_audits', label: 'Approve audits', does: 'approves audits', part: '', withPart: false },
];

export const parts: { value: Part; label: string; detail: string }[] = [
  { value: 'app', label: 'App', detail: 'Do audits on a phone' },
  { value: 'web', label: 'Set up', detail: 'Change checklists, sites and people' },
  { value: 'results', label: 'Results', detail: 'Reports and actions of other people' },
];

// Places are sites with checklists. No department and no site means every site, and no checklist means every checklist.
export type Places = { departmentIds: string[]; siteIds: string[]; checklistIds: string[] };

// What somebody may do, and at which places. Of in internal/access is the same function, with the cases in
// testdata/access. departmentOf finds the department of a site.
export function accessOf(has: Access, departmentOf: (siteId: string) => string): { may: May[]; places: Places[] } {
  if (has.owner) return { may: permissions.map(({ value }) => value), places: [everywhere] };
  const may = permissions.filter(({ value, part, withPart }) => {
    if ((part !== '' && !has.parts.includes(part)) || (value === 'remove_audits' && has.keepsAudits)) return false;
    return has.rules.some((rule) => rule.permissions.includes(value) || (withPart && part !== '' && rule.parts.includes(part)));
  });
  const rules: Places[] = has.rules.filter(({ kind }) => kind === 'places');
  const places = (rules.length > 0 ? rules : [everywhere]).flatMap((rule) => {
    const anySite = rule.departmentIds.length + rule.siteIds.length === 0;
    const siteIds = has.siteIds.filter((id) => anySite || rule.siteIds.includes(id) || rule.departmentIds.includes(departmentOf(id)));
    const checklistIds = has.checklistIds.filter((id) => rule.checklistIds.length === 0 || rule.checklistIds.includes(id));
    if ((has.siteIds.length > 0 && siteIds.length === 0) || (has.checklistIds.length > 0 && checklistIds.length === 0)) return [];
    return [
      {
        departmentIds: has.siteIds.length > 0 ? [] : rule.departmentIds,
        siteIds: has.siteIds.length > 0 ? siteIds : rule.siteIds,
        checklistIds: has.checklistIds.length > 0 ? checklistIds : rule.checklistIds,
      },
    ];
  });
  return { may: may.map(({ value }) => value), places: joined(places) };
}

const everywhere: Places = { departmentIds: [], siteIds: [], checklistIds: [] };

// The places with the same checklists are one.
function joined(places: Places[]): Places[] {
  const all = new Map<string, Places>();
  for (const one of places) {
    const key = String([...one.checklistIds].sort());
    const before = all.get(key);
    if (!before) all.set(key, one);
    else if (everySite(before) || everySite(one)) all.set(key, { ...one, departmentIds: [], siteIds: [] });
    else all.set(key, { ...one, departmentIds: [...new Set([...before.departmentIds, ...one.departmentIds])], siteIds: [...new Set([...before.siteIds, ...one.siteIds])] });
  }
  return [...all.values()];
}

const everySite = ({ departmentIds, siteIds }: Places) => departmentIds.length + siteIds.length === 0;

type Known = Pick<PeopleSetUp, 'roles' | 'rules' | 'departments' | 'sites' | 'checklists'>;

export function accessIn(known: Pick<Known, 'roles' | 'rules' | 'sites'>, person: Pick<PersonDetails, 'roleId' | 'parts' | 'keepsAudits' | 'siteIds' | 'checklistIds'>, owner = false) {
  const { parts, keepsAudits, siteIds, checklistIds } = person;
  const rules = rulesOf(known.rules, known.roles.find(({ id }) => id === person.roleId));
  const departments = new Map(known.sites.map(({ id, departmentId }) => [id, departmentId]));
  return accessOf({ owner, parts, keepsAudits, siteIds, checklistIds, rules }, (id) => departments.get(id) ?? '');
}

export const rulesOf = (rules: RuleRow[], role: Pick<RoleRow, 'ruleIds'> | undefined) => rules.filter(({ id }) => role?.ruleIds.includes(id));

// How many names a sentence has at most.
const most = 3;

// The names of some of them. Those that whoever asks has no access to have no name here.
export function named(ids: string[], known: { id: string; name: string }[], one: string, many = `${one}s`): string {
  const names = ids.length > 0 ? known.filter(({ id }) => ids.includes(id)).map(({ name }) => name) : [];
  const shown = names.slice(0, ids.length > most ? most - 1 : most);
  const rest = ids.length - shown.length;
  if (shown.length === 0) return counted(rest, one, many);
  return list(rest > 0 ? [...shown, `${counted(rest, `more ${one}`, `more ${many}`)}`] : shown);
}

// Such as "at all sites, with all checklists".
export function placesText(places: Places[], known: Pick<Known, 'departments' | 'sites' | 'checklists'>): string {
  return places
    .map(({ departmentIds, siteIds, checklistIds }) => {
      const sites = [
        departmentIds.length > 0 && `at all sites of ${named(departmentIds, known.departments, 'department')}`,
        siteIds.length > 0 && `at ${named(siteIds, known.sites, 'site')}`,
      ].filter((text) => text !== false);
      return `${sites.length > 0 ? list(sites) : 'at all sites'} with ${checklistIds.length > 0 ? named(checklistIds, known.checklists, 'checklist') : 'all checklists'}`;
    })
    .join('; and ');
}

// What somebody can do and where, in one sentence.
export function accessText(name: string, { may, places }: ReturnType<typeof accessOf>, known: Pick<Known, 'departments' | 'sites' | 'checklists'>): string {
  const who = name || 'This person';
  if (may.length === 0) return `${who} can do nothing yet: the role gives nothing for what they can use.`;
  if (places.length === 0) return `${who} can do nothing yet: the role does not cover the sites or checklists that are picked here.`;
  return `${who} ${list(permissions.filter(({ value }) => may.includes(value)).map(({ does }) => does))}, ${placesText(places, known)}.`;
}

// The sites alone, for a narrow place such as a list.
export function sitesText(places: Places[], known: Pick<Known, 'departments' | 'sites'>): string {
  if (places.length === 0) return 'None';
  if (places.some(everySite)) return 'All';
  const departmentIds = [...new Set(places.flatMap((place) => place.departmentIds))];
  const siteIds = [...new Set(places.flatMap((place) => place.siteIds))];
  return [
    departmentIds.length > 0 && `All of ${named(departmentIds, known.departments, 'department')}`,
    siteIds.length > 0 && named(siteIds, known.sites, 'site'),
  ]
    .filter((text) => text !== false)
    .join(', ');
}

// The parts of the app where somebody can do anything.
export const partsText = (may: May[]) =>
  parts
    .filter(({ value }) => permissions.some(({ value: one, part }) => part === value && may.includes(one)))
    .map(({ label }) => label)
    .join(', ') || 'Nothing yet';

// What an access rule covers.
export function ruleText(rule: Pick<RuleRow, 'kind' | 'parts' | 'permissions' | keyof Places>, known: Pick<Known, 'departments' | 'sites' | 'checklists'>): string {
  const names = {
    places: () => [placesText([rule], known)],
    parts: () => parts.filter(({ value }) => rule.parts.includes(value)).map(({ label }) => label),
    permissions: () => permissions.filter(({ value }) => rule.permissions.includes(value)).map(({ label }, i) => (i === 0 ? label : label.charAt(0).toLowerCase() + label.slice(1))),
  }[rule.kind]();
  const text = list(names);
  return text.charAt(0).toUpperCase() + text.slice(1);
}

// What some rules give to a person who has nothing narrower.
export const accessGiven = (rules: RuleRow[]) => accessOf({ owner: false, parts: parts.map(({ value }) => value), keepsAudits: false, siteIds: [], checklistIds: [], rules }, () => '');

// Whether somebody with these permissions could give a role with these rules, as far as the permissions go. The server
// looks at the places too.
export const canGive = (may: May[], rules: RuleRow[]) => accessGiven(rules).may.every((one) => may.includes(one));
