import { useEffect, useId, useState, type ReactNode } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router';
import { ApiError, request } from '../api/client';
import type { Ends, Frequency, MonthDay, RuleUnit, ScheduleChoices, ScheduleKept, ScheduleLook, ScheduleStop, ScheduleView, WarnUnit } from '../api/types';
import { dayAfter, dayAt, dayText, useNow } from '../dates';
import { newId } from '../ids';
import { Button } from '../parts/Button';
import { CheckRow } from '../parts/CheckRow';
import { Choice } from '../parts/Choice';
import { EmptyState } from '../parts/EmptyState';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { NumberField } from '../parts/NumberField';
import { Panel } from '../parts/Panel';
import { Picker } from '../parts/Picker';
import { SelectField } from '../parts/SelectField';
import { useSaving } from '../parts/SetUp';
import { Sheet } from '../parts/Sheet';
import { TextArea } from '../parts/TextArea';
import { TextField } from '../parts/TextField';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { checkSchedule, daysOf, maxCategory, maxText, maxTitle, stepOf, type ScheduleField } from '../schedule';
import {
  beginning,
  changeOf,
  clashLines,
  copyOf,
  daysLike,
  detailsOf,
  draftOf,
  isOver,
  keptLines,
  newDraft,
  preview,
  problemOf,
  problemWords,
  ruleOf,
  settingsText,
  summaryText,
  timesText,
  usualFinish,
  weekdays,
  weeksOfMonth,
  type RuleDraft,
  type ScheduleDraft,
} from '../scheduleForm';
import { useSession } from '../session';
import { choices as options, counted } from '../setup';

const also = 'The ones for you are under Today.';

// A number and its unit, below each other where large text leaves too little room.
const numberAndUnit = 'flex flex-wrap gap-4 *:first:w-[6rem] *:last:max-w-[12.5rem] *:last:flex-1 *:last:basis-[9rem]';

export function NewSchedule() {
  const copied = useSearchParams()[0].get('copy') ?? '';
  return (
    <NeedsAccess title="New schedule" needs={['set_up']} also={also}>
      <Loading key={copied} id={copied} title="New schedule" />
    </NeedsAccess>
  );
}

export function Schedule() {
  const id = useParams().id!;
  return (
    <NeedsAccess title="Change schedule" needs={['set_up']} also={also}>
      <Loading key={id} id={id} title="Change schedule" />
    </NeedsAccess>
  );
}

// id is the one to change or to copy, or empty.
function Loading({ id, title }: { id: string; title: string }) {
  const [loaded, setLoaded] = useState<{ view: ScheduleView | null; choices: ScheduleChoices } | null>(null);
  const [problem, setProblem] = useState('');
  useEffect(() => {
    Promise.all([id ? request<ScheduleView>('GET', `/api/schedules/${id}`) : null, request<ScheduleChoices>('GET', '/api/schedules/choices')]).then(
      ([view, choices]) => setLoaded({ view, choices }),
      (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        setProblem(error.status === 404 ? 'There is no schedule here.' : error.message);
      },
    );
  }, []);
  const copied = title === 'New schedule';
  if (loaded?.view && !copied && (loaded.view.stoppedFrom || loaded.view.otherSites > 0)) return <Fixed view={loaded.view} />;
  if (loaded) return <Form title={title} view={loaded.view} copied={copied} choices={loaded.choices} />;
  return (
    <WebFrame title={title}>
      {problem && (
        <EmptyState title="This page did not load" action={<Button onClick={() => location.reload()}>Try again</Button>}>
          {problem}
        </EmptyState>
      )}
    </WebFrame>
  );
}

const frequencies: { value: Frequency; name: string }[] = [
  { value: 'daily', name: 'Daily' },
  { value: 'weekly', name: 'Weekly' },
  { value: 'monthly', name: 'Monthly' },
  { value: 'quarterly', name: 'Quarterly' },
  { value: 'yearly', name: 'Yearly' },
  { value: 'custom', name: 'Custom' },
];

const shown: ScheduleField[] = [
  'title',
  'category',
  'description',
  'checklistId',
  'siteIds',
  'peopleIds',
  'frequency',
  'every',
  'weekdays',
  'day',
  'start',
  'times',
  'until',
  'from',
  'rule',
  'startTime',
  'finishBy',
  'warnNumber',
  'notify',
  'early',
];

const minute = 60_000;

type FormProps = { title: string; view: ScheduleView | null; copied: boolean; choices: ScheduleChoices };

function Form({ title, view, copied, choices }: FormProps) {
  const session = useSession();
  const { me, company, departments } = session;
  // Nobody plans for a place that they have no access to, or for somebody who does no audits.
  const checklists = session.checklists.filter(({ elsewhere }) => !elsewhere);
  const sites = session.sites.filter(({ elsewhere }) => !elsewhere);
  const people = session.people.filter(({ noAudits }) => !noAudits);
  const navigate = useNavigate();
  const now = useNow(minute);
  const changing = copied ? null : view;
  // Made here, so that saving it twice makes one.
  const [id] = useState(() => changing?.id ?? newId());
  const zoneOf = new Map(sites.map((site) => [site.id, site.timeZone]));
  const zoneAt = (one: string) => zoneOf.get(one) ?? me.timeZone;
  const todayAt = (ids: string[]) => {
    const zones = new Set(ids.map(zoneAt));
    return [...(zones.size > 0 ? zones : [me.timeZone])].map((zone) => dayAt(now, zone)).sort()[0]!;
  };
  // Tomorrow, because the time of today may be over.
  const [first] = useState(() => dayAfter(todayAt([]), 1));
  const [before] = useState(() => (changing ? draftOf(changing) : null));
  const [draft, setDraft] = useState(() => before ?? (view ? copyOf(view, first) : newDraft(first, company.usualFinish)));
  const [from, setFrom] = useState(changing ? first : '');
  // The days and the time follow the start date and the sites until somebody chooses them.
  const [own, setOwn] = useState({ days: view !== null, finish: view !== null });
  const [departmentId, setDepartmentId] = useState('');
  const [tried, setTried] = useState(false);
  const [unread, setUnread] = useState(false);
  const [stopping, setStopping] = useState(false);
  const saving = useSaving(shown);
  const titles = useId();
  const categories = useId();

  const today = todayAt(draft.siteIds);
  const details = detailsOf(draft);
  const found = checkSchedule(details, today, changing ? from || 'none' : '', changing?.rule.start ?? '');
  const problems = { ...saving.problems, ...(tried && found) };
  const left = Object.keys(problems).length;
  const gone = view?.gone ?? {};
  const { rule } = draft;
  const [every, unit] = stepOf(ruleOf(rule));
  const start = changing && from > rule.start ? from : rule.start;
  const planned = !['frequency', 'every', 'weekdays', 'monthDay', 'day', 'week', 'start', 'ends', 'times', 'until', 'from', 'rule'].some((field) => found[field as ScheduleField]);
  const { look, ask } = useLook(id, planned && draft.checklistId && draft.siteIds.length > 0 && !found.siteIds ? changeOf(draft, from, 1) : null);
  // Where a change finds an audit of today already, that one stays.
  const already = before && daysOf(ruleOf(before.rule), today, today).length > 0 ? before.siteIds : [];
  const over = !draft.finishBy ? 0 : draft.siteIds.filter((one) => !already.includes(one) && isOver(today, draft.finishBy, zoneAt(one), now)).length;
  const counted = start < today ? today : start;
  const begins = planned ? beginning(details, counted, today, draft.siteIds.length, over) : { from: counted, over: 0, note: '' };
  const months = !planned ? null : preview(details.rule, draft.siteIds.length, begins.from, begins.over);

  function change(part: Partial<ScheduleDraft>) {
    const next = { ...draft, ...part };
    if (part.siteIds && !own.finish) next.finishBy = usualFinish(session, sites.filter((site) => next.siteIds.includes(site.id)));
    setDraft(next);
    setUnread(false);
    saving.forget(...Object.keys(saving.problems));
  }

  function changeRule(part: Partial<RuleDraft>) {
    const follows = part.start && !own.days ? daysLike(part.start) : {};
    if (part.weekdays || part.day !== undefined || part.week || part.weekday) setOwn({ ...own, days: true });
    change({ rule: { ...rule, ...follows, ...part } });
  }

  function save() {
    setTried(true);
    if (Object.keys(found).length > 0) return saving.refuse('', found);
    void saving.run(async () => {
      // Nobody saves before they could read which days are taken or stay.
      if (!look && hasNews(await ask())) return setUnread(true);
      const saved = await request<ScheduleView>('PUT', `/api/schedules/${id}`, changeOf(draft, from, (changing?.rev ?? 0) + 1));
      await navigate('/schedule/all', { state: { note: `${saved.title} is ${changing ? 'changed' : 'planned'}.` } });
    });
  }

  const nameOf = (list: { id: string; name: string }[], one: string) => list.find((row) => row.id === one)?.name ?? gone[one] ?? '';
  const checklistName = nameOf(checklists, draft.checklistId);
  const siteNames = draft.siteIds.map((one) => nameOf(sites, one));
  const peopleNames = draft.peopleIds.map((one) => nameOf(people, one));
  const lost = (ids: string[], note: string) => ids.filter((one) => one in gone).map((one) => ({ id: one, name: `${gone[one]} (${note})`, words: '' }));
  const tagsOf = new Map<string, string>();
  for (const tag of [...choices.siteTags, ...choices.peopleTags]) for (const id of tag.ids) tagsOf.set(id, `${tagsOf.get(id) ?? ''} ${tag.name}`);
  const zones = new Set(draft.siteIds.map((one) => zoneOf.get(one)));
  const month = rule.start && dayText(`${rule.start.slice(0, 7)}-01`).split(' ')[2];

  return (
    <WebFrame title={title}>
      <form
        ref={saving.form}
        noValidate
        className="grid items-start gap-6 lg:grid-cols-[minmax(0,5fr)_minmax(0,3fr)]"
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        <div className="flex min-w-0 flex-col gap-6">
          <Notice look="problem">{changing && problemOf(changing) && `${problemWords[problemOf(changing)]}.`}</Notice>
          <p className="-mb-3 text-small text-secondary">Fields marked * are required.</p>
          <Section name="Details">
            <TextField
              label="Title"
              required
              autoComplete="off"
              maxLength={maxTitle}
              list={titles}
              placeholder="Pick one or type a new title"
              value={draft.title}
              error={problems.title}
              onChange={(title) => change({ title })}
            />
            <TextField
              label="Category"
              autoComplete="off"
              maxLength={maxCategory}
              list={categories}
              value={draft.category}
              error={problems.category}
              onChange={(category) => change({ category })}
            />
            <TextArea
              label="Description"
              maxLength={maxText}
              placeholder="Shown to the people who do it"
              value={draft.description}
              error={problems.description}
              onChange={(description) => change({ description })}
            />
            <Suggestions id={titles} texts={choices.titles} />
            <Suggestions id={categories} texts={[...new Set([...choices.categories, 'Routine', 'Spot check', 'Follow-up', 'After a complaint'])]} />
          </Section>
          <Section name="What">
            <SelectField
              label="Checklist"
              required
              options={[
                ...(draft.checklistId ? [] : [{ value: '', label: 'Pick a checklist' }]),
                ...lost([draft.checklistId], 'archived').map(({ id: value, name: label }) => ({ value, label })),
                ...checklists.map(({ id: value, name: label }) => ({ value, label })),
              ]}
              value={draft.checklistId}
              error={problems.checklistId}
              onChange={(checklistId) => change({ checklistId })}
            />
          </Section>
          <Section name="Where">
            {departments.length > 0 && (
              <SelectField
                label="Company or department"
                options={[{ value: '', label: 'All of them' }, ...options(departments, departmentId)]}
                value={departmentId}
                onChange={setDepartmentId}
              />
            )}
            <Picker
              required
              label="Sites"
              many="sites"
              options={[
                ...lost(draft.siteIds, 'archived'),
                ...sites
                  .filter((site) => !departmentId || site.departmentId === departmentId || draft.siteIds.includes(site.id))
                  .map((site) => ({ id: site.id, name: site.name, words: `${site.code} ${site.address} ${tagsOf.get(site.id) ?? ''}` })),
              ]}
              chosen={draft.siteIds}
              error={problems.siteIds}
              empty="There are no sites here yet."
              onChange={(siteIds) => change({ siteIds })}
            />
          </Section>
          <Section name="Who">
            <Picker
              required
              label="People"
              many="people"
              options={[...lost(draft.peopleIds, 'cannot do audits'), ...people.map((person) => ({ id: person.id, name: person.name, words: `${person.jobTitle} ${tagsOf.get(person.id) ?? ''}` }))]}
              chosen={draft.peopleIds}
              error={problems.peopleIds}
              empty="There is nobody here yet."
              onChange={(peopleIds) => change({ peopleIds })}
            />
            {draft.peopleIds.length > 1 && <p className="text-small text-secondary">Each audit goes to all of them. Whoever starts first does it.</p>}
          </Section>
          <Section name="When">
            <Group name="How often" error={problems.frequency}>
              {frequencies.map(({ value, name }) => (
                <Choice key={value} chosen={rule.frequency === value} onChoose={() => changeRule({ frequency: value })}>
                  {name}
                </Choice>
              ))}
            </Group>
            {rule.frequency === 'custom' && (
              <div className={numberAndUnit}>
                <NumberField label="Every" required whole value={rule.every} error={problems.every} onChange={(every) => changeRule({ every })} />
                <SelectField
                  label="Days, weeks or months"
                  options={[
                    { value: 'days', label: 'days' },
                    { value: 'weeks', label: 'weeks' },
                    { value: 'months', label: 'months' },
                  ]}
                  value={rule.unit}
                  onChange={(value) => changeRule({ unit: value as RuleUnit })}
                />
              </div>
            )}
            {rule.frequency && unit === 'weeks' && (
              <Group name="On these days" error={problems.weekdays}>
                {weekdays.map((name, i) => {
                  const on = rule.weekdays.includes(i + 1);
                  return (
                    <Choice key={name} chosen={on} onChoose={() => changeRule({ weekdays: on ? rule.weekdays.filter((day) => day !== i + 1) : [...rule.weekdays, i + 1].sort() })}>
                      <span aria-hidden="true">{name.slice(0, 3)}</span>
                      <span className="sr-only">{name}</span>
                    </Choice>
                  );
                })}
              </Group>
            )}
            {rule.frequency && unit === 'months' && (
              <div className="flex flex-wrap items-start gap-4">
                <div className="w-full md:w-64">
                  <SelectField
                    label="Which day"
                    options={[
                      { value: 'day', label: 'A day of the month' },
                      { value: 'last', label: 'The last day of the month' },
                      { value: 'weekday', label: 'A weekday of the month' },
                    ]}
                    value={rule.monthDay}
                    onChange={(value) => changeRule({ monthDay: value as MonthDay })}
                  />
                </div>
                {rule.monthDay === 'day' && (
                  <div className="w-32">
                    <NumberField label="Day" required whole value={rule.day} error={problems.day} onChange={(day) => changeRule({ day })} />
                  </div>
                )}
                {rule.monthDay === 'weekday' && (
                  <>
                    <div className="w-32">
                      <SelectField
                        label="Week"
                        options={weeksOfMonth.map((name, i) => ({ value: String(i + 1), label: name }))}
                        value={String(rule.week)}
                        onChange={(week) => changeRule({ week: Number(week) })}
                      />
                    </div>
                    <div className="w-44">
                      <SelectField
                        label="Weekday"
                        options={weekdays.map((name, i) => ({ value: String(i + 1), label: name }))}
                        value={String(rule.weekday)}
                        onChange={(weekday) => changeRule({ weekday: Number(weekday) })}
                      />
                    </div>
                  </>
                )}
                {every > 1 && month && <p className="w-full text-small text-secondary">{`Counted from the month of the start date, ${month}.`}</p>}
              </div>
            )}
            <div className="grid items-start gap-4 md:grid-cols-2">
              <TextField
                label="Start date"
                type="date"
                required
                min={changing && changing.rule.start < today ? changing.rule.start : today}
                value={rule.start}
                error={problems.start}
                onChange={(start) => changeRule({ start })}
              />
              <SelectField
                label="Ends"
                options={[
                  { value: 'never', label: 'Never' },
                  { value: 'count', label: 'After a number of times' },
                  { value: 'date', label: 'On a date' },
                ]}
                value={rule.ends}
                onChange={(value) => changeRule({ ends: value as Ends })}
              />
              {rule.ends === 'count' && (
                <NumberField label="Number of times" required whole value={rule.times} error={problems.times} onChange={(times) => changeRule({ times })} />
              )}
              {rule.ends === 'date' && (
                <TextField label="Last date" type="date" required min={rule.start} value={rule.until} error={problems.until} onChange={(until) => changeRule({ until })} />
              )}
            </div>
            <div className="side-by-side gap-4">
              <TextField label="Start time" type="time" value={draft.startTime} error={problems.startTime} onChange={(startTime) => change({ startTime })} />
              <TextField
                label="Finish by"
                type="time"
                required
                value={draft.finishBy}
                error={problems.finishBy}
                onChange={(finishBy) => {
                  setOwn({ ...own, finish: true });
                  change({ finishBy });
                }}
              />
            </div>
            {zones.size > 1 && <p className="text-small text-secondary">The sites are in different time zones. The times are those at each site.</p>}
            <Wrong error={problems.rule} />
          </Section>
          <Section name="Settings">
            <div className="-mx-4 -mt-2 -mb-4 *:last:border-b-0">
              <CheckRow name="Email before it is due" detail="To the people doing it" checked={draft.warns} onChange={(warns) => change({ warns })} />
              {draft.warns && (
                <Extra>
                  <div className={numberAndUnit}>
                    <NumberField label="How long" required whole value={draft.warnNumber} error={problems.warnNumber} onChange={(warnNumber) => change({ warnNumber })} />
                    <SelectField
                      label="Hours or days"
                      options={[
                        { value: 'hours', label: 'hours before' },
                        { value: 'days', label: 'days before' },
                      ]}
                      value={draft.warnUnit}
                      onChange={(value) => change({ warnUnit: value as WarnUnit })}
                    />
                  </div>
                </Extra>
              )}
              <CheckRow name="Notify someone else" detail="When it is done, or if it is late" checked={draft.notifies} onChange={(notifies) => change({ notifies })} />
              {draft.notifies && (
                <Extra>
                  <TextField
                    label="Their email"
                    type="email"
                    required
                    autoComplete="off"
                    placeholder="name@example.com"
                    value={draft.notify}
                    error={problems.notify}
                    onChange={(notify) => change({ notify })}
                  />
                </Extra>
              )}
              <CheckRow name="Lock after the due date" detail="A late audit cannot be started" checked={draft.locks} onChange={(locks) => change({ locks })} />
              <CheckRow name="Allow reassign or swap" detail="People can hand it to each other" checked={draft.swaps} onChange={(swaps) => change({ swaps })} />
              <CheckRow
                name="Allow early start"
                detail={draft.startTime ? `Before ${draft.startTime} on the day` : 'Before the day itself'}
                checked={draft.early}
                onChange={(early) => change({ early })}
              />
              {draft.early && (
                <Extra>
                  <div className="flex flex-wrap gap-4 *:w-[6rem]">
                    <NumberField label="Days" whole value={draft.earlyDays} aria-invalid={problems.early ? true : undefined} onChange={(earlyDays) => change({ earlyDays })} />
                    <NumberField label="Hours" whole value={draft.earlyHours} onChange={(earlyHours) => change({ earlyHours })} />
                  </div>
                  <Wrong error={problems.early} />
                </Extra>
              )}
            </div>
          </Section>
          {changing && (
            <Section name="From which day">
              <p className="text-secondary">What is planned from that day on is planned again. What was started, finished, skipped or given to somebody stays as it is.</p>
              <div className="md:w-1/2 md:pr-2">
                <TextField
                  label="The change counts from"
                  type="date"
                  required
                  min={today}
                  value={from}
                  error={problems.from}
                  onChange={(day) => {
                    setFrom(day);
                    setUnread(false);
                    saving.forget(...Object.keys(saving.problems));
                  }}
                />
              </div>
            </Section>
          )}
        </div>
        <Panel aria-labelledby="summary" className="flex min-w-0 flex-col gap-4 p-4 *:empty:-mb-4 lg:sticky lg:top-4">
          <h2 id="summary" className="text-section font-semibold">
            Summary
          </h2>
          <p aria-live="polite" className="wrap-anywhere">
            {checklistName || siteNames.length > 0 || rule.frequency
              ? <strong className="font-semibold">{summaryText(details, { checklist: checklistName, sites: siteNames }, begins.from, today)}</strong>
              : 'Fill in the form and it stands here in words.'}
          </p>
          <div aria-live="polite" className="flex flex-col gap-4 empty:-mb-4">
            {begins.note && <p>{begins.note}</p>}
            {look && look.clashes.length > 0 && (
              <div className="text-warning">
                {clashLines(look.clashes).map((line) => (
                  <p key={line} className="font-semibold wrap-anywhere">
                    {line}
                  </p>
                ))}
              </div>
            )}
            {look && <Kept kept={look.kept} />}
          </div>
          <div>
            <h3 className="font-semibold">Next dates</h3>
            {months?.next.map((day) => (
              <p key={day} className="flex justify-between gap-3">
                <span>{dayText(day, day.slice(0, 4) !== today.slice(0, 4))}</span>
                <span className="text-secondary tabular-nums">{timesText(draft)}</span>
              </p>
            ))}
            <p className="text-small text-secondary">{months?.next.length ? months.total : 'No dates yet.'}</p>
          </div>
          <div>
            <h3 className="font-semibold">Done by</h3>
            <p className="wrap-anywhere">{peopleNames.join(', ') || 'Nobody yet'}</p>
            <p className="text-small wrap-anywhere text-secondary">{settingsText(details)}</p>
          </div>
          <Notice look="problem">
            {left > 0
              ? left === 1
                ? 'One thing to put right on the form.'
                : `${left} things to put right on the form.`
              : saving.note || (unread && 'Read what is new above, then save again.')}
          </Notice>
          <div className="flex flex-wrap gap-3">
            <Button type="submit" aria-disabled={saving.busy}>
              {saving.busy ? 'Saving' : changing ? 'Save changes' : 'Create schedule'}
            </Button>
            <LinkButton look="secondary" to="/schedule/all">
              Cancel
            </LinkButton>
          </div>
          {changing && (
            <div className="flex flex-wrap gap-x-4 border-t border-hairline pt-2">
              <LinkButton look="text" to={`/schedule/new?copy=${id}`}>
                Copy
              </LinkButton>
              <Button look="text" onClick={() => setStopping(true)}>
                Stop this schedule
              </Button>
            </div>
          )}
        </Panel>
      </form>
      {stopping && <Stop view={changing!} today={today} onClose={() => setStopping(false)} />}
    </WebFrame>
  );
}

function Section({ name, children }: { name: string; children: ReactNode }) {
  const id = useId();
  return (
    <Panel aria-labelledby={id} className="flex flex-col gap-4 p-4 *:empty:-mb-4">
      <h2 id={id} className="text-section font-semibold">
        {name}
      </h2>
      {children}
    </Panel>
  );
}

function Wrong({ error }: { error: string | undefined }) {
  return (
    <div aria-live="polite" className="empty:hidden">
      {error && <p className="text-small font-semibold text-fail">{error}</p>}
    </div>
  );
}

function Group({ name, error, children }: { name: string; error: string | undefined; children: ReactNode }) {
  return (
    <div role="group" aria-label={name} data-wrong={error ? true : undefined} className="flex flex-col gap-2">
      <p aria-hidden="true" className="font-medium">
        {name}
        <span className="text-fail"> *</span>
      </p>
      <div className="flex flex-wrap gap-2">{children}</div>
      <Wrong error={error} />
    </div>
  );
}

// What belongs to a setting that is on.
const Extra = ({ children }: { children: ReactNode }) => <div className="flex flex-col gap-2 border-b border-hairline px-4 py-3">{children}</div>;

const Suggestions = ({ id, texts }: { id: string; texts: string[] }) => (
  <datalist id={id}>
    {texts.map((text) => (
      <option key={text} value={text} />
    ))}
  </datalist>
);

function Kept({ kept }: { kept: ScheduleKept[] }) {
  if (kept.length === 0) return null;
  return (
    <div>
      <h3 className="font-semibold">These stay as they are</h3>
      {keptLines(kept).map((line) => (
        <p key={line} className="wrap-anywhere">
          {line}
        </p>
      ))}
    </div>
  );
}

const hasNews = ({ clashes, kept }: ScheduleLook) => clashes.length > 0 || kept.length > 0;

const rest = 400;

// What the server knows about the days in the form: which ones are taken, and which ones stay. Without a signal there
// is nothing, and saving says so.
function useLook(id: string, change: ReturnType<typeof changeOf> | null) {
  const { checklistId = '', siteIds = [], rule, from = '' } = change ?? {};
  const key = JSON.stringify([checklistId, siteIds, rule, from]);
  const [found, setFound] = useState<{ key: string; look: ScheduleLook } | null>(null);
  async function ask(isOver = () => false): Promise<ScheduleLook> {
    const look = await request<ScheduleLook>('POST', `/api/schedules/${id}/look`, change);
    if (!isOver()) setFound({ key, look });
    return look;
  }
  useEffect(() => {
    if (!change) return;
    let over = false;
    const timer = setTimeout(() => {
      ask(() => over).catch((error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
      });
    }, rest);
    return () => {
      over = true;
      clearTimeout(timer);
    };
  }, [key, !change]);
  return { look: found?.key === key ? found.look : null, ask };
}

// Asks from which day on, and says what stays.
function Stop({ view, today, onClose }: { view: ScheduleView; today: string; onClose: () => void }) {
  const navigate = useNavigate();
  const [from, setFrom] = useState(today);
  const [unread, setUnread] = useState(false);
  const saving = useSaving(['from']);
  const { look, ask } = useLook(view.id, from >= today ? changeOf(draftOf(view), from, 1) : null);
  const problem = from >= today ? saving.problems.from : 'Pick today or a later date.';

  function stop(close: () => void) {
    if (from < today) return;
    void saving.run(async () => {
      if (!look && (await ask()).kept.length > 0) return setUnread(true);
      await request<ScheduleView>('PUT', `/api/schedules/${view.id}/stopped`, { from, rev: view.rev + 1 } satisfies ScheduleStop);
      close();
      await navigate('/schedule/all', { state: { note: `${view.title} stops.` } });
    });
  }

  return (
    <Sheet labelledBy="stop" onClose={onClose}>
      {(close) => (
        <>
          <h2 id="stop" className="text-section font-semibold wrap-anywhere">
            {`Stop ${view.title}?`}
          </h2>
          <p>There are no new audits from this day on. A stopped schedule can be copied, but not started again.</p>
          <TextField
            label="First day without audits"
            type="date"
            required
            min={today}
            value={from}
            error={problem}
            onChange={(day) => {
              setFrom(day);
              setUnread(false);
              saving.forget('from');
            }}
          />
          <div aria-live="polite" className="contents">
            {look && <Kept kept={look.kept} />}
          </div>
          <Notice look="problem">{saving.note || (unread && 'Read what is new above, then press Stop schedule again.')}</Notice>
          <Button autoFocus onClick={close}>
            Keep it going
          </Button>
          <Button look="secondary" aria-disabled={saving.busy} onClick={() => stop(close)}>
            Stop schedule
          </Button>
        </>
      )}
    </Sheet>
  );
}

// One that was stopped, or that this person can't change. It says what it is, and can be copied.
function Fixed({ view }: { view: ScheduleView }) {
  const { checklists, sites, people } = useSession();
  const nameOf = (list: { id: string; name: string }[], one: string) => list.find((row) => row.id === one)?.name ?? view.gone[one] ?? '';
  const names = { checklist: nameOf(checklists, view.checklistId), sites: view.siteIds.map((one) => nameOf(sites, one)) };
  return (
    <WebFrame title={view.title} action={<LinkButton to={`/schedule/new?copy=${view.id}`}>Copy</LinkButton>}>
      <Panel aria-label={view.stoppedFrom ? 'What it was' : 'What it is'} className="flex max-w-[620px] flex-col gap-3 p-4 wrap-anywhere">
        {view.stoppedFrom && <p className="font-semibold">{`Stopped: no audits from ${dayText(view.stoppedFrom, true)} on.`}</p>}
        <p>{summaryText(view, names, view.rule.start, view.rule.start)}</p>
        <p>{`Sites: ${names.sites.join(', ')}${view.otherSites > 0 ? `, and ${counted(view.otherSites, 'site')} that you have no access to` : ''}`}</p>
        <p>{`Done by: ${view.peopleIds.map((one) => nameOf(people, one)).join(', ')}`}</p>
        <p className="text-small text-secondary">
          {view.stoppedFrom
            ? 'What was started, finished, skipped or given to somebody before is kept. To go on with it, copy it.'
            : 'Only somebody with access to all of its sites can change it. A copy is for the sites that you have access to.'}
        </p>
      </Panel>
    </WebFrame>
  );
}
