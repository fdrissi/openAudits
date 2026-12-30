import { describe, expect, it } from 'vitest';
import { accessIn, accessText, canGive, named, partsText, ruleText, sitesText } from './access';
import type { PeopleSetUp, PersonDetails, RoleRow, RuleRow } from './api/types';

const rule = (part: Partial<RuleRow>): RuleRow => ({ id: '', rev: 1, archived: false, name: '', kind: 'places', parts: [], permissions: [], departmentIds: [], siteIds: [], checklistIds: [], people: 0, yours: true, ...part });
const role = (id: string, ...ruleIds: string[]): RoleRow => ({ id, rev: 1, archived: false, name: id, type: 'auditor', description: '', ruleIds, people: 0, yours: true });

const place = (id: string, name: string, departmentId = '') => ({ id, name, departmentId, archived: false });

const known: PeopleSetUp = {
  roles: [role('auditor', 'audits'), role('cafes', 'audits', 'in cafes'), role('two', 'audits', 'in cafes', 'food at the mill'), role('nothing')],
  rules: [
    rule({ id: 'audits', kind: 'permissions', permissions: ['do_audits', 'see_results'] }),
    rule({ id: 'in cafes', departmentIds: ['c'] }),
    rule({ id: 'food at the mill', siteIds: ['mill'], checklistIds: ['food'] }),
  ],
  departments: [place('c', 'Cafes')],
  sites: [
    place('harbour', 'Harbour Street', 'c'),
    place('bridge', 'Bridge Road', 'c'),
    place('mill', 'Mill Road'),
  ],
  checklists: [
    place('food', 'Food safety'),
    place('fire', 'Fire safety'),
  ],
  tagCategories: [],
  mailServer: true,
};
const person = (part: Partial<PersonDetails>) => ({ roleId: 'auditor', parts: ['app' as const, 'results' as const], keepsAudits: true, siteIds: [], checklistIds: [], ...part });
const text = (part: Partial<PersonDetails>) => accessText('Tom', accessIn(known, person(part)), known);

describe('what somebody can do, in one sentence', () => {
  it.each<[string, Partial<PersonDetails>, string]>([
    ['everything', {}, 'Tom does audits and sees reports, at all sites with all checklists.'],
    ['without the results', { parts: ['app'] }, 'Tom does audits, at all sites with all checklists.'],
    ['a department', { roleId: 'cafes' }, 'Tom does audits and sees reports, at all sites of Cafes with all checklists.'],
    ['two rules about places', { roleId: 'two' }, 'Tom does audits and sees reports, at all sites of Cafes with all checklists; and at Mill Road with Food safety.'],
    ['a site of their own', { siteIds: ['mill'] }, 'Tom does audits and sees reports, at Mill Road with all checklists.'],
    ['one site of a department', { roleId: 'cafes', siteIds: ['harbour', 'mill'], checklistIds: ['fire'] }, 'Tom does audits and sees reports, at Harbour Street with Fire safety.'],
    ['a site outside the role', { roleId: 'cafes', siteIds: ['mill'] }, 'Tom can do nothing yet: the role does not cover the sites or checklists that are picked here.'],
    ['a role without rules', { roleId: 'nothing' }, 'Tom can do nothing yet: the role gives nothing for what they can use.'],
    ['a site that nobody here has access to', { siteIds: ['harbour', 'far'] }, 'Tom does audits and sees reports, at Harbour Street and 1 more site with all checklists.'],
  ])('%s', (_, part, want) => {
    expect(text(part)).toBe(want);
  });

  it('is short with many sites', () => {
    const sites = Array.from({ length: 50 }, (_, i) => place(`s${i}`, `Site ${i}`));
    expect(named(sites.map(({ id }) => id), sites, 'site')).toBe('Site 0, Site 1 and 48 more sites');
    expect(named(['s0', 's1', 's2'], sites, 'site')).toBe('Site 0, Site 1 and Site 2');
    expect(named(['x', 'y'], sites, 'site')).toBe('2 sites');
  });
});

describe('what the lists say in few words', () => {
  it.each<[string, Partial<PersonDetails>, string, string]>([
    ['everything', {}, 'All', 'App, Results'],
    ['a department and a site', { roleId: 'two', parts: ['app'] }, 'All of Cafes, Mill Road', 'App'],
    ['nothing', { roleId: 'nothing', parts: [] }, 'All', 'Nothing yet'],
    ['no site', { roleId: 'cafes', siteIds: ['mill'] }, 'None', 'App, Results'],
  ])('%s', (_, part, sites, uses) => {
    const { may, places } = accessIn(known, person(part));
    expect(sitesText(places, known)).toBe(sites);
    expect(partsText(may)).toBe(uses);
  });

  it('says what a rule covers', () => {
    expect(ruleText(known.rules[0]!, known)).toBe('Do audits and see reports');
    expect(ruleText(known.rules[2]!, known)).toBe('At Mill Road with Food safety');
    expect(ruleText(rule({ kind: 'parts', parts: ['app', 'web', 'results'] }), known)).toBe('App, Set up and Results');
  });
});

it('offers only the roles that somebody may give', () => {
  const people = rule({ kind: 'permissions', permissions: ['manage_people'] });
  expect(canGive(['do_audits', 'see_results'], [known.rules[0]!])).toBe(true);
  expect(canGive(['do_audits', 'see_results'], [known.rules[0]!, people])).toBe(false);
  expect(canGive(['do_audits'], [rule({ kind: 'parts', parts: ['app'] })])).toBe(true);
});
