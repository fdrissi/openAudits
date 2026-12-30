import { useEffect, useMemo, useState } from 'react';
import { Link, Navigate } from 'react-router';
import type { ComparedRow, Insights as Figures, PeriodKind, QuestionRow } from '../api/types';
import { dayInWords, rangeText, timeAt } from '../dates';
import { ScoreBars } from '../parts/Charts';
import { Choice } from '../parts/Choice';
import { NoFigures, ShowMore, Switch, views, type View } from '../parts/Figures';
import { useAddress } from '../parts/Filters';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { PhoneFrame } from '../parts/PhoneFrame';
import { Table } from '../parts/Table';
import { NeedsAccess } from '../parts/WebFrame';
import { averageText, comparedName, notesOf, percentText, periodNames, pointsText, scoredText } from '../results';
import { useSession } from '../session';
import { change, store } from '../store/db';
import { useLive } from '../store/live';
import { useFigures } from '../useFigures';
import { useWide } from '../useWide';

const periods = ['week', 'month', 'quarter'] as const;
const fewSites = 5;

// The figures on a phone. A wide screen has them in Trends, with the same period in its address.
export function Insights() {
  const { search } = useAddress();
  const wide = useWide();
  return (
    <NeedsAccess title="Insights" needs={['see_results']}>
      {wide ? <Navigate to={{ pathname: '/trends', search }} replace /> : <OfPeriod />}
    </NeedsAccess>
  );
}

function OfPeriod() {
  const { me } = useSession();
  const { at, choose } = useAddress();
  const period: PeriodKind = periods.find((one) => one === at('period')) ?? 'month';
  const [all, setAll] = useState({ period, sites: fewSites });
  const sites = all.period === period ? all.sites : fewSites;
  const { figures, current, problem, again } = useFigures<Figures>(`/api/results/insights?period=${period}&sites=${sites}`);
  const loaded = useMemo(() => (figures && current ? { period, loadedAt: new Date(), figures } : null), [figures, current]);
  // The last ones of each period stay on the phone, to show at once and with no signal.
  const kept = useLive(`insights ${period}`, () => store().insights.get(period));
  useEffect(() => {
    if (loaded) void change([store().insights], async () => void (await store().insights.put(loaded)));
  }, [loaded]);
  const shown = loaded ?? kept;
  const time = shown && `${dayInWords(shown.loadedAt, me.timeZone)}, ${timeAt(shown.loadedAt, me.timeZone)}`;

  return (
    <PhoneFrame
      title="Insights"
      detail={time}
      top={
        <div className="flex flex-col gap-3 pt-2">
          <div role="group" aria-label="Period" className="grid grid-cols-3 gap-2">
            {periods.map((one) => (
              <Choice key={one} chosen={one === period} onChoose={() => choose({ period: one })}>
                {periodNames[one].name}
              </Choice>
            ))}
          </div>
          <Notice>{shown && problem && `These are the last figures that this phone loaded. ${problem}`}</Notice>
        </div>
      }
    >
      {shown ? (
        <Loaded {...shown.figures} onAllSites={problem ? null : (sites) => setAll({ period, sites })} />
      ) : (
        <NoFigures problem={problem} onAgain={again} />
      )}
    </PhoneFrame>
  );
}

type LoadedProps = Figures & {
  // Null when more cannot be loaded.
  onAllSites: ((sites: number) => void) | null;
};

function Loaded({ periods, counted, summary, openActions, overdueActions, sites, sitesAll, mostFailed, onAllSites }: LoadedProps) {
  const { this: now, before, change } = summary;
  const earlier = rangeText(periods.before.from, periods.before.to);
  const any = now.audits > 0 || before.audits > 0;
  const notes = notesOf(counted, any ? periods : undefined);
  const [sitesAs, setSitesAs] = useState<View>('chart');
  return (
    <div className="flex flex-col gap-6 py-4">
      <section className="flex items-start gap-4 px-4">
        <span className={`min-w-18 shrink-0 font-semibold tabular-nums ${now.score === null ? 'text-section' : 'text-score'}`}>{averageText(now)}</span>
        <div className="min-w-0 pt-1 text-small text-secondary">
          {any && <p className="text-body font-semibold text-ink">{pointsText(change)}</p>}
          <p>{now.audits > 0 ? `Average score ${scoredText(now)}, ${rangeText(periods.this.from, periods.this.to)}` : `No audits were finished from ${rangeText(periods.this.from, periods.this.to)}.`}</p>
          <p>{`${averageText(before)} from ${earlier}`}</p>
          {notes && <p className="pt-2">{notes}</p>}
        </div>
      </section>
      <div className="divide-y divide-hairline border-y border-hairline bg-surface">
        <ToActions name="Overdue actions" show="overdue" count={overdueActions} late={overdueActions > 0} />
        <ToActions name="Open actions" show="open" count={openActions} />
      </div>
      {sites.length > 0 && (
        <section className="flex flex-col gap-2">
          <div className="flex flex-wrap items-center justify-between gap-2 px-4">
            <div>
              <h2 className="text-section font-semibold">Average score by site</h2>
              <p className="text-small text-secondary">Lowest first</p>
            </div>
            <Switch label="Show the sites as" options={views} value={sitesAs} onChange={setSitesAs} />
          </div>
          <div className="flex flex-col gap-3 border-y border-hairline bg-surface px-4 pt-2 pb-3">
            {sitesAs === 'chart' ? <ScoreBars label="Average score by site" rows={sites} /> : <SiteTable rows={sites} names={periodNames[periods.kind]} />}
            {onAllSites ? <ShowMore shown={sites.length} all={sitesAll} onMore={onAllSites} /> : sites.length < sitesAll && <p className="text-small text-secondary">{`${sites.length} of ${sitesAll.toLocaleString('en-GB')} shown`}</p>}
          </div>
        </section>
      )}
      {now.audits > 0 && (
        <section className="flex flex-col gap-2">
          <h2 className="px-4 text-section font-semibold">Most failed questions</h2>
          <div className="border-y border-hairline bg-surface">
            {mostFailed.length > 0 ? <MostFailed rows={mostFailed} /> : <p className="px-4 py-3 text-secondary">No question failed.</p>}
          </div>
        </section>
      )}
      <LinkButton look="text" className="mx-2 -my-2 self-start" to={{ pathname: '/trends', search: `?period=${periods.kind}` }}>
        See trends, print or export
      </LinkButton>
    </div>
  );
}

function ToActions({ name, show, count, late = false }: { name: string; show: string; count: number; late?: boolean }) {
  return (
    <Link to={`/actions?show=${show}`} className="flex min-h-12 items-center justify-between gap-4 px-4 py-3">
      <span>{name}</span>
      <span className={`font-semibold tabular-nums ${late ? 'text-fail' : ''}`}>{count.toLocaleString('en-GB')}</span>
    </Link>
  );
}

function SiteTable({ rows, names }: { rows: ComparedRow[]; names: { this: string; before: string } }) {
  return (
    <Table
      label="Average score by site"
      inPanel
      fits
      columns={[
        { name: 'Site', width: 40, cell: (row) => <span className="font-semibold wrap-anywhere">{comparedName(row)}</span> },
        { name: names.this, width: 30, number: true, cell: (row) => <span className="font-semibold">{averageText({ audits: row.of, score: row.this })}</span> },
        { name: names.before, width: 30, number: true, cell: (row) => percentText(row.before) },
        { name: 'Change', width: 0, cell: (row) => pointsText(row.change), folded: (row) => pointsText(row.change) },
      ]}
      rows={rows}
      rowKey={({ id }) => id}
      empty=""
    />
  );
}

function MostFailed({ rows }: { rows: QuestionRow[] }) {
  return (
    <ul aria-label="Most failed questions" className="divide-y divide-hairline">
      {rows.map((row) => {
        const of = row.passed + row.failed + row.notApplicable;
        return (
          <li key={`${row.checklistId} ${row.questionId}`} className="flex items-center justify-between gap-3 px-4 py-3">
            <span className="min-w-0">
              <span className="block wrap-anywhere">{row.text}</span>
              <span className="block text-small wrap-anywhere text-secondary">{row.checklistName}</span>
            </span>
            <span className="shrink-0 text-right text-small">
              <span className="font-semibold tabular-nums">{`${row.failed.toLocaleString('en-GB')} of ${of.toLocaleString('en-GB')}`}</span>
              <span className="block text-secondary">{of === 1 ? 'audit' : 'audits'}</span>
            </span>
          </li>
        );
      })}
    </ul>
  );
}
