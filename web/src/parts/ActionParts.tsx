import { eventText, eventTime, isOpen, siteDay, standing, statusName } from '../actions';
import type { ActionDetail, ActionEvent, ActionRow } from '../api/types';
import { askedText } from '../wording';
import { Shots, type Shot } from './Shots';
import { StatusText } from './StatusText';

// What an action says, the same for a person who signed in and for somebody with a link. Nothing here may need the
// store or the session.

type Props = { action: ActionDetail; now: Date };

export function Standing({ action, now }: { action: ActionRow; now: Date }) {
  const { look, text } = standing(action, now);
  return <StatusText status={look}>{text}</StatusText>;
}

// What is wrong, and until when it has to be right.
export function ActionProblem({ action, now, Shot }: Props & { Shot: Shot }) {
  const { question, problem, text, giverName, fixerName, givenOn, timeZone, priorityName, status, askedName } = action;
  const step = status === 'waiting' ? askedText(askedName) : statusName[status];
  return (
    <section aria-label="What is wrong" className="flex flex-col gap-3 border-b border-hairline bg-surface p-4">
      <h2 className="text-section font-semibold break-words">{question}</h2>
      <Shots photos={problem} label="Photo of the problem" large Shot={Shot} />
      <div>
        <p className="break-words whitespace-pre-line">{text}</p>
        <p className="text-small break-words text-secondary">{`${giverName}, ${siteDay(givenOn, timeZone, now)}`}</p>
      </div>
      <div className="flex flex-col gap-1 border-t border-hairline pt-3">
        <div className="flex flex-wrap items-baseline justify-between gap-x-4">
          <Standing action={action} now={now} />
          <span className="text-small text-secondary">{`${priorityName} priority`}</span>
        </div>
        <p className="text-small break-words text-secondary">{fixerName ? `${step}, with ${fixerName}` : step}</p>
      </div>
    </section>
  );
}

const byWhom = ({ who, mine }: Pick<ActionEvent, 'who' | 'mine'>) => (mine ? 'You' : who);

// What somebody else decided last, when it is about what comes next.
export function LastWord({ action: { events, status, timeZone }, now }: Props) {
  const last = events.at(-1);
  if (!last || last.mine || !isOpen({ status }) || !['send_back', 'open_again', 'answer_time', 'change_date'].includes(last.what)) return null;
  return (
    <section aria-label="Last answer" className="border-b border-hairline bg-tint px-4 py-3">
      <p className="font-semibold">{eventText(last, timeZone, now)}</p>
      {last.text && <p className="break-words whitespace-pre-line">{last.text}</p>}
      <p className="text-small break-words text-secondary">{byWhom(last)}</p>
    </section>
  );
}

// Everything that happened, the last thing first.
export function History({ action: { events, fix, timeZone }, now, Shot }: Props & { Shot: Shot }) {
  return (
    <section aria-labelledby="history" className="border-t border-hairline bg-surface px-4 pt-4 pb-2">
      <h2 id="history" className="text-section font-semibold">
        History
      </h2>
      <ol className="divide-y divide-hairline">
        {events.toReversed().map((event) => (
          <li key={event.id} className="flex flex-col gap-2 py-3">
            <div>
              <p className="font-medium break-words">{eventText(event, timeZone, now)}</p>
              {event.text && event.what !== 'fixer' && <p className="break-words whitespace-pre-line">{event.text}</p>}
              <p className="text-small break-words text-secondary">{`${byWhom(event)}, ${eventTime(event, timeZone, now)}`}</p>
            </div>
            <Shots photos={fix.filter(({ eventId }) => eventId === event.id)} label="Photo of the fix" Shot={Shot} />
          </li>
        ))}
      </ol>
    </section>
  );
}
