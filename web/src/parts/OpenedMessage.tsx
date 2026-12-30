import { useState } from 'react';
import { ApiError, request } from '../api/client';
import type { MessageDetail, MessageDetails, MessageRow, RemindOf } from '../api/types';
import { dayAfter, dayAt, dayText, timeAt } from '../dates';
import { newId } from '../ids';
import { countText, didText, everyDay, stateNames } from '../messages';
import { useSession } from '../session';
import { counted } from '../setup';
import { useFigures } from '../useFigures';
import { Button } from './Button';
import { Icon } from './Icon';
import { Notice } from './Notice';
import { ClosedPanel } from './SetUp';
import { Sheet } from './Sheet';

type NotLoadedProps = { title: string; problem: string; onAgain: () => void; onClose: () => void };

export function NotLoaded({ title, problem, onAgain, onClose }: NotLoadedProps) {
  return (
    <ClosedPanel title={title} onClose={onClose}>
      {problem ? (
        <>
          <p role="status">{problem}</p>
          <Button onClick={onAgain}>Try again</Button>
        </>
      ) : (
        <p className="text-secondary">Loading</p>
      )}
    </ClosedPanel>
  );
}

type Props = { row: MessageRow; onClose: () => void; onChanged: () => void; onCopy: (details: MessageDetails) => void };

// A published message, with who read it.
export function OpenedMessage({ row, onClose, onChanged, onCopy }: Props) {
  const { me } = useSession();
  // Empty for the one that the list counts.
  const [day, setDay] = useState('');
  const { figures: message, problem, again } = useFigures<MessageDetail>(`/api/messages/${row.id}${day && `?day=${day}`}`);
  const [asking, setAsking] = useState<'remind' | 'stop' | ''>('');
  const [note, setNote] = useState('');
  if (!message) return <NotLoaded title={row.title} problem={problem} onAgain={again} onClose={onClose} />;

  const { details, state, frequency, startOn, endOn, startTime, mustConfirm, readers, reminder } = message;
  const today = dayAt(new Date(), me.timeZone);
  const word = (one: string) => (one === today ? 'today' : dayText(one, one.slice(0, 4) !== today.slice(0, 4)));
  const running = state === 'planned' || state === 'running';
  const daily = frequency === 'daily';
  // A reminder is about today, also while an earlier day is shown.
  const reminds = day === '' || message.day === today;

  function changed(text: string) {
    setNote(text);
    setDay('');
    again();
    onChanged();
  }

  return (
    <ClosedPanel title={message.title} onClose={onClose}>
      <div className="-mt-4 text-small text-secondary">
        <p>{`${message.author}, ${word(startOn)} ${startTime}${everyDay({ frequency })} until ${word(endOn)}`}</p>
        <p>
          <span className="font-semibold text-ink">{stateNames[state]}</span>
          {message.stoppedAt && ` ${word(dayAt(new Date(message.stoppedAt), me.timeZone))} at ${timeAt(new Date(message.stoppedAt), me.timeZone)}`}
        </p>
        {message.to.length > 0 && <p className="wrap-anywhere">{`To whoever runs ${message.to.map(({ name }) => name).join(', ')}`}</p>}
      </div>
      <p className="w-full break-words whitespace-pre-line">{details.text}</p>
      <div className="flex w-full flex-col gap-2 border-t border-hairline pt-4">
        {daily && message.lastDay !== startOn && (
          <div className="flex items-center gap-1">
            <Button look="secondary" className="w-12" aria-label="Earlier day" disabled={message.day <= startOn} onClick={() => setDay(dayAfter(message.day, -1))}>
              <Icon name="back" className="-mx-2" />
            </Button>
            <span aria-live="polite" className="flex-1 text-center font-semibold">
              {message.day === today ? 'Today' : dayText(message.day)}
            </span>
            <Button look="secondary" className="w-12" aria-label="Later day" disabled={message.day >= message.lastDay} onClick={() => setDay(dayAfter(message.day, 1))}>
              <Icon name="forward" className="-mx-2" />
            </Button>
          </div>
        )}
        <h3 className="font-semibold">{countText(message)}</h3>
        <ul>
          {readers.map((person) => {
            const { text, late } = didText(person, mustConfirm);
            return (
              <li key={person.id} className="flex min-h-11 flex-wrap items-center justify-between gap-x-3">
                <span className="min-w-0 font-medium wrap-anywhere">{person.name}</span>
                <span className="text-small text-secondary">
                  <span className={late && running && !person.left ? 'text-warning' : ''}>{text}</span>
                  {person.left && ', no longer gets it'}
                </span>
              </li>
            );
          })}
        </ul>
      </div>
      <Notice look={problem ? 'problem' : 'plain'}>{problem || note}</Notice>
      {reminds && reminder.today && (
        <p className="text-small text-secondary">{`A reminder went out today at ${timeAt(new Date(reminder.lastAt!), me.timeZone)}. The next one can go tomorrow.`}</p>
      )}
      <div className="flex flex-wrap gap-3">
        {reminds && reminder.people.length > 0 && !reminder.today && (
          <Button look="secondary" onClick={() => setAsking('remind')}>
            {`Remind ${reminder.people.length === 1 ? reminder.people[0]!.name : `${reminder.people.length} people`}`}
          </Button>
        )}
        <Button look="secondary" onClick={() => onCopy(details)}>
          Copy to a new message
        </Button>
        {running && (
          <Button look="secondary" onClick={() => setAsking('stop')}>
            Stop it
          </Button>
        )}
      </div>
      {asking === 'remind' && (
        <Remind
          message={message}
          onClose={() => setAsking('')}
          onDone={(people) => {
            setAsking('');
            changed(`The reminder is on its way to ${counted(people, 'person', 'people')}.`);
          }}
        />
      )}
      {asking === 'stop' && (
        <Stop
          message={message}
          onClose={() => setAsking('')}
          onDone={() => {
            setAsking('');
            changed('The message is stopped.');
          }}
        />
      )}
    </ClosedPanel>
  );
}

// Sends what a sheet asked about, and says when that did not work.
function useAsking() {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  async function run(call: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setProblem('');
    try {
      await call();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.detail.fields['people'] ?? error.message);
      setBusy(false);
    }
  }
  return { busy, problem, run };
}

type RemindProps = { message: MessageDetail; onClose: () => void; onDone: (people: number) => void };

function Remind({ message: { id, mustConfirm, reminder }, onClose, onDone }: RemindProps) {
  // One id for this question, so that a press that is sent twice is one reminder.
  const [reminderId] = useState(newId);
  // The ones that it names, also when the page behind it asks again.
  const [people] = useState(reminder.people);
  const { busy, problem, run } = useAsking();
  const send = () =>
    run(async () => {
      await request<MessageDetail>('PUT', `/api/messages/${id}/reminders/${reminderId}`, { people: people.map(({ id }) => id) } satisfies RemindOf);
      onDone(people.length);
    });
  return (
    <Sheet labelledBy="remind" onClose={onClose}>
      {(close) => (
        <>
          <h2 id="remind" className="text-section font-semibold">
            Send a reminder?
          </h2>
          <p>{`${counted(people.length, 'person has', 'people have')} not ${mustConfirm ? 'confirmed' : 'read'} it yet. ${people.length === 1 ? 'They get an email.' : 'Each gets an email of their own, without the names of the others.'}`}</p>
          <p className="max-h-48 overflow-y-auto wrap-anywhere">{people.map(({ name }) => name).join(', ')}</p>
          <p className="text-small text-secondary">There can be one reminder a day.</p>
          <Notice look="problem">{problem}</Notice>
          <Button aria-disabled={busy} onClick={() => void send()}>
            {people.length === 1 ? 'Send 1 email' : `Send ${people.length} emails`}
          </Button>
          <Button look="secondary" onClick={close}>
            Cancel
          </Button>
        </>
      )}
    </Sheet>
  );
}

type StopProps = { message: MessageDetail; onClose: () => void; onDone: () => void };

function Stop({ message: { id, title }, onClose, onDone }: StopProps) {
  const { busy, problem, run } = useAsking();
  const stop = () =>
    run(async () => {
      await request<MessageDetail>('PUT', `/api/messages/${id}/stopped`);
      onDone();
    });
  return (
    <Sheet labelledBy="stop" onClose={onClose}>
      {(close) => (
        <>
          <h2 id="stop" className="text-section font-semibold break-words">
            {`Stop "${title}"?`}
          </h2>
          <p>It leaves the phones and nobody can confirm it any more. It stays in this list with who read it. It cannot start again, but you can copy it to a new message.</p>
          <Notice look="problem">{problem}</Notice>
          <Button autoFocus onClick={close}>
            Keep it
          </Button>
          <Button look="secondary" aria-disabled={busy} onClick={() => void stop()}>
            Stop message
          </Button>
        </>
      )}
    </Sheet>
  );
}
