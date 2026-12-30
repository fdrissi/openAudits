import type { ExtraFieldDetails, ExtraFieldRow, FieldType, ReportTagDetails, ReportTagRow } from './api/types';
import { every, type Problems } from './setup';

// The forms for extra fields and report tags: what is in them, and what they send. Neither has a checklist chosen at
// first, and setup.ts says what stands for every one.

export const typeNames: Record<FieldType, string> = { text: 'Text', number: 'Number', email: 'Email', list: 'List' };

// The choices are one text while they are typed.
export type FieldDraft = Omit<ExtraFieldDetails, 'choices' | 'type'> & { type: FieldType | ''; choices: string };

const idOf = (checklistId: string) => (checklistId === every ? '' : checklistId);

export function fieldDraft(row: ExtraFieldRow | null): FieldDraft {
  if (!row) return { checklistId: '', departmentId: '', name: '', label: '', type: '', choices: '', inList: true, required: false };
  const { checklistId, departmentId, name, label, type, choices, inList, required } = row;
  return { checklistId: checklistId || every, departmentId, name, label, type, choices: choices.join(', '), inList, required };
}

const choicesIn = (text: string) => text.split(/[,\n]/).flatMap((choice) => choice.trim() || []);

// What the server cannot say: it never gets a form without a checklist or without a type.
export function fieldFormProblems({ checklistId, name, label, type, choices }: FieldDraft): Problems {
  return {
    ...(!checklistId && { checklistId: 'Pick a checklist.' }),
    ...(!name.trim() && { name: 'Type a field name.' }),
    ...(!label.trim() && { label: 'Type a label.' }),
    ...(!type && { type: 'Pick a type.' }),
    ...(type === 'list' && choicesIn(choices).length < 2 && { choices: 'Type at least two choices.' }),
  };
}

export const fieldDetails = ({ checklistId, type, choices, ...rest }: FieldDraft): ExtraFieldDetails => ({
  ...rest,
  checklistId: idOf(checklistId),
  type: type || 'text',
  choices: type === 'list' ? choicesIn(choices) : [],
});

export function tagDraft(row: ReportTagRow | null): ReportTagDetails {
  if (!row) return { checklistId: '', code: '', description: '' };
  const { checklistId, code, description } = row;
  return { checklistId: checklistId || every, code, description };
}

export function tagProblems({ checklistId, code, description }: ReportTagDetails): Problems {
  return {
    ...(!checklistId && { checklistId: 'Pick a checklist.' }),
    ...(!code.trim() && { code: 'Type a code.' }),
    ...(!description.trim() && { description: 'Type a description.' }),
  };
}

export const tagDetails = (draft: ReportTagDetails): ReportTagDetails => ({ ...draft, checklistId: idOf(draft.checklistId) });

// How long the code of a new tag can be.
export const maxTagCode = 8;
