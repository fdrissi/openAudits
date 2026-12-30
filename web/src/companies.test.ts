import { expect, test } from 'vitest';
import type { Company, Department, Fixer, Person, PriorityOption, Question, Site } from './api/types';
import { companyFor, firstPriorities, prioritiesFor, usualFixer } from './companies';

const company = { name: 'Northside', shortName: '', usualStart: '08:00', usualFinish: '18:00', logoId: 'own', brandColour: '#1F3A5F' } as Company;
const cafes = { id: 'cafes', name: 'Cafes', shortName: 'CAF', usualStart: '07:00', usualFinish: '', logoId: 'cup' } as Department;
const kiosks = { id: 'kiosks', name: 'Kiosks', shortName: '', usualStart: '', usualFinish: '', logoId: '' } as Department;
const site = (part: Partial<Site>) => ({ id: 'hs', name: 'Harbour Street', departmentId: '', usualFixerId: '', ...part }) as Site;

test('shows a site with the name and logo of its department, and else with those of the company', () => {
  const session = { company, departments: [cafes, kiosks], sites: [] };
  expect(companyFor(session, site({}))).toBe(company);
  expect(companyFor(session, site({ departmentId: 'gone' }))).toBe(company);
  expect(companyFor(session, site({ departmentId: 'cafes' }))).toEqual({ ...company, name: 'Cafes', shortName: 'CAF', usualStart: '07:00', usualFinish: '', logoId: 'cup' });
  // A department with no logo has the one of the company.
  expect(companyFor(session, site({ departmentId: 'kiosks' }))).toMatchObject({ name: 'Kiosks', logoId: 'own', brandColour: '#1F3A5F' });
  // The audit was started before the site moved.
  expect(companyFor({ ...session, sites: [site({ departmentId: 'kiosks' })] }, site({ departmentId: 'cafes' })).name).toBe('Kiosks');
});

test('finds who a new action is for: by question, site, department, then for all', () => {
  const people = [{ id: 'tom' }, { id: 'priya' }] as Person[];
  const fixer = (part: Partial<Fixer>) => ({ id: '', userId: '', email: '', departmentId: '', isDefault: false, ...part }) as Fixer;
  const all = fixer({ id: 'f1', userId: 'tom', isDefault: true });
  const ofCafes = fixer({ id: 'f2', email: 'sam@repairs.example', departmentId: 'cafes', isDefault: true });
  const ofSite = fixer({ id: 'f3', userId: 'priya' });
  const question = (defaultFixer = '') => ({ action: { defaultFixer } }) as Question;
  const nobody = { userId: '', email: '' };
  const find = (fixers: Fixer[], part: Partial<Site>, asked = question(), sites: Site[] = []) => usualFixer({ people, fixers, sites }, asked, site(part));

  expect(find([], {})).toEqual(nobody);
  expect(find([ofSite, ofCafes], {})).toEqual(nobody);
  expect(find([ofSite, ofCafes, all], {})).toEqual({ userId: 'tom', email: '' });
  expect(find([all, ofCafes, ofSite], { departmentId: 'cafes' })).toEqual({ userId: '', email: 'sam@repairs.example' });
  expect(find([all, ofCafes, ofSite], { departmentId: 'kiosks' })).toEqual({ userId: 'tom', email: '' });
  expect(find([all, ofCafes, ofSite], { departmentId: 'cafes', usualFixerId: 'f3' })).toEqual({ userId: 'priya', email: '' });
  expect(find([all, ofCafes, ofSite], { usualFixerId: 'f3' }, question('tom'))).toEqual({ userId: 'tom', email: '' });
  expect(find([all, ofCafes, ofSite], { usualFixerId: 'f3' }, question('Sam@repairs.example'))).toEqual({ userId: '', email: 'sam@repairs.example' });
  expect(find([all, ofSite], { usualFixerId: 'f3' }, question('sam@repairs.example'))).toEqual({ userId: 'priya', email: '' });
  // The fixer of the site is archived, and the one of the question has left.
  expect(find([all, ofCafes], { departmentId: 'cafes', usualFixerId: 'f3' }, question('gone'))).toEqual({ userId: '', email: 'sam@repairs.example' });
  // The site has another usual fixer since the audit was started.
  expect(find([all, ofSite], {}, question(), [site({ usualFixerId: 'f3' })])).toEqual({ userId: 'priya', email: '' });
});

test('gives a new action the priorities of its checklist, or else those for every checklist', () => {
  const priority = (id: string, checklistId = '', departmentId = '') => ({ id, checklistId, departmentId }) as PriorityOption;
  const names = (priorities: PriorityOption[], checklistId: string, part: Partial<Site> = {}, sites: Site[] = []) => prioritiesFor({ priorities, sites }, checklistId, site(part)).map(({ id }) => id);
  const all = [priority('high'), priority('low'), priority('fridge', 'food'), priority('cafe', '', 'cafes'), priority('kiosk', 'fire', 'kiosks')];

  expect(names(all, 'food')).toEqual(['fridge']);
  expect(names(all, 'opening')).toEqual(['high', 'low']);
  expect(names(all, 'opening', { departmentId: 'cafes' })).toEqual(['high', 'low', 'cafe']);
  // Its own ones are for another department, so it has those for every checklist.
  expect(names(all, 'fire')).toEqual(['high', 'low']);
  expect(names(all, 'fire', { departmentId: 'kiosks' })).toEqual(['kiosk']);
  // The site moved to another department since the audit was started.
  expect(names(all, 'opening', { departmentId: 'cafes' }, [site({})])).toEqual(['high', 'low']);
  expect(prioritiesFor({ priorities: firstPriorities, sites: [] }, 'food', site({})).map(({ name }) => name)).toEqual(['High', 'Medium', 'Low']);
});
