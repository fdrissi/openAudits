import { useState } from 'react';
import { refreshSoon, useSession } from '../session';
import { dropChanges, openAgain, tryAgain } from '../store/audits';
import { store, type LocalFile } from '../store/db';
import { forgetSeen } from '../store/seeing';
import { dropSend } from '../store/sends';
import { useLive } from '../store/live';
import type { Item } from '../store/outbox';
import { numbered, type Numbered } from '../wording';
import { Button } from './Button';
import { FileSheet } from './Files';
import { LinkButton } from './LinkButton';
import { Sheet } from './Sheet';

type Problem = { key: string; what: string; problem: string; auditId: string; actionId: string; closed: boolean; round: number; sendId: string; seenId: string; file: { file: LocalFile; entry: Numbered } | null };

async function refusedItems(auditId: string | undefined): Promise<Problem[]> {
  const db = store();
  // One transaction, so that no audit is removed half way.
  return db.transaction('r', [db.outbox, db.sites, db.audits, db.actions, db.files, db.sends, db.given], async () => {
    const all = await db.outbox.filter((item) => item.problem !== null && (!auditId || !item.auditId || item.auditId === auditId)).toArray();
    const given = await db.given.bulkGet([...new Set(all.map(({ auditId }) => auditId))]);
    // What belongs to an action is one thing. Its own screen says more, and what can be done.
    const ofActions = given.flatMap((action) => {
      const problem = all.find(({ auditId }) => auditId === action?.id)?.problem;
      return action && problem ? [{ key: action.id, what: `what you did with the action "${action.question}", ${action.siteName}`, problem, auditId: '', actionId: action.id, closed: false, round: 0, sendId: '', seenId: '', file: null }] : [];
    });
    const items = all.filter(({ auditId }) => !given.some((action) => action?.id === auditId));
    const others = await Promise.all(
      items.map(async (item): Promise<Problem> => {
        const audit = item.auditId ? await db.audits.get(item.auditId) : undefined;
        const closed = audit?.status === 'finished' && !audit.sent;
        const file = item.kind === 'file' || item.kind === 'content' ? await db.files.get(item.id) : undefined;
        const entry = file && numbered(audit!.content).find(({ question }) => question.id === file.questionId);
        return {
          key: item.key,
          what: await nameOf(item),
          problem: item.problem!,
          auditId: item.auditId,
          actionId: '',
          closed,
          round: audit?.approval?.round ?? 0,
          sendId: item.kind === 'send' ? item.id : '',
          seenId: item.kind === 'seen' ? item.id : '',
          file: file && entry ? { file, entry } : null,
        };
      }),
    );
    return [...ofActions, ...others];
  });
}

async function nameOf({ kind, auditId, id }: Item): Promise<string> {
  const db = store();
  if (kind === 'site') return `the site ${(await db.sites.get(id))?.name}`;
  if (kind === 'remove') return 'the removal of an audit';
  if (kind === 'settings') return 'your settings';
  if (kind === 'seen') return '';
  // The audit of an email can be off this phone.
  if (kind === 'send') {
    const { subject, recipients } = (await db.sends.get(id))!;
    return `the email "${subject}" to ${recipients.length === 1 ? recipients[0]!.email : `${recipients.length} people`}`;
  }
  const audit = (await db.audits.get(auditId))!;
  const name = `${audit.checklistName}, ${audit.site.name}`;
  if (kind === 'audit' || kind === 'finish') return name;
  if (kind === 'unfile') return `the removal of a file, ${name}`;
  const file = kind === 'file' || kind === 'content' ? await db.files.get(id) : undefined;
  const questionId = kind === 'answer' ? id : (file ?? (await db.actions.get(id)))?.questionId;
  const number = numbered(audit.content).find(({ question }) => question.id === questionId)?.number;
  const what = file ? `the ${file.kind === 'photo' ? 'photo' : 'file'} "${file.name}" of` : kind === 'answer' ? 'the answer to' : 'the action of';
  return `${what} question ${number}, ${name}`;
}

// What the server refused, with the reason. It loads when there is something to say: see Unsent.
export function Refused({ auditId }: { auditId?: string | undefined }) {
  const refused = useLive(`refused ${auditId}`, () => refusedItems(auditId)) ?? [];
  const [removing, setRemoving] = useState<Problem['file']>(null);
  const [dropping, setDropping] = useState('');
  const { approvals, away } = useSession();
  return (
    <>
      {refused.filter(({ seenId }) => seenId).map(({ key, problem, seenId }) => (
        <section key={key} aria-label="About a message" className="flex flex-wrap items-center justify-between gap-3 border-b border-hairline bg-surface p-4">
          <p className="min-w-0 flex-1 basis-60 break-words">{problem}</p>
          <Button look="secondary" onClick={() => forgetSeen(seenId).then(refreshSoon)}>
            OK
          </Button>
        </section>
      ))}
      {refused.filter(({ seenId }) => !seenId).map(({ key, what, problem, auditId, actionId, closed, round, sendId, file }) => (
        <section key={key} aria-label="Could not be sent" className="flex flex-col gap-3 border-b border-hairline bg-surface p-4">
          <div className="break-words">
            <p className="font-semibold text-fail">Could not be sent</p>
            <p>{`${what.charAt(0).toUpperCase()}${what.slice(1)}. It is still on this phone.`}</p>
            <p className="text-small text-secondary">{problem}</p>
          </div>
          <div className="flex flex-wrap gap-2">
            {actionId ? (
              <LinkButton look="secondary" to={`/actions/${actionId}`}>
                Open the action
              </LinkButton>
            ) : (
              <Button look="secondary" onClick={() => tryAgain(key)}>
                Try again
              </Button>
            )}
            {file && (
              <Button look="secondary" onClick={() => setRemoving(file)}>
                {file.file.kind === 'photo' ? 'Remove photo' : 'Remove file'}
              </Button>
            )}
            {sendId && (
              <Button look="secondary" onClick={() => dropSend(auditId, sendId)}>
                Do not send it
              </Button>
            )}
            {closed && (
              <Button look="secondary" onClick={() => openAgain(auditId)}>
                Open the audit again
              </Button>
            )}
            {round > 0 && !away.includes(auditId) && !approvals.some(({ id, status, round: theirs }) => id === auditId && status === 'sent_back' && theirs === round) && (
              <Button look="secondary" onClick={() => setDropping(auditId)}>
                Remove my changes
              </Button>
            )}
            {!sendId && away.includes(auditId) && (
              <Button look="secondary" onClick={() => setDropping(auditId)}>
                Remove it from this phone
              </Button>
            )}
          </div>
        </section>
      ))}
      {removing && <FileSheet {...removing} asking onClose={() => setRemoving(null)} />}
      {dropping && (
        <Sheet labelledBy="drop" onClose={() => setDropping('')}>
          {(close) => (
            <>
              <h2 id="drop" className="text-section font-semibold">
                {away.includes(dropping) ? 'Remove this audit from this phone?' : 'Remove your changes?'}
              </h2>
              <p>
                {away.includes(dropping)
                  ? 'It was archived or deleted. What this phone still has of it goes, with its photos.'
                  : 'This audit was finished on another phone. What you changed on this one since it was sent back goes, and the report stays as it is.'}
              </p>
              <Button onClick={close}>{away.includes(dropping) ? 'Keep it' : 'Keep them'}</Button>
              <Button look="secondary" onClick={() => dropChanges(dropping).then(close)}>
                {away.includes(dropping) ? 'Remove it' : 'Remove my changes'}
              </Button>
            </>
          )}
        </Sheet>
      )}
    </>
  );
}
