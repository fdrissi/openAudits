import { useEffect, useId, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { ReminderAsk, ReminderQuestion, ReminderSend, ReminderSize } from '../api/types';
import { newId } from '../ids';
import { Button } from './Button';
import { CheckRow } from './CheckRow';
import { Notice } from './Notice';
import { Sheet } from './Sheet';

const count = (n: number, one: string, many = `${one}s`) => `${n.toLocaleString('en-GB')} ${n === 1 ? one : many}`;

// Why some of the chosen ones are left out, each reason with its number.
function leftOut({ closed, waiting, noAddress, gone }: ReminderQuestion): string[] {
  const line = (n: number, one: string, many: string) => (n === 0 ? [] : [`${n.toLocaleString('en-GB')} ${n === 1 ? one : many}`]);
  return [
    ...line(closed, 'is closed already.', 'are closed already.'),
    ...line(waiting, 'waits for your approval.', 'wait for your approval.'),
    ...line(noAddress, 'is with somebody whose account is switched off. Give it to somebody else.', 'are with people whose accounts are switched off. Give them to somebody else.'),
    ...line(gone, 'is not there any more.', 'are not there any more.'),
  ];
}

type Props = { actions: string[]; onSent: () => void; onClose: () => void };

// Says who would get an email before any goes, and what came of it.
export function ReminderSheet({ actions, onSent, onClose }: Props) {
  const heading = useId();
  // One id for this question, so that a press that is sent twice is one reminder.
  const [id] = useState(newId);
  const [question, setQuestion] = useState<ReminderQuestion | null>(null);
  const [again, setAgain] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [sent, setSent] = useState<ReminderSize | null>(null);

  async function ask() {
    setProblem('');
    try {
      setQuestion(await request<ReminderQuestion>('POST', '/api/actions/reminder', { actions } satisfies ReminderAsk));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.detail.fields['actions'] ?? error.message);
    }
  }
  useEffect(() => void ask(), []);

  async function send({ seen }: ReminderQuestion, again: boolean) {
    setBusy(true);
    setProblem('');
    try {
      setSent(await request<ReminderSize>('PUT', `/api/actions/reminders/${id}`, { actions, again, seen } satisfies ReminderSend));
      onSent();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    }
    setBusy(false);
  }

  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => (
        <>
          <h2 id={heading} tabIndex={-1} className="text-section font-semibold">
            {sent ? (sent.people > 0 ? 'Reminder on its way' : 'Nothing was sent') : 'Send reminder'}
          </h2>
          {sent ? (
            <p role="status">
              {sent.people > 0
                ? `${count(sent.people, 'person gets', 'people get')} an email in the next minute, about ${count(sent.actions, 'action')} in all. If one cannot be sent, the action says so.`
                : 'Somebody sent a reminder about these a moment ago.'}
            </p>
          ) : (
            question && <Asked question={question} again={again} onAgain={setAgain} />
          )}
          {!question && !problem && <p className="text-secondary">Looking up who gets an email</p>}
          <Notice look="problem">{problem}</Notice>
          {!question && problem && <Button onClick={ask}>Try again</Button>}
          {!sent && question && question.all.actions > 0 && (
            <Button disabled={busy} onClick={() => send(question, again || question.new.actions === 0)}>
              {question.new.actions === 0 ? 'Send another reminder' : `Send to ${count((again ? question.all : question.new).people, 'person', 'people')}`}
            </Button>
          )}
          <Button look="secondary" onClick={close}>
            {sent || question?.all.actions === 0 ? 'Close' : 'Cancel'}
          </Button>
        </>
      )}
    </Sheet>
  );
}

type AskedProps = { question: ReminderQuestion; again: boolean; onAgain: (again: boolean) => void };

function Asked({ question, again, onAgain }: AskedProps) {
  const { all, new: fresh } = question;
  const today = all.actions - fresh.actions;
  const { people, actions } = again || fresh.actions === 0 ? all : fresh;
  const reasons = leftOut(question);
  return (
    <>
      {all.actions === 0 ? (
        <p>There is nothing to remind anybody of.</p>
      ) : fresh.actions === 0 ? (
        <p>{`${actions === 1 ? 'There was a reminder about this today already.' : 'There was a reminder about all of these today already.'} ${sizeText(people, actions)}`}</p>
      ) : (
        <p>{sizeText(people, actions)}</p>
      )}
      {fresh.actions > 0 && today > 0 && (
        <div className="-mx-4 border-t border-hairline">
          <CheckRow
            name={`Also the ${count(today, 'action')} with a reminder today`}
            detail="Left out unless you tick this, so that nobody gets two in one day."
            checked={again}
            onChange={onAgain}
          />
        </div>
      )}
      {reasons.length > 0 && (
        <div className="text-small text-secondary">
          <p>Left out:</p>
          <ul className="list-disc pl-5">
            {reasons.map((reason) => (
              <li key={reason}>{reason}</li>
            ))}
          </ul>
        </div>
      )}
    </>
  );
}

const sizeText = (people: number, actions: number) =>
  people === 1 ? `1 person gets an email about ${count(actions, 'action')}.` : `${count(people, 'person', 'people')} get one email each, about ${count(actions, 'action')} in all.`;
