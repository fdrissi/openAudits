import { useEffect, useId, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { ApiError, request } from '../api/client';
import type { OccurrenceView } from '../api/types';
import { dayText, useNow } from '../dates';
import { useMoving, type Moved } from '../moving';
import { closedText, hoursText, momentText, whoOf } from '../occurrence';
import { alsoText } from '../planned';
import { useSession, useSites } from '../session';
import { stateOf } from '../week';
import { Button } from './Button';
import { HandForm } from './HandForm';
import { LinkButton } from './LinkButton';
import { Notice } from './Notice';
import { Sheet } from './Sheet';
import { StatusText } from './StatusText';
import { TextArea } from './TextArea';

type Props = { id: string; onChanged: () => void; onClose: () => void };

// One planned audit of the week: what it is, how it stands and what can be done with it.
export function OpenedPlanned({ id, onChanged, onClose }: Props) {
  const heading = useId();
  const [one, setOne] = useState<OccurrenceView | null>(null);
  const [doing, setDoing] = useState<'' | 'hand' | 'skip'>('');
  const [note, setNote] = useState('');
  const [problem, setProblem] = useState('');

  async function load() {
    try {
      setOne(await request<OccurrenceView>('GET', `/api/occurrences/${id}`));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setOne(null);
      setProblem(error.status === 404 ? 'This audit is not in the schedule any more, or it is for other people now.' : error.message);
    }
  }
  useEffect(() => void load(), []);

  const moved = {
    onMoved: (now: OccurrenceView) => {
      setOne(now);
      setDoing('');
      setProblem('');
      setNote(movedText(now));
      onChanged();
    },
    onOutdated: (message: string) => {
      setDoing('');
      setNote('');
      setProblem(message);
      onChanged();
      void load();
    },
  };
  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => (
        <>
          <h2 id={heading} tabIndex={-1} className="text-section font-semibold wrap-anywhere">
            {one ? (doing === 'hand' ? (one.may.includes('cover') ? 'Cover this day' : 'Hand over') : doing === 'skip' ? 'Skip this day' : one.checklistName) : 'Planned audit'}
          </h2>
          {doing === '' && (
            <>
              <Notice look="problem">{problem}</Notice>
              <Notice>{note}</Notice>
            </>
          )}
          {one && doing === 'hand' && <HandForm one={one} {...moved} onCancel={() => setDoing('')} />}
          {one && doing === 'skip' && <SkipForm one={one} {...moved} onCancel={() => setDoing('')} />}
          {one && doing === '' && <Details key={one.rev} one={one} {...moved} onHand={() => setDoing('hand')} onSkip={() => setDoing('skip')} />}
          {!one && !problem && <p className="text-secondary">Looking it up</p>}
          {doing === '' && (
            <Button look="secondary" onClick={close}>
              Close
            </Button>
          )}
        </>
      )}
    </Sheet>
  );
}

function movedText({ state, assignedTo }: OccurrenceView): string {
  if (state === 'skipped') return 'This day is skipped.';
  return assignedTo ? `${assignedTo.name} does it on this day.` : 'It is planned for everyone in the schedule.';
}

type MovedProps = Moved & { one: OccurrenceView };

function Details({ one, onHand, onSkip, ...moved }: MovedProps & { onHand: () => void; onSkip: () => void }) {
  const { me } = useSession();
  const site = useSites().find(({ id }) => id === one.siteId);
  const zone = site?.timeZone ?? me.timeZone;
  const now = useNow();
  const moving = useMoving(one, moved);
  const { status, text } = stateOf(one);
  const { name, who, more } = whoOf(one);
  const can = (may: string) => one.may.some((one) => one === may);
  const archived = one.problem && one.state === 'planned' ? `The ${one.problem} is archived, so it cannot be started.` : '';
  const closed = one.state === 'planned' && !archived ? closedText(one, now, zone) : '';
  return (
    <>
      <dl className="grid grid-cols-[6rem_minmax(0,1fr)] gap-x-4 gap-y-2">
        <Fact name="State" more={archived || closed}>
          {status ? <StatusText status={status}>{text}</StatusText> : text}
        </Fact>
        {(one.scheduleId || one.title !== one.checklistName) && (
          <Fact name="Schedule" more={one.description}>
            {one.scheduleId ? (
              <Link to={`/schedule/${one.scheduleId}`} className="font-semibold text-link underline">
                {one.title}
              </Link>
            ) : (
              one.title
            )}
          </Fact>
        )}
        <Fact name="Site">{one.siteName}</Fact>
        <Fact name="Day" more={zone === me.timeZone ? '' : 'In the time of the site'}>{`${dayText(one.day, true)}. ${hoursText(one)}`}</Fact>
        <Fact name={name} more={[more, one.finishedAt && `Finished ${momentText(one.finishedAt, zone)}`, alsoText(one.alsoStarted ?? [])].filter(Boolean).join('. ')}>
          {who}
        </Fact>
        {one.state === 'skipped' && (
          <Fact name="Reason" more={one.skippedBy && `Skipped by ${one.skippedBy}`}>
            {one.reason}
          </Fact>
        )}
      </dl>
      <Notice look="problem">{moving.note}</Notice>
      {can('start') && <LinkButton to={`/start/${one.id}`}>Start audit</LinkButton>}
      {one.auditId && <LinkButton to={`/audits/${one.auditId}/report`}>Open the report</LinkButton>}
      {can('undo') && (
        <Button aria-disabled={moving.busy} onClick={() => moving.move('skipped', { skipped: false, reason: '' })}>
          Undo skip
        </Button>
      )}
      {can('take_back') && !can('cover') && (
        <Button look="secondary" aria-disabled={moving.busy} onClick={() => moving.move('person', { personId: me.id })}>
          Take it back
        </Button>
      )}
      {(can('hand') || can('cover')) && (
        <Button look="secondary" onClick={onHand}>
          {can('cover') ? 'Cover this day' : 'Hand over'}
        </Button>
      )}
      {can('free') && (
        <Button look="secondary" aria-disabled={moving.busy} onClick={() => moving.move('person', { personId: '' })}>
          Give it back to everyone in the schedule
        </Button>
      )}
      {can('skip') && (
        <Button look="secondary" onClick={onSkip}>
          Skip this day
        </Button>
      )}
    </>
  );
}

function Fact({ name, more, children }: { name: string; more?: string | undefined; children: ReactNode }) {
  return (
    <>
      <dt className="text-secondary">{name}</dt>
      <dd className="wrap-anywhere">
        {children}
        {more && <span className="block text-small whitespace-pre-line text-secondary">{more}</span>}
      </dd>
    </>
  );
}

const mostText = 500;

function SkipForm({ one, onCancel, ...moved }: MovedProps & { onCancel: () => void }) {
  const moving = useMoving(one, moved);
  const [reason, setReason] = useState('');
  return (
    <form
      noValidate
      className="flex flex-col gap-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (reason.trim()) void moving.move('skipped', { skipped: true, reason });
        else moving.setWrong('Type why it is skipped.');
      }}
    >
      <TextArea
        label="Reason"
        required
        autoFocus
        maxLength={mostText}
        value={reason}
        error={moving.wrong}
        onChange={(reason) => {
          moving.setWrong('');
          setReason(reason);
        }}
      />
      <p className="text-small text-secondary">{`Nobody has to do it on ${dayText(one.day)}. The week shows it as skipped, with this reason.`}</p>
      <Notice look="problem">{moving.note}</Notice>
      <Button type="submit" aria-disabled={moving.busy}>
        Skip this day
      </Button>
      <Button look="secondary" onClick={onCancel}>
        Back
      </Button>
    </form>
  );
}
