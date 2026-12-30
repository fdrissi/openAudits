import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import { ApiError, request } from '../api/client';
import type { ScheduleWeek, WeekEntry, WeekSite } from '../api/types';
import { may } from '../companies';
import { dayAfter, dayAt, dayText, useNow } from '../dates';
import { Button } from '../parts/Button';
import { EmptyState } from '../parts/EmptyState';
import { FailedEmails } from '../parts/FailedEmails';
import { Filter, Search, useAddress } from '../parts/Filters';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { OpenedPlanned } from '../parts/OpenedPlanned';
import { PageTabs } from '../parts/PageTabs';
import { StatusText } from '../parts/StatusText';
import { WebFrame } from '../parts/WebFrame';
import { useSession } from '../session';
import { counted } from '../setup';
import { useWide } from '../useWide';
import { beyondText, mondayOf, nameOf, stateOf, weekDays, weekText, whoText } from '../week';
import { schedulePages } from './Schedules';

const pageSize = 50;

const states = [
  { id: 'late', name: 'Late or missed' },
  { id: 'done', name: 'Done' },
];

// What is planned in one week, by site and day. The week and what it is narrowed down to are in the address.
export function Week() {
  const { me, people } = useSession();
  const { at, choose, address } = useAddress();
  const wide = useWide();
  const now = useNow();
  const today = dayAt(now, me.timeZone);
  const from = mondayOf(at('week'), today);
  const thisWeek = mondayOf(today, today);
  const page = Math.max(0, Math.floor(Number(at('page')) || 0));
  const query = String(new URLSearchParams({ from, search: at('search'), person: at('person'), state: at('state'), page: String(page) }));
  const { week, problem, old, load } = useWeek(query, now);
  const setsUp = may(me, 'set_up');

  // This week has no date in the address: the link to it is right next week too.
  const to = (monday: string) => address({ week: monday === thisWeek ? '' : monday, page: '', open: '' });
  const link = (id: string) => address({ open: id });
  const narrow = (next: Record<string, string>) => choose({ ...next, page: '' });
  const narrowed = ['search', 'person', 'state'].some((name) => at(name));
  const beyond = week ? beyondText(week) : '';
  return (
    <WebFrame
      title="Schedule"
      action={
        setsUp && (
          <LinkButton to="/schedule/new">
            <Icon name="plus" />
            New schedule
          </LinkButton>
        )
      }
    >
      <div className="flex flex-wrap items-center gap-3">
        {setsUp && <PageTabs label="Schedule" pages={schedulePages} />}
        {from !== thisWeek && (
          <LinkButton look="secondary" className="ml-auto" to={to(thisWeek)}>
            This week
          </LinkButton>
        )}
        <div className={`flex items-center gap-1 max-md:w-full ${from === thisWeek ? 'md:ml-auto' : ''}`}>
          <LinkButton look="secondary" className="w-12" aria-label="Previous week" to={to(dayAfter(from, -7))}>
            <Icon name="back" className="-mx-2" />
          </LinkButton>
          <span aria-live="polite" className="min-w-50 flex-1 px-2 text-center font-semibold">
            {weekText(from)}
          </span>
          <LinkButton look="secondary" className="w-12" aria-label="Next week" to={to(dayAfter(from, 7))}>
            <Icon name="forward" className="-mx-2" />
          </LinkButton>
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <div className="min-w-64 flex-1">
          <Search label="Search site, checklist or schedule" value={at('search')} onChange={(search) => narrow({ search })} />
        </div>
        {setsUp && <Filter label="Person" all="Everyone" options={people} value={at('person')} onChange={(person) => narrow({ person })} />}
        <Filter label="State" all="Every state" options={states} value={at('state')} onChange={(state) => narrow({ state })} />
      </div>
      {setsUp && <FailedEmails kind="schedule" />}
      {problem && (
        <EmptyState title="This week did not load" action={<Button onClick={load}>Try again</Button>}>
          {problem}
        </EmptyState>
      )}
      {week && (
        <div className="flex flex-col gap-4">
          {old && (
            <div className="flex flex-wrap items-center gap-x-2">
              <p role="status" className="text-small text-secondary">
                This week may be out of date, because it did not load again.
              </p>
              <Button look="text" onClick={load}>
                Load again
              </Button>
            </div>
          )}
          {week.sites.length === 0 ? (
            <p role="status" className="rounded-panel border border-hairline bg-surface p-4 text-secondary">
              {narrowed ? 'Nothing in this week matches.' : 'Nothing is planned in this week.'}
            </p>
          ) : wide ? (
            <BySite week={week} today={today} link={link} />
          ) : (
            <ByDay week={week} today={today} link={link} />
          )}
          {beyond && <p className="text-small text-secondary">{beyond}</p>}
          {(page > 0 || week.total > pageSize) && (
            <nav aria-label="Pages" className="flex flex-wrap items-center gap-3">
              {page > 0 && (
                <LinkButton look="secondary" to={address({ page: page > 1 ? String(page - 1) : '' })}>
                  Previous sites
                </LinkButton>
              )}
              <span className="text-small text-secondary">
                {week.sites.length > 0 && `Sites ${page * pageSize + 1} to ${page * pageSize + week.sites.length} of `}
                {counted(week.total, 'site')}
              </span>
              {(page + 1) * pageSize < week.total && (
                <LinkButton look="secondary" to={address({ page: String(page + 1) })}>
                  Next sites
                </LinkButton>
              )}
            </nav>
          )}
        </div>
      )}
      {at('open') && <OpenedPlanned key={at('open')} id={at('open')} onChanged={load} onClose={() => choose({ open: '' })} />}
    </WebFrame>
  );
}

// A week that is on the screen stays there when loading it again fails.
function useWeek(query: string, now: Date) {
  const [loaded, setLoaded] = useState<{ query: string; week: ScheduleWeek } | null>(null);
  const [failed, setFailed] = useState<{ query: string; problem: string } | null>(null);
  const [tries, setTries] = useState(0);
  useEffect(() => {
    let over = false;
    request<ScheduleWeek>('GET', `/api/schedule/week?${query}`).then(
      (week) => {
        if (over) return;
        setFailed(null);
        setLoaded({ query, week });
      },
      (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        if (!over) setFailed({ query, problem: error.message });
      },
    );
    return () => {
      over = true;
    };
  }, [query, now, tries]);
  // Neither the days nor the problem of another week belong to this one.
  const week = loaded?.query === query ? loaded.week : null;
  const problem = failed?.query === query ? failed.problem : '';
  return { week, problem: week ? '' : problem, old: week !== null && problem !== '', load: () => setTries((n) => n + 1) };
}

const dayName = (day: string, today: string) => (day === today ? `${dayText(day)}, today` : dayText(day));

// Only where it is another day there than for the person who looks.
const dayThere = (site: WeekSite, today: string) => (site.today === today ? '' : `It is ${dayText(site.today)} there`);

type Address = (id: string) => { search: string };

type ViewProps = { week: ScheduleWeek; today: string; link: Address };

function BySite({ week, today, link }: ViewProps) {
  const days = weekDays(week.from);
  return (
    <div tabIndex={0} role="region" aria-label="Week by site" className="overflow-x-auto rounded-panel border border-hairline bg-surface">
      <table className="w-full min-w-[980px] table-fixed text-left">
        <thead>
          <tr className="align-bottom text-small">
            <th scope="col" className="w-30 py-3 pr-2 pl-4 font-medium text-secondary">
              Site
            </th>
            {days.map((day) => (
              <th
                key={day}
                scope="col"
                aria-current={day === today ? 'date' : undefined}
                className="border-b-2 border-l border-hairline px-2 py-3 font-semibold aria-[current=date]:border-b-link aria-[current=date]:text-link"
              >
                {dayName(day, today)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {week.sites.map((site) => (
            <tr key={site.id} className="border-t border-hairline align-top">
              <th scope="row" className="py-3 pr-2 pl-4 font-semibold wrap-anywhere">
                {site.name}
                {dayThere(site, today) && <span className="block text-small font-normal text-secondary">{dayThere(site, today)}</span>}
              </th>
              {days.map((day) => (
                <td key={day} className="border-l border-hairline px-2 py-3">
                  <ul className="flex flex-col gap-4 empty:hidden">
                    {site.entries
                      .filter((entry) => entry.day === day)
                      .map((entry) => (
                        <li key={entry.id}>
                          <Entry entry={entry} site={site} link={link} />
                        </li>
                      ))}
                  </ul>
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function ByDay({ week, today, link }: ViewProps) {
  return (
    <div className="flex flex-col gap-6">
      {weekDays(week.from).map((day) => {
        const found = week.sites.flatMap((site) => site.entries.filter((entry) => entry.day === day).map((entry) => ({ entry, site })));
        if (found.length === 0) return null;
        return (
          <section key={day} aria-label={dayText(day)}>
            <h2 className={`pb-2 font-semibold ${day === today ? 'text-link' : ''}`}>{dayName(day, today)}</h2>
            <ul className="rounded-panel border border-hairline bg-surface">
              {found.map(({ entry, site }) => (
                <li key={entry.id} className="border-t border-hairline px-4 py-3 first:border-t-0">
                  <Entry entry={entry} site={site} link={link} where />
                </li>
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}

type EntryProps = { entry: WeekEntry; site: WeekSite; link: Address; where?: boolean };

function Entry({ entry, site, link, where = false }: EntryProps) {
  const { status, text } = stateOf(entry);
  return (
    <>
      <Link to={link(entry.id)} preventScrollReset className="block rounded-control py-1 font-semibold wrap-anywhere text-link">
        <span className={where ? '' : 'line-clamp-4'}>{nameOf(entry, site)}</span>
      </Link>
      {where && <span className="block text-small wrap-anywhere text-secondary">{site.name}</span>}
      <span className="block text-small wrap-anywhere text-secondary">{whoText(entry)}</span>
      <span className="block text-small">{status ? <StatusText status={status}>{text}</StatusText> : text}</span>
      {entry.state === 'done' && entry.auditId && (
        <Link to={`/audits/${entry.auditId}/report`} className="flex min-h-12 items-center text-small font-semibold text-link underline md:min-h-8">
          Report
        </Link>
      )}
    </>
  );
}
