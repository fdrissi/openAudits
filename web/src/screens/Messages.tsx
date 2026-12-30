import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router';
import { may } from '../companies';
import { useConnection } from '../connection';
import { dayAt, dayText, timeAt } from '../dates';
import { Button } from '../parts/Button';
import { EmptyState } from '../parts/EmptyState';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Panel } from '../parts/Panel';
import { PhoneFrame } from '../parts/PhoneFrame';
import { Unsent } from '../parts/Unsent';
import { WebFrame } from '../parts/WebFrame';
import { useSession } from '../session';
import { useLive } from '../store/live';
import { isToConfirm, useMessages, type Shown } from '../store/messages';
import { isWaiting, see } from '../store/seeing';
import { useWide } from '../useWide';

const keyOf = ({ id, day }: Shown) => `${id}/${day}`;
const newestFirst = (a: Shown, b: Shown) => (a.day + a.startTime < b.day + b.startTime ? 1 : -1);

// The messages for the person who is signed in.
export function Messages() {
  const { me } = useSession();
  const wide = useWide();
  const messages = useMessages()?.sort(newestFirst);
  // One that is opened stays where it is while this page is open.
  const groups = useRef(new Map<string, 'Unread' | 'Read'>()).current;
  for (const one of messages ?? []) if (!groups.has(keyOf(one))) groups.set(keyOf(one), one.seen ? 'Read' : 'Unread');
  const list = messages && (
    <>
      <Unsent />
      {messages.length === 0 && <EmptyState title="No messages">Messages from your company show here.</EmptyState>}
      {(['Unread', 'Read'] as const).map((group) => {
        const own = messages.filter((one) => groups.get(keyOf(one)) === group);
        return (
          own.length > 0 && (
            <section key={group} aria-labelledby={group} className="md:not-first:border-t md:border-hairline">
              <h2 id={group} className="px-4 pt-4 pb-2 text-section font-semibold">
                {group}
              </h2>
              <ul className="border-y border-hairline bg-surface md:border-b-0">
                {own.map((one) => (
                  <Message key={keyOf(one)} message={one} />
                ))}
              </ul>
            </section>
          )
        );
      })}
    </>
  );
  return wide ? (
    <WebFrame title="Your messages" action={may(me, 'manage_people') && <LinkButton to="/messages/write">Write a message</LinkButton>}>
      <Panel>{list}</Panel>
    </WebFrame>
  ) : (
    <PhoneFrame title="Messages" back={{ to: '/', label: 'Back to Today' }}>
      {list}
    </PhoneFrame>
  );
}

function Message({ message }: { message: Shown }) {
  const { me } = useSession();
  const { offline } = useConnection();
  const [search] = useSearchParams();
  const [open, setOpen] = useState(search.get('open') === message.id);
  const { title, text, author, day, startTime, mustConfirm, seen } = message;
  useEffect(() => {
    if (open && !seen) void see(message, false);
    // Once for each time it is opened: when seen goes away again, the server refused it.
  }, [open]);
  const today = dayAt(new Date(), me.timeZone);
  const dayOf = (one: string) => (one === today ? 'today' : `on ${dayText(one)}`);
  const confirmed = seen?.confirmedAt && new Date(seen.confirmedAt);
  return (
    <li className="border-hairline not-first:border-t">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)} className="flex min-h-16 w-full items-start gap-3 px-4 py-3 text-left">
        <span className={`mt-2 size-2 shrink-0 rounded-full ${seen ? '' : 'bg-brand'}`} />
        <span className="min-w-0 flex-1">
          <span className={`block break-words ${seen ? 'font-medium' : 'font-semibold'}`}>
            {!seen && <span className="sr-only">Unread: </span>}
            {title}
          </span>
          <span className="block text-small text-secondary">{`${author}, ${day === today ? 'today' : dayText(day)} ${startTime}`}</span>
          {isToConfirm(message) && <span className="block text-small font-semibold text-warning">Please confirm that you have read this</span>}
        </span>
      </button>
      {open && (
        <div className="flex flex-col gap-4 pr-4 pb-4 pl-9">
          <p className="max-w-[620px] break-words whitespace-pre-line">{text}</p>
          {mustConfirm && !confirmed && (
            <Button className="md:self-start" onClick={() => see(message, true)}>
              <Icon name="pass" />I have read this
            </Button>
          )}
          <div role="status">
            {mustConfirm && confirmed && (
              <p className="flex items-center gap-2 font-medium text-pass">
                <Icon name="pass" />
                {`You confirmed this ${dayOf(dayAt(confirmed, me.timeZone))} at ${timeAt(confirmed, me.timeZone)}`}
              </p>
            )}
            {mustConfirm && confirmed && offline && <Waiting id={keyOf(message)} />}
          </div>
        </div>
      )}
    </li>
  );
}

function Waiting({ id }: { id: string }) {
  const waits = useLive(id, () => isWaiting(id));
  return waits && <p className="text-small text-secondary">It is saved here and sent when there is a signal.</p>;
}
