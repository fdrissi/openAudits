import type { AuditChange } from './api/types';
import { dayText } from './dates';

const changed: Record<AuditChange['kind'], string> = { auditor: 'auditor', in_charge: 'person in charge', date: 'date', field: '', design: '' };

export function changeText({ kind, label, before, after }: AuditChange): string {
  const [from, to] = [before, after].map((value) => (kind === 'date' && value ? dayText(value, true) : value));
  const how = from && to ? `from ${from} to ${to}` : to ? `set to ${to}` : `${from} taken out`;
  return `${label || changed[kind]}, ${how}`;
}

// How many changes a report tells of one by one.
const told = 3;

// What was changed after an audit was finished: each detail with who did it, and the last time the design was.
export function changesText(changes: AuditChange[] = [], when: (moment: string) => string): string[] {
  const details = changes.filter(({ kind }) => kind !== 'design');
  const design = changes.find(({ kind }) => kind === 'design');
  return [
    ...details.slice(0, told).map((change) => `Details changed on ${when(change.at)} by ${change.byName}: ${changeText(change)}`),
    ...(details.length > told ? [`and ${details.length - told} more`] : []),
    ...(design ? [`Design changed on ${when(design.at)}`] : []),
  ];
}
