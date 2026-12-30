import { useEffect, useState } from 'react';
import type { MessageDetails, MessageSeen, PhoneMessage } from '../api/types';
import { dayAt } from '../dates';
import { momentAt } from '../moment';
import { useSession } from '../session';
import { store, type LocalSeen } from './db';
import { useLive } from './live';

// The day of a message that shows at a moment on the clocks of whoever reads it, or empty when none does. It is the same
// function as DayOf in internal/messages, with the cases in testdata/messages.
export function dayOf({ frequency, startOn, endOn, startTime }: Pick<MessageDetails, 'frequency' | 'startOn' | 'endOn' | 'startTime'>, timeZone: string, now: Date): string {
  const today = dayAt(now, timeZone);
  if (today < startOn || today > endOn) return '';
  const day = frequency === 'once' ? startOn : today;
  return now < momentAt(day, startTime, timeZone) ? '' : day;
}

// A message as it shows now. seen is missing until it was read.
export type Shown = Omit<PhoneMessage, 'seen'> & { day: string; seen: MessageSeen | undefined };

// The messages of now, with what was done on this phone and the server does not have yet.
export function shownNow(messages: PhoneMessage[], here: LocalSeen[], timeZone: string, now: Date): Shown[] {
  return messages.flatMap((message) => {
    const day = dayOf(message, timeZone, now);
    if (!day) return [];
    const known = message.seen.find((one) => one.day === day);
    const own = here.find(({ id }) => id === `${message.id}/${day}`);
    return [{ ...message, day, seen: own ? { day, readAt: own.readAt, confirmedAt: own.confirmedAt ?? known?.confirmedAt ?? null } : known }];
  });
}

export const isToConfirm = ({ mustConfirm, seen }: Shown) => mustConfirm && !seen?.confirmedAt;

const minute = 60_000;

// Undefined until the phone's store has answered.
export function useMessages(): Shown[] | undefined {
  const { me, messages } = useSession();
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    // One that starts at 09:00 is there at 09:00, also without a signal.
    let timer: ReturnType<typeof setTimeout>;
    const update = () => {
      clearTimeout(timer);
      setNow(new Date());
      timer = setTimeout(update, minute - (Date.now() % minute));
    };
    update();
    document.addEventListener('visibilitychange', update);
    return () => {
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', update);
    };
  }, []);
  const here = useLive('seen', () => store().seen.toArray());
  return here && shownNow(messages, here, me.timeZone, now);
}
