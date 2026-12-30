import { useState } from 'react';
import { Link } from 'react-router';
import { siteDay } from '../actions';
import type { ActionRow } from '../api/types';
import { takeStep } from '../store/given';
import { Standing } from './ActionParts';
import { Button } from './Button';
import { Icon } from './Icon';
import { Notice } from './Notice';
import { StatusText } from './StatusText';
import { notKept, sendBack, StepSheet } from './StepSheet';

// search is how the list was left, for the way back to it.
type Props = { rows: ActionRow[]; now: Date; search?: string };

// Actions below each other. Each one opens, and one that waits for approval can be approved or sent back from here.
export function ActionRows({ rows, now, search = '' }: Props) {
  const [returning, setReturning] = useState<ActionRow | null>(null);
  const [busy, setBusy] = useState('');
  const [said, setSaid] = useState({ text: '', failed: false });

  async function take(row: ActionRow, step: Parameters<typeof takeStep>[1], done: string): Promise<boolean> {
    setBusy(row.id);
    const kept = await takeStep(row, step);
    setBusy('');
    setSaid(kept ? { text: `${done}: ${row.question}`, failed: false } : { text: notKept, failed: true });
    return kept;
  }

  return (
    <>
      <div className="px-4 *:my-3 empty:hidden">
        <Notice look={said.failed ? 'problem' : 'plain'}>{said.text}</Notice>
      </div>
      <ul className="divide-y divide-hairline">
        {rows.map((row) => (
          <li key={row.id} className="flex flex-col gap-2 px-4 py-3">
            <Link to={`/actions/${row.id}`} state={{ search }} className="-m-1 flex flex-col gap-1 rounded-control p-1">
              <span className="flex items-start justify-between gap-2">
                <span className="min-w-0 font-semibold break-words">{row.question}</span>
                <Icon name="forward" className="mt-0.5 text-secondary" />
              </span>
              <span className="text-small break-words text-secondary">{`${row.siteName}, ${row.fixerName}`}</span>
              <span className="flex flex-wrap items-baseline justify-between gap-x-3">
                <Standing action={row} now={now} />
                <span className="text-small text-secondary">{`${row.priorityName} priority`}</span>
              </span>
              {row.askedDate && <StatusText status="open">{`Asks for more time, until ${siteDay(row.askedDate, row.timeZone, now)}`}</StatusText>}
            </Link>
            {row.status === 'waiting' && row.may.approve && (
              <span role="group" aria-label={row.question} className="grid grid-cols-2 gap-2">
                <Button look="secondary" disabled={busy !== ''} onClick={() => setReturning(row)}>
                  Send back
                </Button>
                <Button disabled={busy !== ''} onClick={() => take(row, { step: 'approve' }, 'Approved')}>
                  Approve
                </Button>
              </span>
            )}
          </li>
        ))}
      </ul>
      {returning && (
        <StepSheet {...sendBack} onSend={(text) => take(returning, { step: 'send_back', text: text.trim() }, 'Sent back')} onClose={() => setReturning(null)} />
      )}
    </>
  );
}
