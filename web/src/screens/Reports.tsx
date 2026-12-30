import { useEffect, useRef, useState } from 'react';
import { Link, useNavigate } from 'react-router';
import { ApiError, request } from '../api/client';
import type { ArchiveAudits, ArchivedAudits, AuditChoices, AuditIDs, AuditReport, AuditRow, LeftOut } from '../api/types';
import { may } from '../companies';
import { useConnection } from '../connection';
import { designOf } from '../design';
import { auditAddress, FieldsLine, statusText, useAuditDay } from '../parts/AuditRows';
import { Button } from '../parts/Button';
import { Choice } from '../parts/Choice';
import { DeleteReport } from '../parts/DeleteReport';
import { Downloads, useDownloads } from '../parts/Downloads';
import { EditDetails } from '../parts/EditDetails';
import { EmailReports } from '../parts/EmailReports';
import { ExportReports } from '../parts/ExportReports';
import { Dates, FieldFilters, Filter, Search, useAddress } from '../parts/Filters';
import { Icon } from '../parts/Icon';
import { LeftOutList } from '../parts/LeftOutList';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { Tick, usePicked } from '../parts/Picked';
import { RowMenu, type MenuItem } from '../parts/RowMenu';
import { Said, type Note } from '../parts/Said';
import { StatusText } from '../parts/StatusText';
import { Table, type Column } from '../parts/Table';
import { Unsent } from '../parts/Unsent';
import { WebFrame } from '../parts/WebFrame';
import { pdfAddress } from '../pdf';
import { fitsNarrow, nameOf, narrowOf, queryOf } from '../reports';
import { useSession } from '../session';
import { counted } from '../setup';
import { download } from '../share';
import { isOpen } from '../store/approval';
import { letGo } from '../store/audits';
import { store } from '../store/db';
import { keepReport } from '../useReport';
import { statusNames, useAudits, type Row } from '../useAudits';
import { askedText, countsText, restText, scoreText } from '../wording';

// How many reports go into one file or are emailed at once.
const mostTogether = 200;

const statuses = Object.entries(statusNames).map(([id, name]) => ({ id, name }));
const results = [
  { id: 'failed', name: 'Failed audits only' },
  { id: 'not_failed', name: 'No failed audits' },
];

type Asking = { what: 'export' } | { what: 'email'; ids: string[] } | { what: 'edit' | 'delete'; row: Row };

// Every report that this person may see. The filters are in the address, so that a link, the way back and a reload
// keep them.
export function Reports() {
  const { me, sites, designs } = useSession();
  const choices = useChoices();
  const { offline } = useConnection();
  const navigate = useNavigate();
  const { search, choose } = useAddress();
  const narrow = narrowOf(search);
  const archived = narrow.archived === '1';
  const { ready, rows, more, total, problem: unanswered, reload } = useAudits(narrow, (row) => fitsNarrow(row, narrow, sites, choices.fields, new Date()));
  const query = queryOf(narrow);
  const picked = usePicked(query, rows.flatMap(({ id, sending }) => (sending ? [] : id)), more !== null, async () => (await request<AuditIDs>('GET', `/api/audits/ids?${query}`)).ids);
  const downloads = useDownloads();
  const [asking, setAsking] = useState<Asking | null>(null);
  const [note, setNote] = useState<Note | null>(null);
  const [problem, setProblem] = useState('');
  const [leftOut, setLeftOut] = useState<LeftOut[]>([]);
  const [busy, setBusy] = useState(false);
  // Whoever leaves the page is not waiting for a PDF any more.
  const left = useRef(false);
  useEffect(() => {
    left.current = false;
    return () => {
      left.current = true;
    };
  }, []);
  const day = useAuditDay();

  async function run(work: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setNote(null);
    setProblem('');
    setLeftOut([]);
    try {
      await work();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    }
    setBusy(false);
  }

  // Puts reports in the archive, or brings them back. whole is for the ones that were selected.
  const archive = (ids: string[], archived: boolean, name = '') =>
    run(async () => {
      const { done, leftOut } = await request<ArchivedAudits>('PUT', '/api/audits/archived', { ids, archived } satisfies ArchiveAudits);
      if (archived) await letGo(store(), done);
      picked.set(ids, false);
      setLeftOut(leftOut);
      const what = name && done.length === 1 ? `The report of ${name}` : counted(done.length, 'report');
      if (done.length > 0) {
        setNote({
          text: archived ? `${what} archived. Find ${done.length === 1 ? 'it' : 'them'} under Archived.` : `${what} moved back to Reports.`,
          undo: () => void archive(done, !archived, name),
        });
      }
      await reload();
    });

  const rebuild = (row: Row) =>
    run(async () => {
      const report = await request<AuditReport>('GET', `/api/audits/${row.id}`);
      const design = designOf(designs, report.checklistId);
      if (!design || JSON.stringify(design) === JSON.stringify(report.design)) return setNote({ text: 'This PDF has the newest design already.' });
      await keepReport(await request<AuditReport>('PUT', `/api/audits/${row.id}/rebuilt`));
      setNote({ text: `The PDF of ${row.checklistName}, ${row.siteName}, gets the newest design. Answers, names and score stay.` });
    });

  const getPdfs = (ids: string[]) =>
    run(async () => {
      if (ids.length > 1) {
        if (await downloads.ask({ kind: 'pdfs', ids })) picked.clear();
        return;
      }
      setNote({ text: 'Making the PDF. This takes a few seconds.' });
      const address = await pdfAddress(ids[0]!, () => left.current).finally(() => setNote(null));
      if (address) download(address);
    });

  const manage = may(me, 'set_up');
  const removes = may(me, 'remove_audits');
  const menuOf = (row: Row): MenuItem[] => {
    const name = `${row.checklistName}, ${row.siteName},`;
    const open: MenuItem = { name: 'Open report', icon: 'report', onChoose: () => void navigate(auditAddress(row)) };
    if (archived) {
      return [
        open,
        ...(removes ? [{ name: 'Move back to reports', icon: 'undo' as const, onChoose: () => void archive([row.id], false, name) }] : []),
        ...(me.isOwner ? [{ name: 'Delete for good', icon: 'fail' as const, onChoose: () => setAsking({ what: 'delete', row }) }] : []),
      ];
    }
    if (isOpen(row) || row.sending) return [open];
    return [
      open,
      ...(manage
        ? [
            { name: 'Edit details', icon: 'pen' as const, onChoose: () => setAsking({ what: 'edit', row }) },
            { name: 'Rebuild the PDF', icon: 'design' as const, onChoose: () => void rebuild(row) },
          ]
        : []),
      ...(removes ? [{ name: 'Archive', icon: 'archive' as const, onChoose: () => void archive([row.id], true, name) }] : []),
    ];
  };

  const status = (row: Row) => (row.status === 'waiting' && row.sending !== 'refused' ? askedText(row.askedName) : statusText(row));
  const columns: Column<Row>[] = [
    {
      name: 'Checklist and site',
      width: 30,
      cell: (row) => (
        <Link to={auditAddress(row)} className="block">
          <span className="block font-semibold text-link">{row.checklistName}</span>
          <span className="block text-small text-secondary">{row.siteName}</span>
          <FieldsLine row={row} className="line-clamp-3 whitespace-normal wrap-anywhere" />
        </Link>
      ),
    },
    { name: 'Date', width: 14, cell: day, folded: (row) => `${day(row)}, ${row.auditorName}` },
    { name: 'Auditor', width: 16, cell: (row) => <span className={wraps}>{row.auditorName}</span>, folded: () => null },
    {
      name: 'Score',
      width: 24,
      cell: (row) => (
        <div className="flex items-baseline gap-3">
          <span className={`w-18 shrink-0 tabular-nums ${row.score === null ? '' : 'font-semibold'}`}>{scoreText(row)}</span>
          <span className="min-w-30 text-small whitespace-normal">
            <Counts row={row} />
          </span>
        </div>
      ),
      folded: (row) => (
        <>
          <span className="font-semibold text-ink">{scoreText(row)}</span>, <Counts row={row} />
        </>
      ),
    },
    {
      name: 'Status',
      width: 16,
      cell: (row) => <span className={`text-small ${wraps} ${row.sending === 'refused' ? 'font-semibold text-fail' : ''}`}>{status(row)}</span>,
      folded: (row) => <span className={row.sending === 'refused' ? 'font-semibold text-fail' : 'text-ink'}>{status(row)}</span>,
    },
  ];

  const filtered = Object.entries(narrow).some(([name, value]) => name !== 'archived' && value);
  const chosen = [...picked.ids];
  const tooMany = chosen.length > mostTogether;
  return (
    <WebFrame
      title="Reports"
      action={
        <div className="flex flex-wrap gap-3">
          <Button look="secondary" disabled={!ready || offline} onClick={() => setAsking({ what: 'export' })}>
            <Icon name="download" />
            Export
          </Button>
          {may(me, 'do_audits') && (
            <LinkButton to="/start">
              <Icon name="plus" />
              Start audit
            </LinkButton>
          )}
        </div>
      }
    >
      <Unsent />
      <Downloads downloads={downloads} />
      <div className="flex flex-wrap items-center gap-3">
        <div className="min-w-64 flex-1">
          <Search label="Search checklist, site or person" value={narrow.search} onChange={(search) => choose({ search })} />
        </div>
        <div role="group" aria-label="Which reports" className="flex gap-2">
          {[
            { value: '', name: 'Reports' },
            { value: '1', name: 'Archived' },
          ].map(({ value, name }) => (
            <Choice
              key={name}
              chosen={archived === (value === '1')}
              onChoose={() => {
                picked.clear();
                choose({ archived: value });
              }}
            >
              {name}
            </Choice>
          ))}
        </div>
      </div>
      <div role="group" aria-label="Filters" className="flex flex-wrap items-end gap-2">
        <Dates narrow={narrow} choose={choose} />
        {choices.departments.length > 0 && <Filter label="Department" all="All departments" options={choices.departments} value={narrow.department} onChange={(department) => choose({ department })} />}
        <Filter label="Site" all="All sites" options={choices.sites} value={narrow.site} onChange={(site) => choose({ site })} />
        <Filter label="Checklist" all="All checklists" options={choices.checklists} value={narrow.checklist} onChange={(checklist) => choose({ checklist })} />
        <Filter label="Auditor" all="All auditors" options={choices.auditors} value={narrow.auditor} onChange={(auditor) => choose({ auditor })} />
        <Filter label="Status" all="Any status" options={statuses} value={narrow.status} onChange={(status) => choose({ status })} />
        <Filter label="Result" all="Any result" options={results} value={narrow.result} onChange={(result) => choose({ result })} />
        <FieldFilters fields={choices.fields} value={(id) => narrow[nameOf(id)] ?? ''} onChange={(id, value) => choose({ [nameOf(id)]: value })} />
        {filtered && (
          <Button look="text" onClick={() => choose(Object.fromEntries(Object.keys(narrow).map((name) => [name, name === 'archived' ? narrow.archived : ''])))}>
            Clear filters
          </Button>
        )}
      </div>
      <div className="flex flex-col gap-4">
        <div className={`flex min-h-12 flex-wrap items-center gap-x-3 gap-y-1 ${chosen.length > 0 ? 'sticky top-0 z-10 -my-2 bg-ground py-2' : ''}`}>
          <div className="flex items-center gap-1 pl-2">
            {(total > 0 || chosen.length > 0) && !offline && <Tick label="Select every report of this list" checked={picked.all} some={chosen.length > 0} onChange={picked.setAll} />}
            <p aria-live="polite" className={chosen.length > 0 ? 'font-semibold' : 'text-secondary'}>
              {chosen.length > 0 ? `${counted(chosen.length, 'report')} selected` : ready && counted(total, 'report')}
              {offline && '. Offline, so there may be more'}
            </p>
          </div>
          {chosen.length > 0 && (
            <>
              {!archived && (
                <>
                  <Button look="secondary" disabled={tooMany || offline} onClick={() => void getPdfs(chosen)}>
                    <Icon name="download" />
                    {chosen.length === 1 ? 'Download PDF' : 'Download PDFs'}
                  </Button>
                  <Button look="secondary" disabled={tooMany || offline} onClick={() => (chosen.length === 1 ? void navigate(`/audits/${chosen[0]}/send`) : setAsking({ what: 'email', ids: chosen }))}>
                    <Icon name="mail" />
                    Email again
                  </Button>
                </>
              )}
              {removes && (
                <Button look="secondary" disabled={offline} aria-disabled={busy} onClick={() => void archive(chosen, !archived)}>
                  <Icon name={archived ? 'undo' : 'archive'} />
                  {archived ? 'Move back to reports' : 'Archive'}
                </Button>
              )}
              <Button look="text" onClick={picked.clear}>
                Clear selection
              </Button>
              {tooMany && !archived && <p className="basis-full pl-2 text-small text-secondary">{`Up to ${mostTogether} reports can be downloaded or emailed at once. Select fewer, or use the filters.`}</p>}
            </>
          )}
        </div>
        <Notice look="problem">{problem || picked.problem || unanswered}</Notice>
        <LeftOutList title="Left out:" leftOut={leftOut} />
        <Table
          label="Reports"
          columns={columns}
          rows={rows}
          rowKey={({ id }) => id}
          pick={
            offline
              ? undefined
              : {
                  name: 'Select',
                  cell: ({ id, checklistName, siteName, sending }) =>
                    !sending && <Tick label={`Select ${checklistName}, ${siteName}`} checked={picked.ids.has(id)} onChange={(on) => picked.set([id], on)} />,
                }
          }
          more={offline ? undefined : (row) => <RowMenu label={`More for ${row.checklistName}, ${row.siteName}`} items={menuOf(row)} />}
          empty={!ready ? 'Loading' : filtered ? `${archived ? 'Nothing archived matches' : 'No reports match'}. Clear the search or the filters.` : archived ? 'Nothing is archived.' : 'No reports yet.'}
        />
        {more && (
          <Button look="secondary" className="min-w-50 self-center" onClick={more}>
            Show older
          </Button>
        )}
      </div>
      <Said note={note} onClose={() => setNote(null)} />
      {asking?.what === 'export' && <ExportReports narrow={narrow} onAsk={downloads.ask} onClose={() => setAsking(null)} />}
      {asking?.what === 'email' && <EmailReports reports={asking.ids} onSent={picked.clear} onClose={() => setAsking(null)} />}
      {asking?.what === 'edit' && (
        <EditDetails
          audit={asking.row}
          onSaved={(email) => {
            if (email) return void navigate(`/audits/${asking.row.id}/send`);
            setNote({ text: `The details of ${asking.row.checklistName}, ${asking.row.siteName}, are saved, and the PDF is made again.` });
            void reload();
          }}
          onClose={() => setAsking(null)}
        />
      )}
      {asking?.what === 'delete' && (
        <DeleteReport
          audit={asking.row}
          onDeleted={() => {
            picked.set([asking.row.id], false);
            setNote({ text: `The report of ${asking.row.checklistName}, ${asking.row.siteName}, is deleted.` });
            void reload();
          }}
          onClose={() => setAsking(null)}
        />
      )}
    </WebFrame>
  );
}

const wraps = 'block min-w-24 whitespace-normal wrap-anywhere';

function Counts({ row }: { row: AuditRow }) {
  return (
    <>
      <span className="md:block">{[countsText(row), restText(row)].filter(Boolean).join(', ')}</span>
      {row.result === 'failed' && (
        <span className="block whitespace-nowrap">
          <StatusText status="critical">Critical failure</StatusText>
        </span>
      )}
    </>
  );
}

// What the reports can be narrowed down to. Until the server has said it, what this phone knows of.
function useChoices(): AuditChoices {
  const { departments, sites, checklists, people, extraFields } = useSession();
  const { offline } = useConnection();
  const [choices, setChoices] = useState<AuditChoices | null>(null);
  useEffect(() => {
    request<AuditChoices>('GET', '/api/audits/choices').then(setChoices, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
    });
  }, [offline]);
  return choices ?? { departments, sites, checklists, auditors: people, fields: extraFields.filter(({ inList }) => inList) };
}
