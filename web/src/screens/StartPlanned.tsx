import { useEffect, useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import { ApiError, request } from '../api/client';
import type { OccurrenceView } from '../api/types';
import { may } from '../companies';
import { useConnection } from '../connection';
import { dayAt, useNow } from '../dates';
import { fieldsAt } from '../fields';
import { useMoving } from '../moving';
import { closedText } from '../occurrence';
import { Button } from '../parts/Button';
import { EmptyState } from '../parts/EmptyState';
import { useExtraFields } from '../parts/ExtraFields';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { Screen } from '../parts/Screen';
import { StatusText } from '../parts/StatusText';
import { WithConnection } from '../parts/WithConnection';
import { dueText, plannedNow, standingOf, type Planned } from '../planned';
import { useSession, useSites } from '../session';
import { startAudit } from '../store/audits';
import { store } from '../store/db';
import { useLive } from '../store/live';
import { auditsHere } from '../useAudits';
import { numbered } from '../wording';

// One planned audit: what it is and when it is due, and the button that starts it.
export function StartPlanned() {
  const id = useParams().id!;
  const { me, occurrences } = useSession();
  const here = useLive('here', auditsHere);
  const removed = useLive('removed', () => store().removed.toCollection().primaryKeys());
  // What the server said on this screen, about one that this phone does not have or that changed hands.
  const [heard, setHeard] = useState<OccurrenceView | null>(null);
  if (!here || !removed) return null;
  const given = heard?.assignedTo && heard.assignedTo.id !== me.id ? heard : null;
  const one = given ?? occurrences.find((one) => one.id === id) ?? heard;
  if (!one) return <LookUp id={id} onFound={setHeard} />;
  return <Details one={plannedNow([one], here, removed)[0]!} heard={one === heard ? heard : null} onMoved={setHeard} />;
}

// One that is not on this phone: from an email, further ahead than the phone looks, or somebody else has it now.
function LookUp({ id, onFound }: { id: string; onFound: (one: OccurrenceView) => void }) {
  const [problem, setProblem] = useState<ApiError | null>(null);
  async function load() {
    setProblem(null);
    try {
      onFound(await request<OccurrenceView>('GET', `/api/occurrences/${id}`));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error);
    }
  }
  useEffect(() => void load(), []);
  return (
    <Screen title="Start audit" back={{ to: '/', label: 'Back to Today' }}>
      {!problem ? (
        <p className="p-4 text-secondary">Looking it up</p>
      ) : problem.status === 404 ? (
        <EmptyState title="This audit is no longer planned" action={<LinkButton to="/">Go to Today</LinkButton>}>
          The schedule changed, or it is for other people now.
        </EmptyState>
      ) : (
        <EmptyState title="This audit is not on this phone" action={<Button onClick={load}>Try again</Button>}>
          {problem.message}
        </EmptyState>
      )}
    </Screen>
  );
}

type DetailsProps = { one: Planned; heard: OccurrenceView | null; onMoved: (now: OccurrenceView) => void };

function Details({ one, heard, onMoved }: DetailsProps) {
  const { checklists, people, me, extraFields } = useSession();
  const site = useSites().find(({ id }) => id === one.siteId);
  const checklist = checklists.find(({ id }) => id === one.checklistId);
  const auditor = people.find(({ id }) => id === me.id)!;
  const navigate = useNavigate();
  const [starting, setStarting] = useState(false);
  const opened = useNow();
  // When somebody tried to start it, which can be long after the screen opened.
  const [tried, setTried] = useState<Date | null>(null);
  const { offline } = useConnection();
  const [handing, setHanding] = useState(false);
  const [outdated, setOutdated] = useState('');
  const now = tried ?? opened;
  const zone = site?.timeZone ?? me.timeZone;
  const today = dayAt(now, zone);
  const planned = one.state === 'planned';
  const standing = standingOf(one, now);
  const why = !planned ? '' : archivedText(one, !checklist, !site) || closedText(one, now, zone);
  const questions = checklist ? numbered(checklist.content).length : 0;

  const extra = useExtraFields(checklist && site ? fieldsAt(extraFields, checklist.id, site.departmentId) : []);

  async function start() {
    const at = new Date();
    setTried(at);
    if (starting || !['open', 'late'].includes(standingOf(one, at)) || !extra.check()) return;
    setStarting(true);
    const id = await startAudit(checklist!, site!, auditor, dayAt(at, site!.timeZone), one.id, extra.filled);
    if (id) await navigate(`/audits/${id}`, { replace: true });
    else setStarting(false);
  }

  function taken(now: OccurrenceView) {
    setOutdated('');
    onMoved(now);
  }

  async function lookAgain(message: string) {
    setOutdated(message);
    try {
      onMoved(await request<OccurrenceView>('GET', `/api/occurrences/${one.id}`));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
    }
  }

  const theirs = !planned && !one.here;
  const skipped = one.state === 'skipped';
  const given = planned && heard?.assignedTo && heard.assignedTo.id !== me.id ? heard.assignedTo.name : '';
  const startable = planned && !given && why === '';
  const canHand = planned && !given && (one.swaps || may(me, 'set_up')) && !archivedText(one, !checklist, !site) && standing !== 'missed';
  return (
    <Screen
      title="Start audit"
      back={{ to: '/', label: 'Back to Today' }}
      footer={
        one.here ? (
          <LinkButton to={`/audits/${one.here}`}>{one.state === 'done' ? 'Open the report' : 'Continue'}</LinkButton>
        ) : given && heard?.may.includes('take_back') ? (
          <TakeBack key={heard.rev} one={heard} onMoved={taken} onOutdated={lookAgain} />
        ) : skipped || (theirs && !one.auditId) || (given && !heard?.may.includes('start')) ? (
          <LinkButton look="secondary" to="/">
            Go to Today
          </LinkButton>
        ) : theirs && one.auditId ? (
          <LinkButton look="secondary" to={`/audits/${one.auditId}/report`}>
            Open the report
          </LinkButton>
        ) : (
          <Button disabled={why !== '' || starting} onClick={start}>
            {why === '' ? 'Start audit' : standing === 'early' ? 'Not open yet' : 'Cannot be started'}
          </Button>
        )
      }
    >
      <div className="flex flex-col gap-4 p-4">
        <Notice look="problem">{outdated}</Notice>
        <Notice>
          {skipped
            ? `Nobody has to do this one. It was skipped: ${heard?.reason}`
            : theirs
              ? !one.startedBy && one.state === 'done'
                ? 'This one is done. Its audit was deleted.'
                : `${one.startedBy || 'Somebody else'} ${one.state === 'done' ? 'did this one' : 'started this one first'}.`
              : given
                ? `${given} does this one now.`
                : why}
        </Notice>
        <div className="flex flex-col gap-1">
          <h2 className="text-section font-semibold break-words">{one.title}</h2>
          {planned && standing === 'late' && !why && <StatusText status="late">Late</StatusText>}
          {one.description && <p className="break-words whitespace-pre-line">{one.description}</p>}
        </div>
      </div>
      <dl className="border-y border-hairline bg-surface">
        <Fact name="Checklist" more={questions > 0 ? `${questions} ${questions === 1 ? 'question' : 'questions'}` : ''}>
          {one.checklistName}
        </Fact>
        <Fact name="Site" more={site?.address}>
          {one.siteName}
        </Fact>
        <Fact name="Due" more={zone === me.timeZone ? '' : 'In the time of the site'}>
          {one.day === today ? `Today by ${one.finishBy}` : sentenceCase(dueText(one, today).slice('due '.length))}
        </Fact>
      </dl>
      {startable && extra.fields && <div className="p-4 pb-0">{extra.fields}</div>}
      {canHand && (
        <div className="flex flex-col gap-2 p-4">
          <Button look="secondary" disabled={offline} onClick={() => setHanding(true)}>
            Hand over
          </Button>
          <p className="text-small text-secondary">{offline ? 'Handing over needs a connection.' : 'Somebody else does it then, for this day only.'}</p>
        </div>
      )}
      {handing && (
        <WithConnection load={() => import('../parts/HandSheet')} onClose={() => setHanding(false)}>
          {({ HandSheet }) => <HandSheet id={one.id} onMoved={onMoved} onClose={() => setHanding(false)} />}
        </WithConnection>
      )}
    </Screen>
  );
}

type TakeBackProps = { one: OccurrenceView; onMoved: (now: OccurrenceView) => void; onOutdated: (message: string) => void };

function TakeBack({ one, onMoved, onOutdated }: TakeBackProps) {
  const { me } = useSession();
  const { offline } = useConnection();
  const { busy, note, move } = useMoving(one, { onMoved, onOutdated });
  return (
    <div className="flex flex-col gap-2">
      <Notice look="problem">{note}</Notice>
      <Button disabled={offline} aria-disabled={busy} onClick={() => move('person', { personId: me.id })}>
        Take it back
      </Button>
      {offline && <p className="text-small text-secondary">Taking it back needs a connection.</p>}
    </div>
  );
}

const sentenceCase = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

function archivedText({ problem }: Planned, noChecklist: boolean, noSite: boolean): string {
  if (problem === 'checklist' || noChecklist) return 'The checklist is archived, so this audit cannot be started.';
  return problem === 'site' || noSite ? 'The site is archived, so this audit cannot be started.' : '';
}

function Fact({ name, more, children }: { name: string; more?: string; children: string }) {
  return (
    <div className="grid grid-cols-[6rem_minmax(0,1fr)] border-t border-hairline px-4 py-3 first:border-t-0">
      <dt className="text-secondary">{name}</dt>
      <dd className="break-words">
        {children}
        {more && <span className="block text-small text-secondary">{more}</span>}
      </dd>
    </div>
  );
}
