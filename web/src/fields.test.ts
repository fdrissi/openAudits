import { expect, test } from 'vitest';
import type { ExtraField } from './api/types';
import { fieldProblems, fieldsAt, fieldsOf, filledIn } from './fields';
import { fieldDetails, fieldDraft, fieldFormProblems, tagDetails, tagProblems } from './ruleForms';

const field = (part: Partial<ExtraField>): ExtraField => ({
  id: 'shift', version: 1, checklistId: '', departmentId: '', name: 'shift', label: 'Shift', type: 'text', choices: [], inList: false, required: false, ...part,
});

test('only the fields of the checklist and the department are asked for', () => {
  const all = [field({}), field({ id: 'one', checklistId: 'c1' }), field({ id: 'two', departmentId: 'd1' }), field({ id: 'both', checklistId: 'c1', departmentId: 'd1' })];
  const ids = (checklist?: string, department?: string) => fieldsAt(all, checklist, department).map(({ id }) => id);
  expect(ids('c1', 'd1')).toEqual(['shift', 'one', 'two', 'both']);
  expect(ids('c1')).toEqual(['shift', 'one']);
  expect(ids('c2', 'd1')).toEqual(['shift', 'two']);
  expect(fieldsAt(undefined, 'c1')).toEqual([]);
});

test('an audit keeps the fields it started with, and gets the required ones that came since', () => {
  const kept = { id: 'shift', version: 1, label: 'Shift', type: 'text' as const, value: 'Early' };
  const audit = { checklistId: 'c1', site: {}, fields: [kept] };
  const now = [field({ version: 2, label: 'Which shift', required: true }), field({ id: 'new', required: true }), field({ id: 'optional' }), field({ id: 'elsewhere', checklistId: 'c2', required: true })];
  const asked = fieldsOf(audit, now);
  expect(asked.map(({ id, label, version, value, required }) => [id, label, version, value, required])).toEqual([
    ['shift', 'Shift', 1, 'Early', true],
    ['new', 'Shift', 1, '', true],
  ]);
  // One that is archived now is not required any more.
  expect(fieldsOf(audit, [])).toEqual([{ ...kept, required: false }]);
});

test('what is wrong and what is kept', () => {
  const asked = fieldsAt([field({ required: true }), field({ id: 'zone', type: 'list', choices: ['Bar', 'Hall'], required: true }), field({ id: 'covers', type: 'number' })], 'c1');
  expect(fieldProblems(asked)).toEqual({ shift: 'Fill this in.', zone: 'Choose one from the list.' });
  const typed = { shift: '  Early  shift ', zone: 'Bar', covers: '12,50' };
  expect(fieldProblems(asked, typed)).toEqual({});
  expect(filledIn(asked, typed).map(({ value }) => value)).toEqual(['Early shift', 'Bar', '12.5']);
  expect(filledIn(asked, {})[0]).not.toHaveProperty('required');
  expect(fieldProblems(asked, { ...typed, covers: 'many' })).toEqual({ covers: 'Type a number, such as 12 or 12.5.' });
  // Why the server refused a value goes when another one is typed.
  const refused = asked.map((one) => ({ ...one, refused: 'No.' }));
  expect(filledIn(refused, { shift: 'Late' }).map(({ refused }) => refused)).toEqual([undefined, 'No.', 'No.']);
});

test('the forms of Rules say what is missing before they send anything', () => {
  const draft = fieldDraft(null);
  expect(Object.keys(fieldFormProblems(draft))).toEqual(['checklistId', 'name', 'label', 'type']);
  const list = { ...draft, checklistId: 'every', name: 'zone', label: 'Zone', type: 'list' as const, choices: 'Bar, ,' };
  expect(fieldFormProblems(list)).toEqual({ choices: 'Type at least two choices.' });
  expect(fieldDetails({ ...list, choices: 'Bar, Hall ,\nYard' })).toMatchObject({ checklistId: '', choices: ['Bar', 'Hall', 'Yard'] });
  expect(fieldDetails({ ...list, type: 'text' }).choices).toEqual([]);
  expect(tagProblems({ checklistId: '', code: ' ', description: '' })).toEqual({ checklistId: 'Pick a checklist.', code: 'Type a code.', description: 'Type a description.' });
  expect(tagDetails({ checklistId: 'every', code: 'FS', description: 'Food safety' }).checklistId).toBe('');
});
