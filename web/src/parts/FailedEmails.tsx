import { useState } from 'react';
import { ApiError, request } from '../api/client';
import type { EmailKey, EmailKind, EmailsAgain, FailedEmail, FailedEmails as Failed } from '../api/types';
import { dayAt, dayText, timeAt } from '../dates';
import { useSession } from '../session';
import { counted } from '../setup';
import { useFigures } from '../useFigures';
import { Button } from './Button';
import { Icon } from './Icon';
import { Notice } from './Notice';

const keyOf = ({ kind, id, to }: EmailKey): EmailKey => ({ kind, id, to });

// One line about the emails that could not be sent, of one kind or of all, and nothing when there are none. The list
// opens under it.
export function FailedEmails({ kind }: { kind?: EmailKind }) {
  const { figures } = useFigures<Failed>('/api/emails/failed');
  const [later, setLater] = useState<Failed | null>(null);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState({ text: '', problem: false });
  const { emails = [], total = 0 } = later ?? figures ?? {};
  const shown = emails.filter((email) => !kind || email.kind === kind);
  const all = kind ? shown.length : total;
  const again = shown.filter((email) => email.again);

  async function send(these: FailedEmail[]) {
    if (busy) return;
    setBusy(true);
    setNote({ text: '', problem: false });
    try {
      setLater(await request<Failed>('PUT', '/api/emails/again', { emails: these.map(keyOf) } satisfies EmailsAgain));
      setNote({ text: `${counted(these.length, 'email')} will be tried again now. What fails once more comes back here.`, problem: false });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setNote({ text: error.message, problem: true });
    }
    setBusy(false);
  }

  return (
    <>
      <Notice look={note.problem ? 'problem' : 'plain'}>{note.text}</Notice>
      {all > 0 && (
        <section aria-label="Emails that could not be sent" className="rounded-panel border border-hairline bg-surface">
          <div className="flex flex-wrap items-center gap-x-3 px-4 py-1">
            <Icon name="warning" className="text-warning" />
            <p className="min-w-0 flex-1 font-medium">{`${counted(all, kind ? 'reminder email' : 'email')} could not be sent`}</p>
            <Button look="text" className="-mr-2" aria-expanded={open} onClick={() => setOpen(!open)}>
              {open ? 'Hide' : 'Show'}
            </Button>
          </div>
          {open && (
            <>
              <ul>
                {shown.map((email) => (
                  <Item key={JSON.stringify(keyOf(email))} email={email} busy={busy} onAgain={() => void send([email])} />
                ))}
              </ul>
              {(again.length > 1 || all > shown.length) && (
                <div className="flex flex-wrap items-center gap-3 border-t border-hairline px-4 py-3">
                  {again.length > 1 && (
                    <Button look="secondary" aria-disabled={busy} onClick={() => void send(again)}>
                      {`Try all ${again.length} again`}
                    </Button>
                  )}
                  {all > shown.length && <p className="text-small text-secondary">{`The newest ${shown.length} of ${all} show.`}</p>}
                </div>
              )}
            </>
          )}
        </section>
      )}
    </>
  );
}

function Item({ email: { to, name, what, about, reason, at, again }, busy, onAgain }: { email: FailedEmail; busy: boolean; onAgain: () => void }) {
  const { me } = useSession();
  const when = new Date(at);
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-hairline px-4 py-3">
      <div className="min-w-56 flex-1 text-small wrap-anywhere text-secondary">
        <p className="text-body font-medium text-ink">{name || to}</p>
        {name && <p>{to}</p>}
        <p>{about ? `${what}: ${about}` : what}</p>
        <p>{`${reason} ${dayText(dayAt(when, me.timeZone))} at ${timeAt(when, me.timeZone)}.`}</p>
      </div>
      {again ? (
        <Button look="secondary" aria-disabled={busy} aria-label={`Try again: ${name || to}`} onClick={onAgain}>
          Try again
        </Button>
      ) : (
        <p className="text-small text-secondary">They can ask for a new link.</p>
      )}
    </li>
  );
}
