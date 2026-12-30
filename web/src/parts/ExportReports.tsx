import { useEffect, useId, useState, type ReactNode } from 'react';
import { ApiError, request } from '../api/client';
import type { DownloadRequest, ExportSize, ExportWhat } from '../api/types';
import { useConnection } from '../connection';
import { filterOf, queryOf, type Narrow } from '../reports';
import { download } from '../share';
import { counted } from '../setup';
import { Button } from './Button';
import { Choice } from './Choice';
import { Notice } from './Notice';
import { Sheet } from './Sheet';

// A longer one is made by a job.
const atOnce = 5_000;

type Props = {
  narrow: Narrow;
  // Has the server make a file. False when it would not.
  onAsk: (body: DownloadRequest) => Promise<boolean>;
  onClose: () => void;
};

export function ExportReports({ narrow, onAsk, onClose }: Props) {
  const heading = useId();
  const { offline } = useConnection();
  const query = queryOf(narrow);
  const [size, setSize] = useState<ExportSize | null>(null);
  const [problem, setProblem] = useState('');
  const [what, setWhat] = useState<ExportWhat>('summary');
  const [type, setType] = useState<'xlsx' | 'csv'>('xlsx');
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    request<ExportSize>('GET', `/api/audits/export/size?${query}`).then(setSize, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    });
  }, [query]);

  const rows = size ? (what === 'summary' ? size.audits : size.answers) : 0;
  const large = rows > atOnce;
  return (
    <Sheet labelledBy={heading} onClose={onClose}>
      {(close) => {
        async function save() {
          if (busy) return;
          if (!large) download(`/api/audits/export?${queryOf({ ...narrow, what, type })}`);
          else {
            setBusy(true);
            await onAsk({ kind: 'export', filter: filterOf(narrow), what, type });
          }
          close();
        }
        return (
          <>
            <h2 id={heading} tabIndex={-1} className="text-section font-semibold">
              Export reports
            </h2>
            <Group label="What to include">
              <Choice chosen={what === 'summary'} onChoose={() => setWhat('summary')}>
                Summary
              </Choice>
              <Choice chosen={what === 'answers'} onChoose={() => setWhat('answers')}>
                Every answer
              </Choice>
            </Group>
            <Group label="File type">
              <Choice chosen={type === 'xlsx'} onChoose={() => setType('xlsx')}>
                Excel
              </Choice>
              <Choice chosen={type === 'csv'} onChoose={() => setType('csv')}>
                CSV
              </Choice>
            </Group>
            <Notice look="problem">{problem}</Notice>
            <p aria-live="polite" className="min-h-10 text-small text-secondary">
              {offline
                ? 'You are offline. The file comes from the server, so try again when you have a connection.'
                : size &&
                  (size.audits === 0
                    ? 'There are no reports in this list.'
                    : `${what === 'summary' ? `${counted(rows, 'row')}, one for each report of this list.` : `Up to ${counted(rows, 'row')}, one for each question that was asked in the ${counted(size.audits, 'report')} of this list.`} The filters count.${large ? ' A file of this size takes a moment. It is made while you go on, and then waits here for you.' : ''}`)}
            </p>
            {!offline && size && size.audits > 0 && (
              <Button aria-disabled={busy} onClick={() => void save()}>
                {large ? 'Make the file' : `Export ${type === 'xlsx' ? 'Excel' : 'CSV'} file`}
              </Button>
            )}
            <Button look="secondary" onClick={close}>
              {size?.audits === 0 || offline || problem ? 'Close' : 'Cancel'}
            </Button>
          </>
        );
      }}
    </Sheet>
  );
}

function Group({ label, children }: { label: string; children: ReactNode }) {
  const id = useId();
  return (
    <div role="group" aria-labelledby={id} className="flex flex-col gap-2">
      <span id={id} className="font-medium">
        {label}
      </span>
      <div className="grid grid-cols-2 gap-2">{children}</div>
    </div>
  );
}
