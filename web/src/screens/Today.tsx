import { lazy, Suspense, useMemo, useState } from 'react';
import { useConnection } from '../connection';
import { may } from '../companies';
import { dayAt, dayInWords, useNow } from '../dates';
import { AuditItems, SentBackItems } from '../parts/AuditRows';
import { Button } from '../parts/Button';
import { EmptyState } from '../parts/EmptyState';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { MessageLink, ToConfirm } from '../parts/MessageLine';
import { Panel } from '../parts/Panel';
import { PhoneFrame } from '../parts/PhoneFrame';
import { PlannedItems } from '../parts/PlannedItems';
import { Unsent } from '../parts/Unsent';
import { WebFrame } from '../parts/WebFrame';
import { countText, dayAtSites, dueText, plannedNow, planOf, standingOf } from '../planned';
import { useSession } from '../session';
import { store } from '../store/db';
import { useLive } from '../store/live';
import { waiting } from '../store/waiting';
import { auditsHere, newestFirst, type Row } from '../useAudits';
import { useWide } from '../useWide';
import { offlineText } from '../wording';

// Comes after the first screen, like the other parts of the app that need it. Without a signal it can be missing.
const OverdueActions = lazy(() =>
  import('../steps').then(
    ({ OverdueActions }) => ({ default: OverdueActions }),
    () => ({ default: () => null }),
  ),
);

// How many late ones are listed before somebody asks for all of them.
const fewLate = 5;

export function Today() {
  const { me, occurrences, sites, approvals } = useSession();
  const { offline } = useConnection();
  const wide = useWide();
  const now = useNow();
  const day = dayInWords(now, me.timeZone);
  const today = dayAt(now, me.timeZone);
  const here = useLive('here', auditsHere);
  // What is still to do or to send, and what was finished today.
  const rows = here
    ?.filter((row) => !row.finishedAt || row.sending || dayAt(new Date(row.finishedAt), me.timeZone) === today)
    .sort(newestFirst);
  const unsent = useLive('waiting', waiting);
  const device = wide ? 'computer' : 'phone';

  const removed = useLive('removed', () => store().removed.toCollection().primaryKeys());
  const [everyLate, setEveryLate] = useState(false);
  const plan = useMemo(() => {
    if (!here || !removed) return null;
    const planned = plannedNow(occurrences, here, removed);
    const dayAtSite = dayAtSites(sites, me.timeZone, now);
    return { ...planOf(planned, dayAtSite, now), dayAtSite, own: new Map(planned.filter(({ here }) => here).map((one) => [one.here, one])) };
  }, [occurrences, sites, me.timeZone, now, here, removed]);

  const open = rows?.filter(({ status }) => status === 'in_progress') ?? [];
  const finished = rows?.filter(({ status }) => status === 'finished' || status === 'waiting') ?? [];
  // Also those that are not on this phone. What the phone has is newer.
  const sentBack = [
    ...(rows ?? []).filter(({ status }) => status === 'sent_back').map((row) => ({ ...row, ...row.approval })),
    ...approvals.filter(({ id, status }) => status === 'sent_back' && !here?.some((row) => row.id === id)),
  ];
  const empty = rows && plan && open.length + finished.length + sentBack.length + plan.late.length + plan.today.length + plan.others.length === 0;
  const isDue = (id: string) => {
    const one = plan?.own.get(id);
    return one && one.day === plan!.dayAtSite(one.siteId);
  };
  // One that cannot be started any more is not due.
  const toStart = plan?.today.filter((one) => !one.problem && standingOf(one, now) !== 'missed').length ?? 0;
  const toApprove = finished.filter(({ status }) => status === 'waiting').length;
  const due = toStart + open.filter(({ id }) => isDue(id)).length;
  const count = plan ? countText({ sentBack: sentBack.length, late: plan.late.length, due, waiting: toApprove, finished: finished.length - toApprove }) : '';
  const when = ({ id, status }: Row) => {
    const one = plan?.own.get(id);
    return one && status === 'in_progress' ? dueText(one, plan!.dayAtSite(one.siteId)) : undefined;
  };
  const list = rows && plan && (
    <>
      {!empty ? (
        <ul>
          <SentBackItems audits={sentBack} />
          <PlannedItems planned={everyLate ? plan.late : plan.late.slice(0, fewLate)} dayAtSite={plan.dayAtSite} now={now} />
          {!everyLate && plan.late.length > fewLate && (
            <li className="border-t border-hairline px-2">
              <Button look="text" onClick={() => setEveryLate(true)}>
                {`Show all ${plan.late.length} late`}
              </Button>
            </li>
          )}
          <AuditItems rows={open} when={when} />
          <PlannedItems planned={plan.today} dayAtSite={plan.dayAtSite} now={now} />
          <PlannedItems planned={plan.others} dayAtSite={plan.dayAtSite} now={now} />
          <AuditItems rows={finished} />
        </ul>
      ) : plan.next.length > 0 ? (
        <p className="px-4 py-4 text-secondary">Nothing is due today.</p>
      ) : (
        <EmptyState title="No audits today">{`Audits that are due, and those you start on this ${device}, show here. All others are under Audits.`}</EmptyState>
      )}
      {plan.next.length > 0 && (
        <section aria-labelledby="next">
          <h3 id="next" className="border-y border-hairline bg-ground px-4 py-2 text-small font-semibold text-secondary">
            Next
          </h3>
          <ul>
            <PlannedItems planned={plan.next} dayAtSite={plan.dayAtSite} now={now} />
          </ul>
        </section>
      )}
    </>
  );
  const line = offline && unsent && (
    <p className="flex items-center gap-2 text-small text-secondary">
      <Icon name="offline" small />
      {offlineText(unsent, device)}
    </p>
  );
  const start = may(me, 'do_audits') && (
    <LinkButton to="/start">
      <Icon name="plus" />
      Start audit
    </LinkButton>
  );

  if (wide) {
    return (
      <WebFrame
        title="Today"
        detail={day}
        action={
          <div className="flex flex-wrap items-center gap-2">
            <MessageLink />
            {start}
          </div>
        }
      >
        {line}
        <Unsent />
        <ToConfirm />
        <Panel aria-labelledby="audits">
          <div className="flex flex-wrap items-baseline justify-between gap-x-4 border-b border-hairline px-4 py-3">
            <h2 id="audits" className="text-section font-semibold">
              Your audits
            </h2>
            <p className="text-small text-secondary">{count}</p>
          </div>
          {list}
        </Panel>
        <Suspense>
          <OverdueActions />
        </Suspense>
      </WebFrame>
    );
  }
  return (
    <PhoneFrame title="Today" detail={day} top={line} footer={start}>
      <Unsent />
      <ToConfirm />
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 px-4 pt-4 pb-2">
        <h2 className="text-section font-semibold">Your audits</h2>
        <p className="text-small text-secondary">{count}</p>
      </div>
      <div className="border-y border-hairline bg-surface">{list}</div>
      <Suspense>
        <OverdueActions />
      </Suspense>
    </PhoneFrame>
  );
}
