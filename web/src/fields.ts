import type { AuditField, ExtraField, FieldType } from './api/types';
import { validAddress } from './send';
import type { Problems } from './setup';
import type { LocalField } from './store/db';
import { characters } from './validation';

// The extra fields that people fill in when an audit starts, until it is finished.

const maxValue = 200;

// What is kept of a value that somebody filled in, or what is wrong with it. FieldValue in internal/validation has the
// same rules, and testdata/fields the cases for both.
export function fieldValue(type: FieldType, choices: string[], value: string): { kept: string; problem: string } {
  const text = value.trim().replace(/\s+/g, ' ');
  const wrong = (problem: string) => ({ kept: '', problem });
  if (!text) return wrong('');
  if (type === 'email' && !validAddress(text)) return wrong('Type an email address, such as name@company.example.');
  if (type === 'number') {
    const parts = /^(-?)0*(\d{1,15})(?:\.(\d{1,10}))?$/.exec(text.replace(',', '.'));
    if (!parts) return wrong('Type a number, such as 12 or 12.5.');
    const rest = (parts[3] ?? '').replace(/0+$/, '');
    const whole = parts[2]!;
    return { kept: `${whole === '0' && !rest ? '' : parts[1]}${whole}${rest && `.${rest}`}`, problem: '' };
  }
  if (type === 'list' && !choices.includes(text)) return wrong('Choose one from the list.');
  return characters(text) > maxValue ? wrong('Use up to 200 characters.') : { kept: text, problem: '' };
}

// An extra field in a form.
export type Asked = LocalField & { required: boolean };

// What was typed, by the id of the field.
export type Typed = Record<string, string>;

// The fields in use for an audit of this checklist at this site.
export function fieldsAt(all: ExtraField[] = [], checklistId = '', departmentId = ''): Asked[] {
  return all
    .filter((field) => (!field.checklistId || field.checklistId === checklistId) && (!field.departmentId || field.departmentId === departmentId))
    .map(({ id, version, label, type, choices, inList, required }) => ({ id, version, label, type, choices, inList, required, value: '' }));
}

type Audit = { checklistId: string; site: { departmentId?: string }; fields?: AuditField[] };

// The fields of an audit that is not finished, as they were when it started, and the required ones that came since then.
export function fieldsOf({ checklistId, site, fields = [] }: Audit, all: ExtraField[] = []): Asked[] {
  const now = fieldsAt(all, checklistId, site.departmentId);
  return [
    ...fields.map((field) => ({ ...field, required: now.some(({ id, required }) => required && id === field.id) })),
    ...now.filter(({ id, required }) => required && !fields.some((field) => field.id === id)),
  ];
}

// What is wrong with a form, by the id of the field.
export function fieldProblems(asked: Asked[], typed: Typed = {}): Problems {
  return Object.fromEntries(
    asked.flatMap(({ id, type, choices = [], value, required }) => {
      const { kept, problem } = fieldValue(type, choices, typed[id] ?? value);
      const wrong = problem || (required && !kept ? (type === 'list' ? 'Choose one from the list.' : 'Fill this in.') : '');
      return wrong ? [[id, wrong]] : [];
    }),
  );
}

// The fields as they are kept. Why the server refused a value goes with that value.
export function filledIn(asked: Asked[], typed: Typed): LocalField[] {
  return asked.map(({ required: _, refused, ...field }) => {
    const typedNow = typed[field.id];
    return typedNow === undefined ? { ...field, ...(refused && { refused }) } : { ...field, value: fieldValue(field.type, field.choices ?? [], typedNow).kept };
  });
}
