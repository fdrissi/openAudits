import { useEffect, useRef, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { AuditChoices, PhotoIDs, PhotoList } from '../api/types';
import { useConnection } from '../connection';
import { Button } from '../parts/Button';
import { Downloads, useDownloads } from '../parts/Downloads';
import { EmptyState } from '../parts/EmptyState';
import { Dates, FieldFilters, Filter, useAddress } from '../parts/Filters';
import { Icon } from '../parts/Icon';
import { Notice } from '../parts/Notice';
import { PhotoGrid, type GridHandle } from '../parts/PhotoGrid';
import { getPhoto, PhotoViewer } from '../parts/PhotoViewer';
import { Tick, usePicked } from '../parts/Picked';
import { Said, type Note } from '../parts/Said';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { shownIn } from '../photos';
import { nameOf, narrowOf, queryOf, type Narrow } from '../reports';
import { limitedText } from '../results';
import { counted } from '../setup';
import { useFigures } from '../useFigures';
import { useRows } from '../useRows';

// How many go into one file.
const mostTogether = 200;

export function Photos() {
  return (
    <NeedsAccess title="Photos" needs={['see_results']}>
      <OfReports />
    </NeedsAccess>
  );
}

// The photos of the reports, by site and day. The filters are in the address, as in the list of reports.
function OfReports() {
  const { offline } = useConnection();
  const { search, at, choose } = useAddress();
  const { figures: choices } = useFigures<AuditChoices>('/api/photos/choices');
  // Only what this page has a filter for.
  const narrow: Narrow = { ...narrowOf(search), search: '', status: '', result: '', archived: '' };
  const failed = at('failed') === '1';
  const query = queryOf({ ...narrow, failed: failed ? '1' : '' });
  const { rows, total, last, current, problem: unanswered, reload, more } = useRows('/api/photos', { search: '', ...Object.fromEntries(new URLSearchParams(query)) }, (list: PhotoList) => shownIn(list));
  const photos = rows ?? [];
  const picked = usePicked(query, photos.map(({ id }) => id), more !== null, async () => (await request<PhotoIDs>('GET', `/api/photos/ids?${query}`)).ids);
  const downloads = useDownloads();
  const grid = useRef<GridHandle>(null);
  const [opened, setOpened] = useState('');
  const [note, setNote] = useState<Note | null>(null);
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!offline && unanswered) reload();
  }, [offline]);

  // Nothing more comes after an answer without any, also when photos went out of the list meanwhile.
  const loadMore = () => {
    if (!unanswered && last && last.photos.length > 0) more?.();
  };
  const place = photos.findIndex(({ id }) => id === opened);
  useEffect(() => {
    if (place >= 0 && place > photos.length - 5) loadMore();
  });

  const chosen = [...picked.ids];
  const tooMany = chosen.length > mostTogether;
  async function get() {
    if (busy) return;
    setBusy(true);
    setProblem('');
    try {
      if (chosen.length === 1) {
        setNote({ text: 'Getting the photo.' });
        await getPhoto(chosen[0]!);
        setNote(null);
      } else if (await downloads.ask({ kind: 'photos', ids: chosen })) {
        picked.clear();
        setNote({ text: `A file with ${counted(chosen.length, 'photo')} is being made. It is at the top of this page.` });
      }
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setNote(null);
      setProblem(error.message);
    }
    setBusy(false);
  }

  const filtered = query !== '';
  // The ones of the filter before stay only while the next ones are on their way.
  const shown = current || !unanswered;
  return (
    <WebFrame title="Photos">
      <Downloads downloads={downloads} />
      <div role="group" aria-label="Filters" className="flex min-h-12 flex-wrap items-end gap-2">
        {choices && (
          <>
            <Dates narrow={narrow} choose={choose} />
            {choices.departments.length > 0 && <Filter label="Department" all="All departments" options={choices.departments} value={narrow.department} onChange={(department) => choose({ department })} />}
            <Filter label="Site" all="All sites" options={choices.sites} value={narrow.site} onChange={(site) => choose({ site })} />
            <Filter label="Checklist" all="All checklists" options={choices.checklists} value={narrow.checklist} onChange={(checklist) => choose({ checklist })} />
            <Filter label="Auditor" all="All auditors" options={choices.auditors} value={narrow.auditor} onChange={(auditor) => choose({ auditor })} />
            <FieldFilters fields={choices.fields} value={(id) => narrow[nameOf(id)] ?? ''} onChange={(id, value) => choose({ [nameOf(id)]: value })} />
          </>
        )}
        <label className="flex min-h-12 cursor-pointer items-center gap-2 px-2 font-semibold">
          <input type="checkbox" checked={failed} onChange={(e) => choose({ failed: e.target.checked ? '1' : '' })} className="size-6 accent-edge" />
          Failed only
        </label>
        {filtered && (
          <Button look="text" onClick={() => choose({ ...Object.fromEntries(Object.keys(narrow).map((name) => [name, ''])), failed: '' })}>
            Clear filters
          </Button>
        )}
      </div>
      {rows === null ? (
        unanswered && (
          <EmptyState title="The photos did not load" action={<Button onClick={reload}>Try again</Button>}>
            {unanswered}
          </EmptyState>
        )
      ) : (
        <div className="flex flex-col gap-4">
          <div className={`flex min-h-12 flex-wrap items-center gap-x-3 gap-y-1 ${chosen.length > 0 ? 'sticky top-0 z-10 -my-2 bg-ground py-2' : ''}`}>
            <div className="flex items-center gap-1">
              {shown && total > 0 && total <= mostTogether && !offline && <Tick label="Select every photo of this list" checked={picked.all} some={chosen.length > 0} onChange={picked.setAll} />}
              <p aria-live="polite" className={chosen.length > 0 ? 'font-semibold' : 'text-secondary'}>
                {chosen.length > 0 ? `${counted(chosen.length, 'photo')} selected` : shown && counted(total, 'photo')}
              </p>
            </div>
            {chosen.length > 0 && (
              <>
                <Button look="secondary" disabled={tooMany || offline} aria-disabled={busy} onClick={() => void get()}>
                  <Icon name="download" />
                  Download
                </Button>
                <Button look="text" onClick={picked.clear}>
                  Clear selection
                </Button>
                {tooMany && <p className="basis-full text-small text-secondary">{`Up to ${mostTogether} photos can be downloaded at once. Select fewer.`}</p>}
              </>
            )}
            {last?.limited && <p className="basis-full text-small text-secondary">{limitedText}</p>}
          </div>
          <Notice look="problem">{problem || picked.problem}</Notice>
          {shown && photos.length === 0 && (
            <p role="status" className="rounded-panel border border-hairline bg-surface p-4 text-secondary">
              {!current ? 'Loading' : filtered ? 'No photos match. Clear the filters.' : 'No photos yet. They come from the reports of finished audits.'}
            </p>
          )}
          {shown && <PhotoGrid ref={grid} photos={photos} picked={picked.ids} picks={!offline} onPick={(id, on) => picked.set([id], on)} onOpen={setOpened} onNearEnd={loadMore} />}
          {unanswered && (
            <div className="flex flex-wrap items-center gap-3">
              <p role="alert" className="text-secondary">{`${current ? 'The other photos' : 'These photos'} did not load. ${unanswered}`}</p>
              <Button look="secondary" onClick={current && more ? more : reload}>
                Try again
              </Button>
            </div>
          )}
        </div>
      )}
      <Said note={note} onClose={() => setNote(null)} />
      {opened && (
        <PhotoViewer
          photos={photos}
          id={opened}
          total={total}
          onMove={setOpened}
          onClose={() => {
            setOpened('');
            grid.current?.show(opened);
          }}
        />
      )}
    </WebFrame>
  );
}
