import { useId, useMemo, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import type { ActionList, LatestRow, NamedChoice, NextPlanned, RepeatFailures, ResultRow, SiteResults } from '../api/types';
import { dayAt, dayInWords, shortDay, timeAt } from '../dates';
import { Standing } from '../parts/ActionParts';
import { Button } from '../parts/Button';
import { CheckList } from '../parts/CheckList';
import { About, NoFigures, Pages, Part, PrintButton, ShowMore, useRowCounts } from '../parts/Figures';
import { useAddress } from '../parts/Filters';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { Sheet } from '../parts/Sheet';
import { Table } from '../parts/Table';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { failedText } from '../results';
import { useSession } from '../session';
import { counted } from '../setup';
import { download } from '../share';
import { useFigures } from '../useFigures';
import { useBeside, useOnPaper, useWide } from '../useWide';
import { whoText } from '../week';
import { scoreText } from '../wording';
import { lastFour, RepeatTable } from './Repeats';

const pageSize = 20;
const mostColumns = 6;
const fewActions = 5;

export function Overview() {
  return (
    <NeedsAccess title="Overview" needs={['see_results']}>
      <Now />
    </NeedsAccess>
  );
}

// How the sites stand now. The page of the sites and the checklists beside each other are in the address.
function Now() {
  const { me } = useSession();
  const { at, choose, address } = useAddress();
  const columns = at('columns').split(',').filter(Boolean);
  const shown = columns.map((id) => ['checklist', id]);
  const sites = useFigures<SiteResults>(`/api/results/sites?${new URLSearchParams([['page', at('page')], ...shown])}`);
  const repeats = useFigures<RepeatFailures>('/api/results/repeats?first=1');
  const overdue = useFigures<ActionList>('/api/actions?tab=overdue');
  const next = useFigures<NextPlanned[]>('/api/schedule/next');
  const all = [sites, repeats, overdue, next];
  const again = () => all.filter(({ problem }) => problem).forEach((one) => one.again());
  const nothing = all.every(({ figures }) => !figures);
  const [choosing, setChoosing] = useState(false);
  // The time that the figures are of.
  const now = useMemo(() => new Date(), [sites.figures, repeats.figures, overdue.figures, next.figures]);
  const today = dayAt(now, me.timeZone);
  const stamp = `${dayInWords(now, me.timeZone, true)}, ${timeAt(now, me.timeZone)}`;

  return (
    <WebFrame
      title="Overview"
      detail={nothing ? '' : stamp}
      action={
        <div className="flex flex-wrap gap-3">
          <PrintButton name={`Overview, ${stamp}`} disabled={all.some(({ figures, current }) => !figures || !current)} />
          <Button look="secondary" disabled={!sites.figures || !sites.current || sites.old} onClick={() => download(`/api/results/overview/export?${new URLSearchParams(shown)}`)}>
            <Icon name="download" />
            Export
          </Button>
        </div>
      }
    >
      {nothing && <NoFigures problem={all.find(({ problem }) => problem)?.problem ?? ''} onAgain={again} />}
      <Notice>{all.some(({ old }) => old) && 'Some of these figures may be out of date, because they did not load again.'}</Notice>
      {/* All parts come at once, so that nothing moves away under a finger. */}
      {!nothing && all.every(({ figures, problem }) => figures || problem) && (
        <>
          {sites.figures && <About counted={sites.figures.counted} />}
          <Part title="Score by site" aside={<span className="text-small text-secondary">Latest audit of each checklist</span>}>
            <Loaded of={sites}>
              {(figures) =>
                figures.all === 0 ? (
                  <p className="text-secondary">No audits were finished yet. The score of each site shows here after its first audit.</p>
                ) : (
                  <>
                    <BySite {...figures} today={today}>
                      <Pages page={figures.page} pages={figures.pages} all={figures.all} size={pageSize} shown={figures.sites.length} of="site" to={(page) => address({ page: page > 1 ? String(page) : '' })} />
                    </BySite>
                    {figures.others.length > 0 && (
                      <Button look="secondary" className="self-start" onClick={() => setChoosing(true)}>
                        {counted(figures.others.length, 'more checklist')}
                      </Button>
                    )}
                    {choosing && (
                      <Checklists shown={figures.checklists} others={figures.others} onChoose={(ids) => choose({ columns: ids.join(',') })} onClose={() => setChoosing(false)} />
                    )}
                  </>
                )
              }
            </Loaded>
            <div className="-mx-2 -my-2 flex flex-wrap gap-x-2 print:hidden">
              <LinkButton look="text" to="/reports">
                See all reports
              </LinkButton>
              <LinkButton look="text" to="/trends">
                See trends
              </LinkButton>
            </div>
          </Part>
          <Part title="Repeat failures">
            <Loaded of={repeats}>
              {({ failures, all }) =>
                all === 0 ? (
                  <p className="text-secondary">No question failed more than once in the last 4 audits of a checklist at a site.</p>
                ) : (
                  <>
                    <p className="text-small text-secondary">{lastFour}</p>
                    <RepeatTable rows={failures} />
                    {all > failures.length && (
                      <LinkButton look="text" className="-mx-2 -my-2 self-start print:hidden" to="/overview/repeats">
                        {`See all ${all.toLocaleString('en-GB')} repeat failures`}
                      </LinkButton>
                    )}
                  </>
                )
              }
            </Loaded>
          </Part>
          <div className="grid items-start gap-6 min-[1040px]:grid-cols-2 print:block print:*:mb-6">
            <Part title="Overdue actions" whole>
              <Loaded of={overdue}>
                {({ actions, counts }) =>
                  actions.length === 0 ? (
                    <p className="text-secondary">No action is over its date.</p>
                  ) : (
                    <ul className="-my-2 divide-y divide-hairline">
                      {actions.slice(0, fewActions).map((action) => (
                        <li key={action.id} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-3">
                          <Link to={`/actions/${action.id}`} className="min-w-48 flex-1">
                            <span className="block font-semibold wrap-anywhere text-link">{action.question}</span>
                            <span className="block text-small wrap-anywhere text-secondary">{`${action.siteName}, ${action.fixerName}`}</span>
                          </Link>
                          <Standing action={action} now={now} />
                        </li>
                      ))}
                      {counts.overdue > fewActions && <li className="py-3 text-small text-secondary">{`${fewActions} of ${counts.overdue.toLocaleString('en-GB')} shown`}</li>}
                    </ul>
                  )
                }
              </Loaded>
              <LinkButton look="text" className="-mx-2 -my-2 self-start print:hidden" to={`/actions?show=${overdue.figures?.counts.overdue === 0 ? 'open' : 'overdue'}`}>
                {(overdue.figures?.counts.overdue ?? 0) > fewActions ? 'See all overdue actions' : 'See all actions'}
              </LinkButton>
            </Part>
            <Part title="Upcoming audits" whole>
              <Loaded of={next}>
                {(planned) =>
                  planned.length === 0 ? (
                    <p className="text-secondary">No audit is planned.</p>
                  ) : (
                    <ul className="-my-2 divide-y divide-hairline">
                      {planned.map((one) => (
                        <li key={one.id} className="grid grid-cols-[6.5rem_minmax(0,1fr)] gap-x-4 py-3">
                          <span className="font-semibold">{one.day === one.today ? `Today ${one.finishBy}` : shortDay(one.day, one.today)}</span>
                          <span>
                            <Link to={`/schedule?open=${one.id}`} className="block wrap-anywhere text-link">
                              {`${one.checklistName}, ${one.siteName}`}
                            </Link>
                            <span className="block text-small wrap-anywhere text-secondary">{whoText(one)}</span>
                          </span>
                        </li>
                      ))}
                    </ul>
                  )
                }
              </Loaded>
              <LinkButton look="text" className="-mx-2 -my-2 self-start print:hidden" to="/schedule">
                Open the schedule
              </LinkButton>
            </Part>
          </div>
        </>
      )}
    </WebFrame>
  );
}

type LoadedProps<T> = { of: Pick<ReturnType<typeof useFigures<T>>, 'figures' | 'problem' | 'again'>; children: (figures: T) => ReactNode };

// One part of the page, or why it is missing while the others are there.
function Loaded<T>({ of: { figures, problem, again }, children }: LoadedProps<T>) {
  if (figures) return children(figures);
  return (
    <>
      <p role="status">{`This part did not load. ${problem}`}</p>
      <Button look="secondary" className="self-start" onClick={again}>
        Try again
      </Button>
    </>
  );
}

// children is the way to the other sites, for when all of these are on screen.
type BySiteProps = Pick<SiteResults, 'checklists' | 'sites'> & { today: string; children: ReactNode };

const averageName = 'Average of these';

// The checklists stand beside each other where they have the room, and below each other elsewhere, with a few sites
// first so that the rest of the page is not far away.
function BySite({ checklists, sites, today, children }: BySiteProps) {
  const [wide, beside, onPaper] = [useWide(), useBeside(), useOnPaper()];
  const { rows, show } = useRowCounts(sites.map(({ id }) => id).join(), { sites: 5 });
  if (beside || onPaper || (wide && checklists.length < 4)) {
    const width = Math.floor(100 / (checklists.length + 2));
    return (
      <>
        <Table
          label="Score by site"
          inPanel
          fits
          columns={[
            { name: 'Site', width, cell: ({ name }) => <span className="font-semibold">{name}</span> },
            ...checklists.map(({ id, name }, i) => ({ id, name, width, cell: ({ latest }: LatestRow) => latest[i] && <Latest audit={latest[i]} today={today} /> })),
            { name: averageName, width, number: true, cell: ({ average }) => <span className="font-semibold">{scoreText({ score: average })}</span> },
          ]}
          rows={sites}
          rowKey={({ id }) => id}
          empty=""
        />
        {children}
      </>
    );
  }
  return (
    <>
      <ul className="divide-y divide-hairline">
        {sites.slice(0, rows.sites).map(({ id, name, latest, average }) => (
          <li key={id} className="py-3 first:pt-0">
            <h3 className="font-semibold wrap-anywhere">{name}</h3>
            <ul>
              {checklists.map((checklist, i) => {
                const audit = latest[i];
                return (
                  audit && (
                    <li key={checklist.id}>
                      <Link to={`/audits/${audit.id}/report`} className="grid min-h-12 grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-4 py-2">
                        <span className="wrap-anywhere text-link">{checklist.name}</span>
                        <span className="font-semibold tabular-nums">{scoreText(audit)}</span>
                        <span className="text-small text-secondary">
                          <Failed audit={audit} />
                          {`, ${shortDay(audit.date, today)}`}
                        </span>
                      </Link>
                    </li>
                  )
                );
              })}
            </ul>
            <p className="flex justify-between gap-4 pt-1 text-small">
              <span className="text-secondary">{averageName}</span>
              <span className="font-semibold tabular-nums">{scoreText({ score: average })}</span>
            </p>
          </li>
        ))}
      </ul>
      <ShowMore shown={Math.min(rows.sites, sites.length)} all={sites.length} onMore={show('sites')} />
      {rows.sites >= sites.length && children}
    </>
  );
}

type LatestProps = { audit: ResultRow; today: string };

const Failed = ({ audit }: Pick<LatestProps, 'audit'>) => <span className={audit.failed > 0 ? 'text-fail' : ''}>{failedText(audit)}</span>;

const Latest = ({ audit, today }: LatestProps) => (
  <Link to={`/audits/${audit.id}/report`} className="block min-w-20 whitespace-normal">
    <span className="block font-semibold tabular-nums text-link">{scoreText(audit)}</span>
    <span className="block text-small text-secondary">
      <Failed audit={audit} />
    </span>
    <span className="block text-small text-secondary">{shortDay(audit.date, today)}</span>
  </Link>
);

type ChecklistsProps = { shown: NamedChoice[]; others: NamedChoice[]; onChoose: (ids: string[]) => void; onClose: () => void };

function Checklists({ shown, others, onChoose, onClose }: ChecklistsProps) {
  const heading = useId();
  const [chosen, setChosen] = useState(shown.map(({ id }) => id));
  const problem = chosen.length === 0 ? 'Pick at least one.' : chosen.length > mostColumns ? `Pick no more than ${mostColumns}.` : '';
  const options = [...shown, ...others].sort((a, b) => a.name.localeCompare(b.name));
  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => {
        const show = (ids: string[]) => {
          onChoose(ids);
          close();
        };
        return (
          <>
            <h2 id={heading} tabIndex={-1} className="text-section font-semibold">
              Checklists to show
            </h2>
            <CheckList label="Checklists" hint={`Up to ${mostColumns} fit beside each other.`} options={options} chosen={chosen} error={problem} onChange={setChosen} />
            <Button disabled={problem !== ''} onClick={() => show(chosen)}>
              Show these
            </Button>
            <Button look="secondary" onClick={() => show([])}>
              Show the ones used most
            </Button>
            <Button look="secondary" onClick={close}>
              Cancel
            </Button>
          </>
        );
      }}
    </Sheet>
  );
}
