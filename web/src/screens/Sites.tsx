import { useRef, useState } from 'react';
import { request } from '../api/client';
import type { Archive as ArchiveBody, SetUp, SiteDetails, SiteList, SiteRow } from '../api/types';
import { maxCode, may } from '../companies';
import { dayText } from '../dates';
import { Button } from '../parts/Button';
import { ImportSites } from '../parts/ImportSites';
import { SearchField } from '../parts/SearchField';
import { SelectField } from '../parts/SelectField';
import { AddButton, Archive, Editor, Fold, RowButton, SetUpPage, useOpened, useSaving, useSetUp, type Opened, type Opener } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { TagPicker } from '../parts/TagPicker';
import { TextField } from '../parts/TextField';
import { NeedsAccess } from '../parts/WebFrame';
import { ZonePicker } from '../parts/ZonePicker';
import { emailsIn } from '../send';
import { useSession } from '../session';
import { choices, counted, siteDetails, siteDraft, siteProblems, type SiteDraft } from '../setup';
import { zoneText } from '../timeZones';
import { useRows } from '../useRows';
import { scoreText } from '../wording';

export function Sites() {
  const adds = may(useSession().me, 'do_audits', 'add_sites');
  return (
    <NeedsAccess title="Sites" needs={['set_up']} also={adds ? 'You can still add one while you start an audit.' : ''}>
      <List />
    </NeedsAccess>
  );
}

type Filter = { search: string; tag: string; archived: boolean };

function List() {
  const { setUp, problem, setSetUp } = useSetUp();
  const [filter, setFilter] = useState<Filter>({ search: '', tag: '', archived: false });
  const { rows, total, current, problem: listProblem, reload, replace, more } = useRows('/api/setup/sites', { ...filter, archived: String(filter.archived) }, ({ sites }: SiteList) => sites);
  const [importing, setImporting] = useState(false);
  const importButton = useRef<HTMLButtonElement>(null);
  const opener = useOpened<SiteRow>();
  const { opened, note, open } = opener;
  const { me } = useSession();
  const canAdd = may(me, 'add_sites') || !!setUp?.departments.some(({ yours, archived }) => yours && !archived);

  const tags = (setUp?.tagCategories ?? []).filter(({ active, shownOn }) => active && shownOn === 'sites').flatMap((category) => category.tags);
  const tagNames = new Map(setUp?.tagCategories.flatMap((category) => category.tags).map(({ id, name }) => [id, name]));

  const tagsText = ({ tagIds }: SiteRow) => tagIds.map((id) => tagNames.get(id)).join(', ');

  const columns: Column<SiteRow>[] = [
    {
      name: 'Site',
      width: 40,
      cell: (row) => <RowButton id={row.id} name={row.name} detail={[row.code, row.address].filter(Boolean).join(', ')} open={row.id === opened?.id} onOpen={() => open(row)} />,
    },
    { name: 'Tags', width: 22, cell: (row) => <span className="line-clamp-2 min-w-24 whitespace-normal">{tagsText(row) || 'None'}</span>, folded: tagsText },
    {
      name: 'Usual auditor',
      width: 20,
      cell: ({ usualAuditor }) => usualAuditor || 'Nobody yet',
      folded: ({ usualAuditor }) => usualAuditor && `Usual auditor: ${usualAuditor}`,
    },
    {
      name: 'Last score',
      width: 18,
      cell: (row) =>
        row.lastDate ? (
          <>
            <span className="block tabular-nums">{scoreText({ score: row.lastScore })}</span>
            <span className="block min-w-27 text-small whitespace-normal text-secondary md:whitespace-nowrap">{dayText(row.lastDate, true)}</span>
          </>
        ) : (
          'None'
        ),
    },
  ];

  const empty = !current ? 'Loading' : filter.search || filter.tag ? 'No sites match.' : filter.archived ? 'Nothing is archived.' : 'No sites yet.';

  function stopImport() {
    setImporting(false);
    importButton.current?.focus();
  }

  async function imported(text: string) {
    stopImport();
    opener.close(text);
    reload();
    // An import can make departments and tags.
    await request<SetUp>('GET', '/api/setup').then(setSetUp, () => {});
  }

  return (
    <SetUpPage
      title="Sites"
      problem={problem || (rows ? '' : listProblem)}
      ready={setUp !== null && rows !== null}
      note={note}
      action={
        canAdd && (
          <>
            <Button ref={importButton} look="secondary" aria-expanded={importing} disabled={opened !== null} onClick={() => setImporting(!importing)}>
              Import
            </Button>
            <AddButton
              onClick={() => {
                setImporting(false);
                open(null);
              }}
            >
              Add site
            </AddButton>
          </>
        )
      }
      filters={
        !importing && (
          <>
            <div className="min-w-0 flex-[1_1_260px]">
              <SearchField label="Search name, code or address" value={filter.search} onChange={(search) => setFilter({ ...filter, search })} />
            </div>
            <div className="w-full md:w-50">
              <SelectField
                label="Tag"
                labelHidden
                options={[{ value: '', label: 'All tags' }, ...choices(tags, filter.tag)]}
                value={filter.tag}
                onChange={(tag) => setFilter({ ...filter, tag })}
              />
            </div>
            <ShowField what="sites" archived={filter.archived} onChange={(archived) => setFilter({ ...filter, archived })} />
          </>
        )
      }
      panel={
        setUp &&
        opened && (
          <SiteEditor
            key={opened.id}
            opened={opened}
            opener={opener}
            setUp={setUp}
            onSaved={(site) => (opened.row?.archived === site.archived ? replace(site) : reload())}
          />
        )
      }
    >
      {importing ? (
        <ImportSites
          onDone={(text) => void imported(text)}
          // Also after a cancel: an import whose answer was lost added its sites.
          onClose={() => void imported('')}
        />
      ) : (
        <>
          {rows && (
            <p aria-live="polite" className="text-small text-secondary">
              {listProblem || (current ? counted(total, 'site') : 'Loading')}
            </p>
          )}
          <Table label="Sites" columns={columns} rows={rows ?? []} rowKey={(row) => row.id} open={opened?.id} empty={empty} />
          {more && current && (
            <Button look="secondary" className="min-w-50 self-center" onClick={more}>
              Show more
            </Button>
          )}
        </>
      )}
    </SetUpPage>
  );
}

const shown = ['name', 'departmentId', 'code', 'postcode', 'address', 'timeZone', 'latitude', 'longitude', 'to', 'cc', 'bcc', 'tagIds', 'usualFixerId'];

type Props = { opened: Opened<SiteRow>; opener: Opener<SiteRow>; setUp: SetUp; onSaved: (site: SiteRow) => void };

function SiteEditor({ opened: { id, row }, opener, setUp, onSaved }: Props) {
  const { me } = useSession();
  const [before] = useState(() => siteDraft(row));
  const [draft, setDraft] = useState(before);
  const saving = useSaving(shown);
  const { problems, busy } = saving;
  const changed = JSON.stringify(draft) !== JSON.stringify(before);
  const fixers = setUp.fixers.map((fixer) => ({ id: fixer.id, name: fixer.shownName, archived: fixer.archived }));

  function change(part: Partial<SiteDraft>) {
    setDraft({ ...draft, ...part });
    saving.forget(...Object.keys(part));
  }

  function save() {
    const found = siteProblems(draft);
    if (Object.keys(found).length > 0) return saving.refuse('', found);
    void saving.run(async () => {
      const site = await request<SiteRow>('PUT', `/api/setup/sites/${id}`, siteDetails(draft) satisfies SiteDetails);
      onSaved(site);
      opener.close(`${site.name} saved.`);
    });
  }

  const archive = (archived: boolean) =>
    saving.run(async () => {
      onSaved(await request<SiteRow>('PUT', `/api/setup/sites/${id}/archived`, { archived } satisfies ArchiveBody));
      opener.close(`${draft.name} ${archived ? 'archived' : 'is back'}.`);
    });

  return (
    <Editor
      title={row?.name ?? 'New site'}
      saving={saving}
      changed={changed}
      unsaved={opener.unsaved}
      hold={opener.hold}
      onSave={save}
      onCancel={() => opener.close()}
      foot={
        row && (
          <Archive what="site" name={row.name} archived={row.archived} busy={busy} onArchive={(archived) => void archive(archived)}>
            It is no longer offered for a new audit. Audits that were started there can still be finished, and their reports stay. You can bring it back.
          </Archive>
        )
      }
    >
      <TextField label="Name" required autoComplete="off" value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
      <SelectField
        label="Department"
        options={[
          // Somebody with access to some departments only can't have a site without one.
          { value: '', label: may(me, 'add_sites') || row?.departmentId === '' ? 'No department' : 'Pick a department' },
          ...choices(setUp.departments.filter(({ id, yours }) => yours || id === before.departmentId), draft.departmentId),
        ]}
        value={draft.departmentId}
        error={problems.departmentId}
        onChange={(departmentId) => change({ departmentId })}
      />
      <div className="grid grid-cols-[minmax(0,1fr)_6.5rem] items-start gap-3 max-[18rem]:grid-cols-1">
        <TextField label="Code" autoComplete="off" maxLength={maxCode} value={draft.code} error={problems.code} onChange={(code) => change({ code })} />
        <TextField label="Postcode" autoComplete="off" value={draft.postcode} error={problems.postcode} onChange={(postcode) => change({ postcode })} />
      </div>
      <TextField label="Address" autoComplete="off" value={draft.address} error={problems.address} onChange={(address) => change({ address })} />
      <Fold name="Time zone" summary={zoneText(draft.timeZone)} problem={!!problems.timeZone}>
        <ZonePicker chosen={draft.timeZone} problem={problems.timeZone} onChoose={(timeZone) => change({ timeZone })} />
      </Fold>
      <Fold
        name="Map position"
        summary={draft.latitude && draft.longitude ? `${draft.latitude}, ${draft.longitude}` : 'Not set'}
        problem={!!(problems.latitude || problems.longitude)}
      >
        <Position draft={draft} problems={problems} onChange={change} />
      </Fold>
      <Fold name="Report emails" summary={emailsText(draft)} problem={!!(problems.to || problems.cc || problems.bcc)}>
        <p className="-mt-2 text-small text-secondary">These people get every report of this site by email. Put a comma between addresses.</p>
        {(['to', 'cc', 'bcc'] as const).map((field) => (
          <TextField
            key={field}
            label={{ to: 'To', cc: 'Cc', bcc: 'Bcc' }[field]}
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
            value={draft[field]}
            error={problems[field]}
            onChange={(value) => change({ [field]: value })}
          />
        ))}
      </Fold>
      <Fold
        name="Tags and fixer"
        summary={[draft.tagIds.length > 0 ? counted(draft.tagIds.length, 'tag') : 'No tags', fixers.find((f) => f.id === draft.usualFixerId)?.name ?? 'no usual fixer'].join(', ')}
        problem={!!(problems.tagIds || problems.usualFixerId)}
      >
        <TagPicker categories={setUp.tagCategories} use="sites" chosen={draft.tagIds} onChange={(tagIds) => change({ tagIds })} />
        <SelectField
          label="Usual fixer"
          options={[{ value: '', label: 'Nobody yet' }, ...choices(fixers, draft.usualFixerId)]}
          value={draft.usualFixerId}
          error={problems.usualFixerId}
          onChange={(usualFixerId) => change({ usualFixerId })}
        />
      </Fold>
    </Editor>
  );
}

function emailsText({ to, cc, bcc }: SiteDraft): string {
  const count = emailsIn([to, cc, bcc].join(' ')).length;
  return count === 0 ? 'Nobody' : counted(count, 'address', 'addresses');
}

type PositionProps = { draft: SiteDraft; problems: Partial<Record<string, string>>; onChange: (part: Partial<SiteDraft>) => void };

function Position({ draft, problems, onChange }: PositionProps) {
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);

  // Only when the person asks for it. The browser asks them too, and no address goes anywhere.
  function find() {
    if (busy) return;
    if (!navigator.geolocation) return setNote('This browser does not know where you are. Type the coordinates.');
    setBusy(true);
    setNote('Looking for where you are');
    navigator.geolocation.getCurrentPosition(
      ({ coords }) => {
        onChange({ latitude: coords.latitude.toFixed(6), longitude: coords.longitude.toFixed(6) });
        setNote('This is where you are now. Check that it is the site.');
        setBusy(false);
      },
      (error) => {
        setNote(
          error.code === error.PERMISSION_DENIED
            ? 'This browser may not use your position. Allow it in the settings of the browser, or type the coordinates.'
            : 'Your position was not found. Try again, or type the coordinates.',
        );
        setBusy(false);
      },
      { enableHighAccuracy: true, timeout: 20_000 },
    );
  }

  return (
    <>
      <div className="grid grid-cols-2 items-start gap-3">
        <TextField label="Latitude" inputMode="text" autoComplete="off" value={draft.latitude} error={problems.latitude} onChange={(latitude) => onChange({ latitude })} />
        <TextField label="Longitude" inputMode="text" autoComplete="off" value={draft.longitude} error={problems.longitude} onChange={(longitude) => onChange({ longitude })} />
      </div>
      <Button look="secondary" className="self-start" aria-disabled={busy} onClick={find}>
        Get coordinates
      </Button>
      <p aria-live="polite" className="-mt-2 text-small text-secondary">
        {note || 'This takes the place where you are now, so use it when you are at the site.'}
      </p>
    </>
  );
}
