import { describe, expect, it } from 'vitest';
import type { PersonRow, RoleRow } from './api/types';
import { personDraft, picksChanged, roleDraft, ruleDraft, savePerson, saveRole, saveRule, startingRules } from './people';

const role = (id: string, part: Partial<RoleRow>): RoleRow => ({ id, rev: 1, archived: false, name: id, type: 'auditor', description: '', ruleIds: [], people: 0, yours: true, ...part });

describe('the forms for people', () => {
  it('starts a new person with the welcome email, the app and the results', () => {
    const draft = personDraft(null);
    expect(draft).toMatchObject({ parts: ['app', 'results'], welcome: true, password: '', roleId: '' });
    expect(savePerson(draft, null).rev).toBe(1);
  });

  it('sends one more than the row had, and no welcome email again', () => {
    const { password: _, welcome: __, ...details } = { ...personDraft(null), firstName: 'Priya' };
    const row: PersonRow = { id: 'p', name: 'Priya', jobTitle: '', role: 'Auditor', owner: false, disabled: false, me: false, yours: true, rev: 4, details };
    expect(savePerson(personDraft(row), row)).toMatchObject({ firstName: 'Priya', rev: 5, welcome: false, password: '' });
  });

  it('starts a new role with the rules of the first role of its type that is in use', () => {
    const roles = [
      role('3', { ruleIds: ['c'] }),
      role('2', { ruleIds: ['a', 'b'] }),
      role('1', { ruleIds: ['x'], archived: true }),
      role('0', { ruleIds: ['all'], type: 'admin' }),
    ];
    expect(startingRules(roles, 'auditor')).toEqual(['a', 'b']);
    expect(startingRules(roles, 'admin')).toEqual(['all']);
    expect(startingRules([], 'admin')).toEqual([]);
  });

  it('counts the changes of a role and of a rule', () => {
    expect(saveRole({ ...roleDraft(null), type: 'admin' }, null)).toMatchObject({ type: 'admin', rev: 1 });
    expect(saveRole(roleDraft(role('1', { rev: 2 })), role('1', { rev: 2 })).rev).toBe(3);
    expect(saveRule(ruleDraft(null), null)).toMatchObject({ kind: 'places', rev: 1 });
  });

  it('sees whether other things are picked, in whatever order', () => {
    expect(picksChanged(['a', 'b'], ['b', 'a'])).toBe(false);
    expect(picksChanged(['a'], ['b', 'a'])).toBe(true);
  });
});
