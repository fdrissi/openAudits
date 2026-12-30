import type { Company, Department, Fixer, May, Me, Person, PriorityOption, Question, Site } from './api/types';
import { same } from './recipients';

// How many characters the code of a site can have. MaxCode in internal/companies is the same.
export const maxCode = 20;

type SetUp = { company: Company; departments: Department[]; sites: Site[]; people: Person[]; fixers: Fixer[]; priorities: PriorityOption[] };

// What this person may do, for what a screen shows. internal/access decides, and says it with GET /api/me.
export const may = (me: Pick<Me, 'may'>, ...needs: May[]) => needs.every((one) => me.may.includes(one));

// An audit has a copy of its site from when it was started. The site can be set up in another way since then.
const siteNow = ({ sites }: Pick<SetUp, 'sites'>, site: Site) => sites.find(({ id }) => id === site.id) ?? site;

// The company as the reports of a site show it: with the name, the hours and the logo of its department. Of in
// internal/companies has the same rule.
export function companyFor(session: Pick<SetUp, 'company' | 'departments' | 'sites'>, site: Site): Company {
  const { company, departments } = session;
  const department = departments.find(({ id }) => id === siteNow(session, site).departmentId);
  if (!department) return company;
  const { name, shortName, usualStart, usualFinish, logoId } = department;
  return { ...company, name, shortName, usualStart, usualFinish, ...(logoId && { logoId }) };
}

export type Fixing = { userId: string; email: string };

// Who a new action is for, until the person chooses somebody else: the usual fixer of the question, of the site, of
// its department, or of the whole company.
export function usualFixer(session: Pick<SetUp, 'people' | 'fixers' | 'sites'>, question: Question, site: Site): Fixing {
  const { defaultFixer } = question.action;
  if (session.people.some(({ id }) => id === defaultFixer)) return { userId: defaultFixer, email: '' };
  // Somebody outside the team is known by email.
  const outside = session.fixers.find(({ userId, email }) => !userId && same(email, defaultFixer));
  if (outside) return { userId: '', email: outside.email };
  const { usualFixerId, departmentId } = siteNow(session, site);
  const defaults = session.fixers.filter(({ isDefault }) => isDefault);
  const fixer =
    session.fixers.find(({ id }) => id === usualFixerId) ??
    defaults.find((f) => f.departmentId !== '' && f.departmentId === departmentId) ??
    defaults.find((f) => f.departmentId === '');
  if (!fixer) return { userId: '', email: '' };
  return fixer.userId ? { userId: fixer.userId, email: '' } : { userId: '', email: fixer.email };
}

// What a new action can have. A checklist with priorities of its own uses only those. Some are only for one
// department, but there is always something to choose.
export function prioritiesFor(session: Pick<SetUp, 'priorities' | 'sites'>, checklistId: string, site: Site): PriorityOption[] {
  const { departmentId } = siteNow(session, site);
  const here = (p: PriorityOption) => p.departmentId === '' || p.departmentId === departmentId;
  const own = session.priorities.filter((p) => p.checklistId === checklistId && here(p));
  if (own.length > 0) return own;
  return session.priorities.filter((p) => p.checklistId === '' && here(p));
}

const standard = { checklistId: '', departmentId: '', isDefault: false };

// The three that every company starts with, for a phone that has not heard from the server since there are others.
export const firstPriorities: PriorityOption[] = [
  { ...standard, id: '', standard: 'high', name: 'High', dueInDays: 1, colour: 'red' },
  { ...standard, id: '', standard: 'medium', name: 'Medium', dueInDays: 2, colour: 'amber', isDefault: true },
  { ...standard, id: '', standard: 'low', name: 'Low', dueInDays: 7, colour: 'blue' },
];
