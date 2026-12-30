import { useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router';
import { ApiError, ask, request } from '../api/client';
import type { ChecklistName, ChecklistRow } from '../api/types';
import { downloadFile, fileOf } from '../share';
import { Button } from './Button';
import { NamePanel } from './NameForm';
import { Notice } from './Notice';
import { Panel } from './Panel';
import { SelectField } from './SelectField';

type Props = {
  id: string;
  name: string;
  onRenamed: (name: string) => void;
  // Sends what is not saved yet. False when that did not work, which the page says itself.
  onSave: () => Promise<boolean>;
};

// Above the questions in the builder: goes to another checklist, gives this one another name, and downloads it.
export function ChecklistBar({ id, name, onRenamed, onSave }: Props) {
  const navigate = useNavigate();
  const [list, setList] = useState<ChecklistRow[]>([]);
  const [open, setOpen] = useState<'' | 'rename' | 'download'>('');
  const renameButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    request<ChecklistRow[]>('GET', '/api/setup/checklists').then(
      (all) => setList(all.filter(({ archived }) => !archived)),
      (error: unknown) => {
        // The page works without the others.
        if (!(error instanceof ApiError)) throw error;
      },
    );
  }, []);

  function close() {
    setOpen('');
    renameButton.current?.focus();
  }

  const options = [{ value: id, label: name }, ...list.filter((one) => one.id !== id).map((one) => ({ value: one.id, label: one.name }))];
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <div className="min-w-0 max-w-full">
          <SelectField label="Checklist" labelHidden options={options} value={id} onChange={(other) => void navigate(`/checklists/${other}`)} />
        </div>
        <Button ref={renameButton} look="text" aria-expanded={open === 'rename'} onClick={() => setOpen(open === 'rename' ? '' : 'rename')}>
          Rename
        </Button>
        <Button look="text" aria-expanded={open === 'download'} onClick={() => setOpen(open === 'download' ? '' : 'download')}>
          Download
        </Button>
      </div>
      {open === 'download' && <Downloads id={id} onSave={onSave} />}
      {open === 'rename' && (
        <NamePanel
          title="Rename this checklist"
          name={name}
          submit="Save name"
          onClose={close}
          onSubmit={async (typed) => {
            const saved = await request<ChecklistName>('PUT', `/api/setup/checklists/${id}/name`, { name: typed });
            onRenamed(saved.name);
            close();
          }}
        />
      )}
    </div>
  );
}

function Downloads({ id, onSave }: Pick<Props, 'id' | 'onSave'>) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');

  async function get(type: 'xlsx' | 'csv') {
    if (busy) return;
    setBusy(true);
    setProblem('');
    try {
      if (await onSave()) downloadFile(await fileOf(await ask('GET', `/api/setup/checklists/${id}/file?type=${type}`), `Checklist.${type}`));
      else setProblem('Your last changes are not saved yet, so nothing was downloaded.');
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.detail.fields.file ?? error.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Panel aria-label="Download this checklist" className="flex max-w-[620px] flex-col gap-4 p-4">
      <p>The Excel file has everything but the pictures. A new checklist made from it is the same as this one. The CSV file has the questions with the names of their answers, but not the scores and colours.</p>
      <Notice look="problem">{problem}</Notice>
      <div className="flex flex-wrap gap-3">
        <Button look="secondary" aria-disabled={busy} onClick={() => void get('xlsx')}>
          Excel file
        </Button>
        <Button look="secondary" aria-disabled={busy} onClick={() => void get('csv')}>
          CSV file
        </Button>
      </div>
    </Panel>
  );
}
