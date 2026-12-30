import { useState } from 'react';
import { useNavigate } from 'react-router';
import type { Site } from '../api/types';
import { maxCode, may } from '../companies';
import { dayAt, dayText, useNow } from '../dates';
import { fieldsAt } from '../fields';
import { Button } from '../parts/Button';
import { ChoiceRow } from '../parts/Choice';
import { EmptyState } from '../parts/EmptyState';
import { useExtraFields } from '../parts/ExtraFields';
import { Icon } from '../parts/Icon';
import { Screen } from '../parts/Screen';
import { SearchField } from '../parts/SearchField';
import { SelectField } from '../parts/SelectField';
import { TextField } from '../parts/TextField';
import { matches } from '../search';
import { useSession, useSites } from '../session';
import { addSite, startAudit } from '../store/audits';
import { validDate } from '../validation';
import { numbered } from '../wording';

// How many sites the list shows at once.
const mostSites = 50;

const back = { to: '/', label: 'Back to Today' };

export function StartAudit() {
  if (may(useSession().me, 'do_audits')) return <NewAudit />;
  return (
    <Screen title="Start audit" back={back}>
      <EmptyState title="You cannot do audits">Ask the owner of the company, or somebody who manages people, if you have to do them.</EmptyState>
    </Screen>
  );
}

function NewAudit() {
  const session = useSession();
  const { company, departments, me } = session;
  // Those that are only here for a planned audit are not for another one.
  const checklists = session.checklists.filter(({ elsewhere }) => !elsewhere);
  const sites = useSites().filter(({ elsewhere }) => !elsewhere);
  const people = session.people.filter(({ noAudits }) => !noAudits);
  const navigate = useNavigate();
  const [search, setSearch] = useState('');
  const [checklistId, setChecklistId] = useState('');
  // Empty for the whole company.
  const [departmentId, setDepartmentId] = useState('');
  const [siteSearch, setSiteSearch] = useState('');
  const [siteId, setSiteId] = useState('');
  const canAdd = may(me, 'add_sites');
  const [adding, setAdding] = useState(false);
  const [auditorId, setAuditorId] = useState(me.id);
  // Null until the person changes it: then it is today at the site.
  const [chosenDate, setChosenDate] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const checklist = checklists.find((c) => c.id === checklistId);
  const site = sites.find((s) => s.id === siteId);
  const auditor = people.find((p) => p.id === auditorId);
  const today = dayAt(useNow(), site?.timeZone ?? me.timeZone);
  const date = chosenDate ?? today;
  const dateProblem = !validDate(date) ? 'Choose the date of the audit' : date > today ? 'The date cannot be in the future' : '';
  const shown = checklists.filter((c) => matches(search, c.name));
  const inDepartment = sites.filter((s) => !departmentId || s.departmentId === departmentId);
  const found = inDepartment.filter((s) => matches(siteSearch, s.name, s.code, s.address));
  const extra = useExtraFields(checklist && site ? fieldsAt(session.extraFields, checklistId, site.departmentId) : []);
  const missing = !checklist ? 'Choose a checklist' : !site ? 'Choose a site' : dateProblem || (auditor ? '' : 'Choose the auditor');

  function chooseDepartment(id: string) {
    setDepartmentId(id);
    if (id && site?.departmentId !== id) setSiteId('');
  }

  async function start() {
    if (missing || starting || !extra.check()) return;
    setStarting(true);
    const id = await startAudit(checklist!, site!, auditor!, date, '', extra.filled);
    if (id) await navigate(`/audits/${id}`, { replace: true });
    else setStarting(false);
  }

  return (
    <Screen
      title="Start audit"
      back={back}
      footer={
        <>
          {!missing && <p className="text-small break-words text-secondary">{`${checklist!.name}, ${site!.name}, ${dayText(date, true)}, ${auditor!.name}`}</p>}
          <Button disabled={missing !== ''} onClick={start}>
            {missing || 'Start audit'}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4 px-4 pt-4 pb-3">
        <SelectField
          label="Company or department"
          required
          options={[{ value: '', label: company.name }, ...departments.filter(({ archived }) => !archived).map(({ id, name }) => ({ value: id, label: name }))]}
          value={departmentId}
          onChange={chooseDepartment}
        />
        <Heading>Checklist</Heading>
        <SearchField label="Search checklists" value={search} onChange={setSearch} />
      </div>
      <div role="group" aria-label="Checklist" className="border-y border-hairline bg-surface">
        {shown.map((c) => {
          const count = numbered(c.content).length;
          return (
            <ChoiceRow key={c.id} name={c.name} chosen={c.id === checklistId} onChoose={() => setChecklistId(c.id)}>
              {`${count} ${count === 1 ? 'question' : 'questions'}`}
            </ChoiceRow>
          );
        })}
        {shown.length === 0 && (
          <p className="px-4 py-6 text-secondary">{checklists.length === 0 ? 'There are no checklists yet.' : 'No checklist matches that search.'}</p>
        )}
      </div>
      <div className="flex items-center justify-between gap-3 pt-3 pr-2 pl-4">
        <Heading>Site</Heading>
        {canAdd && (
          <Button look="text" aria-expanded={adding} onClick={() => setAdding(!adding)}>
            <Icon name="plus" />
            Add a site
          </Button>
        )}
      </div>
      {adding && (
        <NewSiteForm
          timeZone={me.timeZone}
          onAdded={({ id, name }) => {
            setSiteId(id);
            setDepartmentId('');
            setSiteSearch(name);
            setAdding(false);
          }}
        />
      )}
      <div className="px-4 pt-1 pb-3">
        <SearchField label="Search sites" value={siteSearch} onChange={setSiteSearch} />
      </div>
      <div role="group" aria-label="Site" className="border-y border-hairline bg-surface">
        {found.slice(0, mostSites).map((s) => (
          <ChoiceRow key={s.id} name={s.name} chosen={s.id === siteId} onChoose={() => setSiteId(s.id)}>
            {[s.code, s.address].filter(Boolean).join(', ')}
          </ChoiceRow>
        ))}
        {found.length === 0 && (
          <p className="px-4 py-6 text-secondary">
            {sites.length === 0 ? `There are no sites ${canAdd ? 'yet. Add the one you are at.' : 'here for you yet.'}` : inDepartment.length === 0 ? 'This department has no sites yet.' : 'No site matches that search.'}
          </p>
        )}
      </div>
      <div aria-live="polite">
        {found.length > mostSites && (
          <p className="px-4 pt-3 text-small text-secondary">{`The first ${mostSites} of ${found.length.toLocaleString('en-GB')} sites. Search to find the others.`}</p>
        )}
      </div>
      <div className="flex flex-col gap-4 p-4">
        <TextField label="Audit date" type="date" required max={today} value={date} error={dateProblem || undefined} onChange={setChosenDate} />
        <SelectField label="Auditor" required options={people.map((p) => ({ value: p.id, label: p.name }))} value={auditorId} onChange={setAuditorId} />
        {extra.fields}
      </div>
    </Screen>
  );
}

function Heading({ children }: { children: string }) {
  return (
    <h2 className="text-section font-semibold">
      {children}
      <span aria-hidden="true" className="text-fail">
        {' *'}
      </span>
    </h2>
  );
}

const fields = [
  { name: 'name', label: 'Site name', maxLength: 200, problem: 'Enter the name of the site' },
  { name: 'code', label: 'Short code', maxLength: maxCode, problem: 'Enter a short code, such as HS' },
  { name: 'address', label: 'Address', maxLength: 500, problem: 'Enter the address' },
] as const;

function NewSiteForm({ timeZone, onAdded }: { timeZone: string; onAdded: (site: Site) => void }) {
  const [site, setSite] = useState({ name: '', code: '', address: '' });
  const [tried, setTried] = useState(false);
  const taken = useSites().some(({ name }) => name.toLowerCase() === site.name.trim().toLowerCase());

  async function save() {
    setTried(true);
    const plain = { name: site.name.trim(), code: site.code.trim(), address: site.address.trim() };
    if (!plain.name || !plain.code || !plain.address || taken) return;
    const added = await addSite(plain, timeZone);
    if (added) onAdded(added);
  }

  return (
    <form
      noValidate
      aria-label="Add a site"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      className="mx-4 mb-3 flex flex-col gap-3 rounded-panel border border-hairline bg-surface p-4"
    >
      {fields.map(({ name, label, maxLength, problem }) => (
        <TextField
          key={name}
          label={label}
          required
          maxLength={maxLength}
          value={site[name]}
          error={!tried ? undefined : !site[name].trim() ? problem : name === 'name' && taken ? 'Another site has this name.' : undefined}
          onChange={(value) => setSite({ ...site, [name]: value })}
        />
      ))}
      <Button type="submit" look="secondary">
        Save site
      </Button>
    </form>
  );
}
