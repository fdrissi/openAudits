import { useEffect, useRef, useState } from 'react';
import { ApiError, ask, read } from '../api/client';
import type { FilePreview, FileRow, NewChecklist } from '../api/types';
import { questionTypes, readySets } from '../building';
import { counted } from '../setup';
import { download } from '../share';
import { base64, headersOf, take, type Chosen } from '../upload';
import { Button } from './Button';
import { Choice } from './Choice';
import { FileButton } from './FileButton';
import { NameForm } from './NameForm';
import { Notice } from './Notice';
import { SelectField } from './SelectField';
import { Table, type Column } from './Table';

// A file and what the server says it would become. answers is what the person picked for the questions without an
// answer type, and the preview for it may still be on its way.
export type Looked = { file: Chosen; answers: string; preview: FilePreview };

type Props = {
  looked: Looked | null;
  onLooked: (change: (before: Looked | null) => Looked | null) => void;
  // from stands for this file with these answers.
  onUse: (from: string, body: NewChecklist) => Promise<void>;
};

const answerTypes = [...readySets, ...questionTypes.filter(({ value }) => value !== 'buttons')];

const look = async (file: Chosen, answers: string) =>
  read<FilePreview>(await ask('POST', `/api/setup/checklists/file?answers=${answers}`, { bytes: file.bytes, headers: headersOf(file) }));

// Makes a checklist from an Excel, CSV or Word file. The server says first what it would become.
export function FromFile({ looked, onLooked, onUse }: Props) {
  const [name, setName] = useState(looked?.file.name ?? '');
  const [problem, setProblem] = useState('');
  const [note, setNote] = useState('');
  const [reading, setReading] = useState(false);
  const result = useRef<HTMLHeadingElement>(null);
  const sha256 = looked?.file.sha256;
  const shown = useRef(sha256);

  useEffect(() => {
    // Not for a file that was there when the person came back to it.
    if (sha256 && sha256 !== shown.current) result.current!.focus();
    shown.current = sha256;
  }, [sha256]);

  function said(error: unknown) {
    if (!(error instanceof ApiError)) throw error;
    const { file } = error.detail.fields;
    if (file) setProblem(file);
    else setNote(error.message);
  }

  async function choose(chosen: File) {
    if (reading) return;
    setReading(true);
    setName(chosen.name);
    setProblem('');
    setNote('');
    onLooked(() => null);
    try {
      const file = await take(chosen);
      const [{ value: answers }] = readySets as [(typeof readySets)[number]];
      const preview = await look(file, answers);
      onLooked(() => ({ file, answers, preview }));
    } catch (error) {
      said(error);
    } finally {
      setReading(false);
    }
  }

  async function answerWith({ file, answers: before }: Looked, answers: string) {
    // Only when nothing else was picked in the meantime.
    const still = (change: Partial<Looked>) => onLooked((now) => (now?.file === file && now.answers === answers ? { ...now, ...change } : now));
    onLooked((now) => now && { ...now, answers });
    setNote('');
    try {
      still({ preview: await look(file, answers) });
    } catch (error) {
      still({ answers: before });
      said(error);
    }
  }

  return (
    <>
      {!looked && <p>One question on each line works best. You check the questions before the checklist is made, and nothing is published yet.</p>}
      <div className="flex flex-col gap-2">
        <span className="font-medium">Your file</span>
        <FileButton name="Choose the file with the questions" accept=".xlsx,.csv,.docx,text/csv" error={problem} onFile={(file) => void choose(file)}>
          {looked ? 'Choose another file' : 'Choose a file'}
        </FileButton>
        <p className="text-small break-words text-secondary">{name || 'Excel, CSV or Word, up to 5 MB and 1,000 questions.'}</p>
      </div>
      <Notice look={reading ? 'plain' : 'problem'}>{note || (reading && 'Reading the file')}</Notice>
      {!looked && (
        <div className="flex flex-col gap-3 border-t border-hairline pt-4">
          <p className="text-small text-secondary">Any list works. The template also has columns for the answers, for what counts as failed, and for everything else that a question can have.</p>
          <div className="flex flex-wrap gap-3">
            <Button look="secondary" onClick={() => download('/api/setup/checklists/template?type=xlsx')}>
              Excel template
            </Button>
            <Button look="secondary" onClick={() => download('/api/setup/checklists/template?type=csv')}>
              CSV template
            </Button>
          </div>
        </div>
      )}
      {looked && (
        <div className="flex flex-col gap-5 border-t border-hairline pt-4">
          <h3 ref={result} tabIndex={-1} className="text-section font-semibold outline-none">
            What this file becomes
          </h3>
          <Counts preview={looked.preview} />
          <p>Every row of the file is listed below, with what it becomes.</p>
          {looked.preview.ignored.length > 0 && (
            <p className="text-small break-words text-secondary">{`Not used, because the template has no such heading: ${looked.preview.ignored.join(', ')}.`}</p>
          )}
          {looked.preview.plain > 0 && (
            <div className="flex max-w-[588px] flex-col gap-2">
              <SelectField label="Questions without an answer type" options={answerTypes} value={looked.answers} onChange={(answers) => void answerWith(looked, answers)} />
              <p className="text-small text-secondary">
                {looked.preview.plain === looked.preview.questions ? 'For all questions in this file.' : `For ${counted(looked.preview.plain, 'question')}. The file says it for the others.`} You can change each one in
                the builder.
              </p>
            </div>
          )}
          <NameForm
            key={sha256}
            name={looked.preview.newName}
            submit="Make the checklist"
            onSubmit={(typed) => {
              const { file, answers } = looked;
              return onUse(`${file.sha256} ${answers}`, { name: typed, file: { content: base64(file.bytes), sha256: file.sha256, answers } });
            }}
          />
        </div>
      )}
    </>
  );
}

function Counts({ preview: { sections, questions, leftOut, toCheck } }: { preview: FilePreview }) {
  const counts = [
    ['Sections', sections],
    ['Questions', questions],
    ['Left out', leftOut],
    ['To check', toCheck],
  ] as const;
  return (
    <dl className="grid grid-cols-2 gap-3 md:grid-cols-4">
      {counts.map(([name, n]) => (
        <div key={name} className="flex flex-col-reverse border-t border-hairline pt-2">
          <dt className="text-small text-secondary">{name}</dt>
          <dd className="text-title font-semibold tabular-nums">{n.toLocaleString('en-GB')}</dd>
        </div>
      ))}
    </dl>
  );
}

const filters = {
  all: { label: 'All', of: () => true, empty: '' },
  check: { label: 'To check', of: ({ kind, problems }: FileRow) => kind !== 'leftOut' && problems.length > 0, empty: 'There is nothing to check.' },
  left: { label: 'Left out', of: ({ kind }: FileRow) => kind === 'leftOut', empty: 'Nothing was left out.' },
};

const firstRows = 100;

// Every row of the file with what it becomes.
export function FileRows({ preview: { rows, counted: unit } }: { preview: FilePreview }) {
  const [filter, setFilter] = useState<keyof typeof filters>('all');
  const [whole, setWhole] = useState(false);
  const found = rows.filter(filters[filter].of);
  const columns: Column<FileRow>[] = [
    {
      name: 'In the file',
      width: 50,
      cell: ({ number, kind, text, place }) => (
        <>
          <span className={`block ${kind === 'section' || kind === 'group' ? 'font-semibold' : 'font-medium'}`}>{text || 'No text'}</span>
          <span className="block text-small text-secondary">{[`${unit === 'row' ? 'Row' : 'Line'} ${number.toLocaleString('en-GB')}`, place].filter(Boolean).join(', ')}</span>
        </>
      ),
    },
    { name: 'Becomes', width: 22, cell: (row) => <span className="wrap-anywhere whitespace-normal">{becomes(row)}</span>, folded: becomes },
    { name: 'Notes', width: 28, cell: ({ problems }) => <Problems problems={problems} />, folded: ({ problems }) => problems.length > 0 && <Problems problems={problems} /> },
  ];
  return (
    <section aria-label="Rows of the file" className="flex flex-col gap-3">
      <div role="group" aria-label="Which rows" className="flex flex-wrap gap-2">
        {(Object.keys(filters) as (keyof typeof filters)[]).map((one) => (
          <Choice
            key={one}
            chosen={filter === one}
            onChoose={() => {
              setFilter(one);
              setWhole(false);
            }}
          >
            {filters[one].label}
          </Choice>
        ))}
      </div>
      <Table label="Rows of the file" columns={columns} rows={whole ? found : found.slice(0, firstRows)} rowKey={(row) => `${row.kind === 'answers' ? 'answers' : ''} ${row.number}`} empty={filters[filter].empty} />
      {!whole && found.length > firstRows && (
        <Button look="secondary" className="self-start" onClick={() => setWhole(true)}>
          {`Show all ${counted(found.length, 'row')}`}
        </Button>
      )}
    </section>
  );
}

const typeNames = new Map(questionTypes.map(({ value, label }) => [value, label]));
const someAnswers = 6;

// Such as "Pass, Fail, N/A" and "List: Red, Blue".
function becomes({ kind, type, answers = [] }: FileRow): string {
  switch (kind) {
    case 'section':
      return 'Section';
    case 'group':
      return 'Group';
    case 'answers':
      return 'Row of the Answers sheet';
    case 'leftOut':
      return 'Left out';
  }
  const more = answers.length - someAnswers;
  const names = answers.slice(0, someAnswers).join(', ') + (more > 0 ? ` and ${more} more` : '');
  if (type === 'buttons') return names;
  return [typeNames.get(type!), names].filter(Boolean).join(': ');
}

function Problems({ problems }: Pick<FileRow, 'problems'>) {
  return (
    <ul className="wrap-anywhere whitespace-normal">
      {problems.map(({ column, reason }) => (
        <li key={column + reason}>
          {column && <span className="font-medium">{column}: </span>}
          {reason}
        </li>
      ))}
    </ul>
  );
}
