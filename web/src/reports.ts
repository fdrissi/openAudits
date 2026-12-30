import type { AuditFilter, AuditResult, AuditRow, AuditStatus, Download, FieldChoice, FieldType, LeftOut, Site } from './api/types';
import { dayAfter, dayAt, dayInWords, timeAt } from './dates';
import { fieldValue } from './fields';
import { matches } from './search';
import { counted } from './setup';

// What the list of reports can be narrowed down to. The address of the page and the server call them the same.
const names = ['search', 'days', 'from', 'to', 'department', 'site', 'checklist', 'auditor', 'status', 'result', 'archived'] as const;

// An extra field has its id in its name.
const field = 'f.';
export const nameOf = (id: string) => `${field}${id}` as const;

export type Narrow = Record<(typeof names)[number], string> & Record<`${typeof field}${string}`, string>;

export function narrowOf(address: string): Narrow {
  const all = new URLSearchParams(address);
  return Object.fromEntries([...names.map((name) => [name, all.get(name) ?? '']), ...[...all].filter(([name]) => name.startsWith(field))]) as Narrow;
}

// The extra fields that are set, by their id.
const fieldsOf = (narrow: Narrow) => Object.entries(narrow).flatMap(([name, value]) => (name.startsWith(field) && value ? [[name.slice(field.length), value] as const] : []));

// The search part of an address with only what is set.
export const queryOf = (narrow: Record<string, string>) => String(new URLSearchParams(Object.entries(narrow).filter(([, value]) => value)));

// The same for a job, which has no address.
export function filterOf(narrow: Narrow): AuditFilter {
  const { search, days, from, to, department, site, checklist, auditor, status, result, archived } = narrow;
  const fields = fieldsOf(narrow);
  return {
    search,
    days: Number(days),
    from,
    to,
    departmentId: department,
    siteId: site,
    checklistId: checklist,
    auditorId: auditor,
    ...(status && { status: status as AuditStatus }),
    ...(result && { result: result as AuditResult }),
    archived: archived === '1',
    ...(fields.length > 0 && { fields: Object.fromEntries(fields) }),
  };
}

// Whether an audit on this phone belongs in the list, as the server says it. The list looks at the search and the
// status itself.
export function fitsNarrow(row: AuditRow, narrow: Narrow, sites: Site[], fields: FieldChoice[], now: Date): boolean {
  const { days, from, to, department, site, checklist, auditor, result } = narrow;
  const today = () => dayAt(now, sites.find(({ id }) => id === row.siteId)?.timeZone ?? 'UTC');
  const closed = row.status === 'waiting' || row.status === 'finished';
  return (
    (!days || row.date >= dayAfter(today(), 1 - Number(days))) &&
    (!from || row.date >= from) &&
    (!to || row.date <= to) &&
    (!department || row.departmentId === department) &&
    (!site || row.siteId === site) &&
    (!checklist || row.checklistId === checklist) &&
    (!auditor || row.auditorId === auditor) &&
    (!result || (closed && (result === 'failed') === (row.result === 'failed'))) &&
    fieldsOf(narrow).every(([id, says]) => fitsField(row.fields?.find((one) => one.id === id)?.value ?? '', says, fields.find((one) => one.id === id)?.type))
  );
}

// A choice and a number have to be the same, a text only has to have it in it.
function fitsField(value: string, says: string, type?: FieldType): boolean {
  if (type === 'list') return value === says;
  if (type === 'number') return value !== '' && value === fieldValue(type, [], says).kept;
  return matches(says, value);
}

// How many names a reason is said with.
const named = 5;

// The ones that something was not done for, each reason once with the reports or photos that it is about.
export function reasonsOf(leftOut: LeftOut[], one = 'report'): { reason: string; those: string }[] {
  const reasons = [...new Set(leftOut.map(({ reason }) => reason))];
  return reasons.map((reason) => {
    const all = leftOut.filter((one) => one.reason === reason);
    const known = all.flatMap(({ name }) => name || []);
    const rest = all.length - Math.min(known.length, named);
    const more = known.length === 0 ? counted(rest, one) : `and ${rest} more`;
    return { reason, those: [known.slice(0, named).join('; '), rest > 0 ? more : ''].filter(Boolean).join(' ') };
  });
}

// What is in a file that has one thing for each that was asked for.
export const pieceOf = { pdfs: 'PDF', photos: 'photo' };

// What a file has in it, such as "34 PDFs".
export const contentsText = ({ kind, what, total }: Pick<Download, 'kind' | 'what' | 'total'>) =>
  kind !== 'export' ? counted(total, pieceOf[kind]) : `${what === 'answers' ? 'every answer' : 'a summary'} of ${counted(total, 'report')}`;

// Until when a file is there, such as "tomorrow 14:20".
export function untilText(until: string, now: Date, timeZone: string): string {
  const end = new Date(until);
  const [day, today] = [dayAt(end, timeZone), dayAt(now, timeZone)];
  return `${day === today ? 'today' : day === dayAfter(today, 1) ? 'tomorrow' : dayInWords(end, timeZone)} ${timeAt(end, timeZone)}`;
}
