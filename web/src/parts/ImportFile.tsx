import { useEffect, useRef, useState, type ReactNode } from 'react';
import { ApiError, ask, read } from '../api/client';
import type { ImportDone, ImportProblem } from '../api/types';
import { refreshSoon } from '../session';
import { download, downloadFile, fileOf } from '../share';
import { headersOf, take, type Chosen } from '../upload';
import { Button } from './Button';
import { FileButton } from './FileButton';
import { Notice } from './Notice';
import { Panel } from './Panel';
import { Table, type Column } from './Table';

type Busy = '' | 'reading' | 'saving' | 'wrong';

type Preview = { plan: string; wrong: number; ignored: string[] };

export type ImportProps = { onDone: (note: string) => void; onClose: () => void };

type Props<P> = ImportProps & {
  // What is on the rows, such as "sites".
  what: string;
  // The address that has the template and the import under it.
  address: string;
  intro: ReactNode;
  // What a file can be, such as "Excel or CSV, up to 5 MB".
  limits: string;
  counts: (preview: P) => [name: string, n: number][];
  // Said after the counts.
  notes: (preview: P) => ReactNode;
  // What saving does, such as "Add 3 sites", or nothing when there is nothing to save.
  saveText: (preview: P) => string;
  doneText: (done: ImportDone) => string;
  rows: (preview: P) => ReactNode;
};

// Brings in an Excel or CSV file. The server says first what it would do, and nothing is saved until the person says so.
export function ImportFile<P extends Preview>({ what, address, intro, limits, counts, notes, saveText, doneText, rows, onDone, onClose }: Props<P>) {
  const [chosen, setChosen] = useState<Chosen | null>(null);
  const [preview, setPreview] = useState<P | null>(null);
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState({ text: '', problem: false });
  const [busy, setBusy] = useState<Busy>('');
  const heading = useRef<HTMLHeadingElement>(null);
  const result = useRef<HTMLHeadingElement>(null);

  useEffect(() => heading.current!.focus(), []);
  useEffect(() => result.current?.focus(), [preview]);

  const send = (path: string, file: Chosen) => ask('POST', `${address}/import${path}`, { bytes: file.bytes, headers: headersOf(file) });

  async function run(now: Busy, call: () => Promise<void>) {
    if (busy) return;
    setBusy(now);
    setNote({ text: '', problem: false });
    try {
      await call();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const { file } = error.detail.fields;
      if (file) setProblem(file);
      else setNote({ text: error.message, problem: true });
    } finally {
      setBusy('');
    }
  }

  const choose = (file: File) =>
    run('reading', async () => {
      setProblem('');
      setPreview(null);
      setChosen(null);
      const next = await take(file);
      setChosen(next);
      setPreview(await read<P>(await send('/check', next)));
    });

  const save = (file: Chosen, { plan }: P) =>
    run('saving', async () => {
      try {
        const done = await read<ImportDone>(await send(`?plan=${encodeURIComponent(plan)}`, file));
        refreshSoon();
        onDone(doneText(done));
      } catch (error) {
        if (!(error instanceof ApiError) || error.status !== 409) throw error;
        // Things are not as they were. The person looks again before anything is saved.
        setPreview(await read<P>(await send('/check', file)));
        setNote({ text: 'Something changed since this file was checked, so nothing was saved this time. This is what it would do now.', problem: true });
      }
    });

  const saveWrong = (file: Chosen) => run('wrong', async () => downloadFile(await fileOf(await send('/wrong', file), `${titled(what)} to correct.csv`)));

  return (
    <div className="flex flex-col gap-4">
      <Panel aria-labelledby="import" className="flex max-w-[760px] flex-col gap-4 p-4">
        <h2 id="import" ref={heading} tabIndex={-1} className="text-section font-semibold outline-none">
          Import {what}
        </h2>
        {intro}
        <div className="flex flex-wrap gap-3">
          <Button look="secondary" onClick={() => download(`${address}/template?type=xlsx`)}>
            Excel template
          </Button>
          <Button look="secondary" onClick={() => download(`${address}/template?type=csv`)}>
            CSV template
          </Button>
        </div>
        <div className="flex flex-col gap-2 border-t border-hairline pt-4">
          <span className="font-medium">Your file</span>
          <FileButton name={`Choose the file with the ${what}`} accept=".xlsx,.csv,text/csv" error={problem} onFile={(file) => void choose(file)}>
            {chosen ? 'Choose another file' : 'Choose a file'}
          </FileButton>
          <p className="text-small break-words text-secondary">{chosen?.name ?? limits}</p>
        </div>
        <Notice look={note.problem ? 'problem' : 'plain'}>{note.text || (busy === 'reading' && 'Reading the file')}</Notice>
        {!preview && (
          <Button look="secondary" className="self-start" onClick={onClose}>
            Close
          </Button>
        )}
      </Panel>
      {chosen && preview && (
        <>
          <Panel aria-labelledby="found" className="flex max-w-[760px] flex-col gap-4 p-4">
            <h2 id="found" ref={result} tabIndex={-1} className="text-section font-semibold outline-none">
              What this file does
            </h2>
            <Counts counts={[...counts(preview), ['To correct', preview.wrong]]} />
            {preview.wrong > 0 && <p>{preview.wrong === 1 ? 'The row to correct is left out. Correct it' : 'The rows to correct are left out. Correct them'} in the file you download, and import that.</p>}
            {!saveText(preview) && preview.wrong === 0 && <p>Everything in this file is there already. There is nothing to save.</p>}
            {notes(preview)}
            {preview.ignored.length > 0 && <p className="text-small text-secondary">{`Not used, because the template has no such heading: ${preview.ignored.join(', ')}.`}</p>}
            <div className="flex flex-wrap gap-3">
              {saveText(preview) && (
                <Button aria-disabled={busy !== ''} onClick={() => void save(chosen, preview)}>
                  {busy === 'saving' ? 'Saving' : saveText(preview)}
                </Button>
              )}
              {preview.wrong > 0 && (
                <Button look="secondary" aria-disabled={busy !== ''} onClick={() => void saveWrong(chosen)}>
                  Download the rows to correct
                </Button>
              )}
              <Button look="secondary" onClick={onClose}>
                Cancel
              </Button>
            </div>
          </Panel>
          {rows(preview)}
        </>
      )}
    </div>
  );
}

const titled = (what: string) => what[0]!.toUpperCase() + what.slice(1);

function Counts({ counts }: { counts: [name: string, n: number][] }) {
  return (
    <dl className={`grid grid-cols-2 gap-3 ${counts.length > 3 ? 'md:grid-cols-4' : 'md:grid-cols-3'}`}>
      {counts.map(([name, n]) => (
        <div key={name} className="flex flex-col-reverse border-t border-hairline pt-2">
          <dt className="text-small text-secondary">{name}</dt>
          <dd className={`text-title font-semibold tabular-nums ${name === 'To correct' && n > 0 ? 'text-fail' : ''}`}>{n.toLocaleString('en-GB')}</dd>
        </div>
      ))}
    </dl>
  );
}

type Row = { row: number; problems: ImportProblem[] };

// A line can end at a hyphen, and half a date is hard to read.
const datesWhole = (text: string) =>
  text.split(/(\d{4}-\d{2}-\d{2})/).map((part, i) => (i % 2 === 0 ? part : <span key={i} className="whitespace-nowrap">{part}</span>));

// What to change in a row that is wrong.
export const problemColumn: Column<Row> = {
  name: 'What to change',
  width: 60,
  cell: ({ problems }) => (
    <ul className="wrap-anywhere whitespace-normal">
      {problems.map(({ column, reason }) => (
        <li key={column + reason}>
          <span className="font-medium">{column}</span>: {datesWhole(reason)}
        </li>
      ))}
    </ul>
  ),
};

// Some rows of the file under a heading. total is all of them, also the ones that did not come along.
export function ImportRows<R extends Row>({ title, columns, rows, total = rows.length }: { title: string; columns: Column<R>[]; rows: R[]; total?: number }) {
  if (total === 0) return null;
  return (
    <section aria-label={title} className="flex flex-col gap-2">
      <h2 className="text-section font-semibold">{title}</h2>
      <Table label={title} columns={columns} rows={rows} rowKey={(row) => String(row.row)} empty="" fits />
      {total > rows.length && <p className="text-small text-secondary">{`The first ${rows.length} of ${total.toLocaleString('en-GB')} rows.`}</p>}
    </section>
  );
}
