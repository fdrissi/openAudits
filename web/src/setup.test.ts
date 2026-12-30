import { expect, test } from 'vitest';
import type { FixerRow, PriorityRow, SiteDetails, SiteRow, TagCategoryRow } from './api/types';
import { categoryDraft, choices, counted, every, fixerDetails, fixerDraft, hoursText, priorityDetails, priorityDraft, priorityProblems, siteDetails, siteDraft, siteProblems } from './setup';
import { ownZone } from './timeZones';

const details: SiteDetails = {
  name: 'Harbour Street', departmentId: 'cafes', code: 'HS', address: '12 Harbour Street', postcode: 'NT1 4HS', timeZone: 'Europe/London', latitude: 0, longitude: -1.5,
  to: ['tom@northside.example', 'priya@northside.example'], cc: [], bcc: ['archive@northside.example'], tagIds: ['north'], usualFixerId: 'f1',
};
const site: SiteRow = { ...details, id: 'hs', archived: false, usualAuditor: '', lastDate: '', lastScore: null, lastResult: 'none' };

test('sends a site back as it was when nothing changed', () => {
  expect(siteDetails(siteDraft(site))).toEqual(details);
});

test('starts a new site with the time zone of this browser and no position', () => {
  expect(siteDraft(null)).toMatchObject({ name: '', timeZone: ownZone(), latitude: '', to: '' });
  expect(siteDetails(siteDraft(null))).toMatchObject({ latitude: null, longitude: null, to: [], tagIds: [] });
});

test('says what is no number before it sends a site', () => {
  const at = (latitude: string, longitude: string) => siteProblems({ ...siteDraft(site), latitude, longitude });
  expect(at('51.5', ' -0.1276 ')).toEqual({});
  expect(at('', '')).toEqual({});
  expect(at('north', '')).toEqual({ latitude: 'Type a number, such as 51.5072.' });
  expect(at('51,5', '0 W')).toEqual({ latitude: 'Type a number, such as 51.5072.', longitude: 'Type a number, such as -0.1276.' });
});

test('takes the emails of a fixer apart, also with spaces and semicolons', () => {
  const row = { userId: '', name: 'Sam Repair', email: 'sam@repairs.example', cc: ['a@b.example', 'c@d.example'], departmentId: '', approvalRequired: true, isDefault: false } as FixerRow;
  expect(fixerDraft(row).cc).toBe('a@b.example, c@d.example');
  expect(fixerDetails({ ...fixerDraft(row), cc: ' a@b.example;c@d.example ,' }).cc).toEqual(['a@b.example', 'c@d.example']);
  expect(fixerDetails(fixerDraft(null))).toMatchObject({ cc: [], approvalRequired: false });
});

test('asks for what a priority needs before it is sent', () => {
  const start = priorityDraft(null);
  expect(priorityProblems(start)).toEqual({ checklistId: 'Pick a checklist.', name: 'Type a name.', dueInDays: 'Type a whole number from 0 to 365.' });
  expect(priorityProblems({ ...start, checklistId: every, name: 'Soon', dueInDays: 0 })).toEqual({});
  expect(priorityProblems({ ...start, checklistId: every, name: 'Soon', dueInDays: 366 })).toEqual({ dueInDays: 'Type a whole number from 0 to 365.' });
  const row: PriorityRow = { id: 'p', archived: false, checklistId: '', name: 'High', departmentId: '', dueInDays: 1, colour: 'red', isDefault: false };
  expect(priorityDraft(row).checklistId).toBe(every);
  expect({ id: 'p', archived: false, ...priorityDetails(priorityDraft(row)) }).toEqual(row);
  expect(priorityDetails(priorityDraft({ ...row, checklistId: 'food' })).checklistId).toBe('food');
});

test('starts a category for sites, and keeps what one has', () => {
  expect(categoryDraft(null)).toEqual({ name: '', description: '', shownOn: 'sites', active: true, tags: [] });
  const row = { id: 'region', name: 'Region', description: 'Where', shownOn: 'people', active: false, tags: [{ id: 'n', name: 'North', archived: true }] } as TagCategoryRow;
  expect({ id: 'region', ...categoryDraft(row) }).toEqual(row);
});

test('writes hours, counts and what can be chosen', () => {
  const hours = (usualStart: string, usualFinish: string) => hoursText({ usualStart, usualFinish });
  expect([hours('07:00', '17:00'), hours('07:00', ''), hours('', '17:00'), hours('', '')]).toEqual(['07:00 to 17:00', 'From 07:00', 'Until 17:00', 'Not set']);
  expect([counted(0, 'site'), counted(1, 'site'), counted(5000, 'site'), counted(2, 'address', 'addresses')]).toEqual(['0 sites', '1 site', '5,000 sites', '2 addresses']);
  const rows = [{ id: 'a', name: 'Cafes', archived: false }, { id: 'b', name: 'Kiosks', archived: true }];
  expect(choices(rows, '')).toEqual([{ value: 'a', label: 'Cafes' }]);
  expect(choices(rows, 'b')).toEqual([{ value: 'a', label: 'Cafes' }, { value: 'b', label: 'Kiosks (archived)' }]);
});
