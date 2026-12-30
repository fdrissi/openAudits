import { useState, type ReactNode } from 'react';
import { chosen, draftProblem, siteDay, statusName, type Draft } from '../actions';
import type { ActionDetail } from '../api/types';
import { dayAt } from '../dates';
import { maxText, validDate } from '../validation';
import { Button } from './Button';
import { Choice } from './Choice';
import { Icon } from './Icon';
import { Notice } from './Notice';
import { TextArea } from './TextArea';
import { TextField } from './TextField';

// What the person who fixes an action writes about it. The same for somebody who signed in and for a link.

export type NewPhoto = { id: string; picture: ReactNode; problem: string };

type Props = {
  action: ActionDetail;
  now: Date;
  draft: Draft;
  onDraft: (draft: Draft) => void;
  photos: NewPhoto[];
  // Says what did not work, in words.
  onAdd: (chosen: File[]) => Promise<string>;
  onRemove: (id: string) => void;
};

const states = [
  { value: 'open', name: 'Open' },
  { value: 'in_progress', name: 'In progress' },
  { value: 'closed', name: 'Fixed' },
] as const;

export function FixForm({ action, now, draft, onDraft, photos, onAdd, onRemove }: Props) {
  const [problem, setProblem] = useState('');
  const today = dayAt(now, action.timeZone);
  const status = chosen(draft, action);
  const fixed = status === 'closed';
  return (
    <section aria-label="Your work" className="flex flex-col gap-6 bg-surface p-4">
      <TextArea label="Comments" required maxLength={maxText} placeholder="Write what you did" value={draft.text} onChange={(text) => onDraft({ ...draft, text })} />
      <section aria-labelledby="fix-photos" className="flex flex-col gap-3">
        <h2 id="fix-photos" className="font-medium">
          Photos of the fix
          {fixed && action.fix.length === 0 && (
            <span aria-hidden="true" className="text-fail">
              {' *'}
            </span>
          )}
        </h2>
        {photos.length > 0 && (
          <ul className="flex flex-col gap-3">
            {photos.map(({ id, picture, problem }) => (
              <li key={id} className="flex items-center gap-3">
                {picture}
                <p className="min-w-0 flex-1 text-small font-semibold break-words text-fail">{problem && `Could not be sent. ${problem}`}</p>
                <Button look="text" onClick={() => onRemove(id)}>
                  Remove
                </Button>
              </li>
            ))}
          </ul>
        )}
        <label className="relative flex min-h-12 cursor-pointer items-center justify-center gap-2 rounded-control border border-control bg-surface px-4 font-semibold has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-link">
          <Icon name="camera" />
          Add photo
          <input
            type="file"
            multiple
            accept="image/*,.heic,.heif"
            onChange={(e) => {
              const picked = [...(e.target.files ?? [])];
              // So that the same one can be chosen again.
              e.target.value = '';
              setProblem('');
              void onAdd(picked).then(setProblem);
            }}
            className="sr-only"
          />
        </label>
        <Notice look="problem">{problem}</Notice>
      </section>
      <div role="group" aria-label="New status" className="flex flex-col gap-2">
        <p aria-hidden="true" className="font-medium">
          New status
        </p>
        <div className="grid grid-cols-3 gap-2 max-[18rem]:grid-cols-1">
          {states.map(({ value, name }) => (
            <Choice key={value} chosen={status === value} onChoose={() => onDraft({ ...draft, status: value, date: value === 'closed' ? draft.date || today : draft.date })}>
              {name}
            </Choice>
          ))}
        </div>
      </div>
      {fixed && (
        <TextField
          label="Date fixed"
          type="date"
          required
          max={today}
          value={draft.date}
          error={draft.date > today ? 'Pick today or an earlier day.' : undefined}
          onChange={(date) => onDraft({ ...draft, date })}
        />
      )}
    </section>
  );
}

type FooterProps = Pick<Props, 'action' | 'now' | 'draft' | 'photos'> & { busy?: boolean; onSend: () => void };

// Sends the form, or says what is missing.
export function SendFix({ action, now, draft, photos, busy = false, onSend }: FooterProps) {
  const fixed = chosen(draft, action) === 'closed';
  const problem = photos.some(({ problem }) => problem)
    ? 'Remove the photo that could not be sent'
    : draftProblem(draft, action, action.fix.length + photos.length, dayAt(now, action.timeZone));
  const name = !fixed ? 'Save progress' : action.needsApproval ? 'Send for approval' : 'Close action';
  const hint = !fixed
    ? `The action stays open. ${action.giverName} sees your progress.`
    : action.needsApproval
      ? 'Approval is on. It shows as Waiting for approval until somebody checks it.'
      : 'This closes the action.';
  return (
    <>
      <p className="text-small break-words text-secondary">{hint}</p>
      <Button disabled={busy || problem !== ''} onClick={onSend}>
        {busy ? 'Saving' : problem || name}
      </Button>
    </>
  );
}

// After it was sent, until something new is written. where is what else there is to do.
export function Sent({ action, unsent = '', where }: { action: ActionDetail; unsent?: string; where?: ReactNode }) {
  const { status, giverName } = action;
  const text = status === 'waiting' ? 'It closes once somebody approves it, or it comes back to you.' : `${giverName} can see what you wrote.`;
  return (
    <>
      <div role="status" className="break-words">
        <h2 className="text-section font-semibold">{`Status: ${statusName[status]}`}</h2>
        <p className="text-small text-secondary">{unsent || text}</p>
      </div>
      {where}
    </>
  );
}

type TimeProps = { action: ActionDetail; now: Date; mayAsk: boolean; onAsk: (date: string, reason: string) => Promise<boolean> };

// Asks for a later due date, or shows that somebody did.
export function MoreTime({ action, now, mayAsk, onAsk }: TimeProps) {
  const [asking, setAsking] = useState(false);
  const [date, setDate] = useState('');
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const { request, dueDate, timeZone } = action;
  const due = siteDay(dueDate, timeZone, now);

  async function ask() {
    setBusy(true);
    if (await onAsk(date, reason)) {
      setAsking(false);
      setDate('');
      setReason('');
    }
    setBusy(false);
  }

  if (request) {
    const until = siteDay(request.date, timeZone, now);
    return (
      <section aria-label="More time" className="border-b border-hairline bg-tint px-4 py-3 break-words">
        <p className="font-semibold">{request.mine ? `You asked for more time, until ${until}.` : `${request.who} asks for more time, until ${until}.`}</p>
        <p className="whitespace-pre-line">{request.reason}</p>
        <p className="text-small text-secondary">{`The due date stays ${due} until this is answered.`}</p>
      </section>
    );
  }
  if (!mayAsk) return null;
  const today = dayAt(now, timeZone);
  const next = new Date(Date.parse(dueDate) + 86_400_000).toISOString().slice(0, 10);
  const earliest = next > today ? next : today;
  const missing = !validDate(date) || date < earliest ? `Pick ${siteDay(earliest, timeZone, now)} or later` : !reason.trim() ? 'Say why' : '';
  return (
    <section aria-label="More time" className="border-b border-hairline bg-surface px-4 py-2">
      <Button look="text" className="-mx-2" aria-expanded={asking} onClick={() => setAsking(!asking)}>
        Ask for more time
      </Button>
      {asking && (
        <div className="flex flex-col gap-4 pt-2 pb-2">
          <TextField label="New due date" type="date" required min={earliest} value={date} onChange={setDate} />
          <TextArea label="Why" required maxLength={maxText} value={reason} onChange={setReason} />
          <Button look="secondary" disabled={busy || missing !== ''} onClick={ask}>
            {missing || 'Send request'}
          </Button>
        </div>
      )}
    </section>
  );
}
