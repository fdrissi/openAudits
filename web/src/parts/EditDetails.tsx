import { useEffect, useId, useState, type FormEvent } from 'react';
import { ApiError, request } from '../api/client';
import type { AuditChange, AuditEditing, AuditRow, EditAudit, NamedChoice } from '../api/types';
import { changeText } from '../changes';
import type { Typed } from '../fields';
import type { Problems } from '../setup';
import { statusNames } from '../useAudits';
import { sentence } from '../wording';
import { Button } from './Button';
import { CheckRow } from './CheckRow';
import { ExtraFields } from './ExtraFields';
import { LinkButton } from './LinkButton';
import { Notice } from './Notice';
import { SelectField } from './SelectField';
import { Sheet } from './Sheet';
import { TextField } from './TextField';

type Form = Omit<EditAudit, 'rev' | 'fields'> & { fields: Typed };

const formOf = ({ auditor, inCharge, date }: AuditEditing): Form => ({ auditorId: auditor.id, inChargeId: inCharge?.id ?? '', date, fields: {} });

// Whoever is there now can be somebody who could not be chosen any more.
const choicesOf = (list: NamedChoice[], now: NamedChoice | undefined) =>
  [...(now && !list.some(({ id }) => id === now.id) ? [now] : []), ...list].map(({ id, name }) => ({ value: id, label: name }));

type Props = {
  audit: AuditRow;
  // email is whether the person wants to send the report again.
  onSaved: (email: boolean) => void;
  onClose: () => void;
};

// Corrects who did an audit, who was in charge and the day. The answers and the score stay.
export function EditDetails({ audit: { id }, onSaved, onClose }: Props) {
  const heading = useId();
  const [now, setNow] = useState<AuditEditing | null>(null);
  const [form, setForm] = useState<Form>({ auditorId: '', inChargeId: '', date: '', fields: {} });
  const [email, setEmail] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [wrong, setWrong] = useState<Problems>({});
  // What somebody else changed while this was open.
  const [theirs, setTheirs] = useState<AuditChange[]>([]);

  function show(editing: AuditEditing) {
    setNow(editing);
    setForm(formOf(editing));
  }
  async function call(work: () => Promise<void>) {
    setBusy(true);
    setProblem('');
    setWrong({});
    try {
      await work();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const { editing, fields } = error.detail;
      setProblem(Object.keys(fields).length > 0 ? '' : error.message);
      setWrong(fields);
      if (editing) {
        setTheirs(editing.changes.slice(0, editing.rev - (now?.rev ?? 0)));
        show(editing);
      }
    }
    setBusy(false);
  }
  const load = () => call(async () => show(await request<AuditEditing>('GET', `/api/audits/${id}/details`)));
  useEffect(() => void load(), []);

  const change = (some: Partial<Form>) => {
    setForm({ ...form, ...some });
    setWrong(Object.fromEntries(Object.entries(wrong).filter(([field]) => !(field in some) && !(some.fields && field.startsWith('fields.')))));
  };
  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => {
        async function save(event: FormEvent) {
          event.preventDefault();
          if (busy || !now) return;
          await call(async () => {
            await request<AuditEditing>('PUT', `/api/audits/${id}/details`, { ...form, rev: now.rev } satisfies EditAudit);
            onSaved(email);
            close();
          });
        }
        return (
          <form noValidate className="flex flex-col gap-4 *:empty:-mb-4" onSubmit={save}>
            <div>
              <h2 id={heading} tabIndex={-1} className="text-section font-semibold">
                Edit details
              </h2>
              {now && <p className="text-small break-words text-secondary">{`${now.checklistName}, ${now.siteName}`}</p>}
            </div>
            {!now && !problem && <p className="text-secondary">Loading</p>}
            <Notice look="problem">{problem}</Notice>
            {theirs.length > 0 && (
              <ul className="list-disc pl-5 text-small break-words">
                {theirs.map((change, i) => (
                  <li key={i}>{sentence(`${change.byName} changed the ${changeText(change)}`)}</li>
                ))}
              </ul>
            )}
            {now && (
              <>
                <SelectField label="Auditor" required options={choicesOf(now.auditors, now.auditor)} value={form.auditorId} error={wrong['auditorId']} onChange={(auditorId) => change({ auditorId })} />
                <SelectField
                  label="Person in charge"
                  options={[{ value: '', label: 'Nobody' }, ...choicesOf(now.people, now.inCharge)]}
                  value={form.inChargeId}
                  error={wrong['inChargeId']}
                  onChange={(inChargeId) => change({ inChargeId })}
                />
                <TextField label="Audit date" type="date" required max={now.lastDate} value={form.date} error={wrong['date']} onChange={(date) => change({ date })} />
                <ExtraFields
                  asked={now.fields.map((field) => ({ ...field, required: false }))}
                  typed={form.fields}
                  problems={Object.fromEntries(now.fields.map(({ id }) => [id, wrong[`fields.${id}`]]))}
                  onChange={(fields) => change({ fields })}
                />
                <div className="flex flex-wrap items-center gap-x-4 text-small text-secondary">
                  <p className="min-w-60 flex-1">{`Status: ${statusNames[now.status]}. Answers, score and signature stay as they are. The report says what was changed, when and by whom.`}</p>
                  {now.decides && (
                    <LinkButton look="text" className="-mx-2" to={`/audits/${id}/approve`}>
                      Approve or send back
                    </LinkButton>
                  )}
                </div>
                {now.status === 'finished' && (
                  <div className="-mx-4 border-t border-hairline">
                    <CheckRow name="Email the report again" detail="You choose who gets it after saving." checked={email} onChange={setEmail} />
                  </div>
                )}
                <Button type="submit" aria-disabled={busy}>
                  {busy ? 'Saving' : 'Save'}
                </Button>
              </>
            )}
            {!now && problem && <Button onClick={() => void load()}>Try again</Button>}
            <Button look="secondary" onClick={close}>
              Cancel
            </Button>
          </form>
        );
      }}
    </Sheet>
  );
}
