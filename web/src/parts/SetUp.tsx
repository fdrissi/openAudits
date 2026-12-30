import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { ApiError, request } from '../api/client';
import type { SetUp } from '../api/types';
import { newId } from '../ids';
import { refreshSoon } from '../session';
import type { Problems } from '../setup';
import { refusalNote } from '../storage';
import { Button } from './Button';
import { EmptyState } from './EmptyState';
import { Icon } from './Icon';
import { Notice } from './Notice';
import { PageTabs, type Page } from './PageTabs';
import { Sheet } from './Sheet';
import { WebFrame, wholeCompany } from './WebFrame';

// What the pages that set up the company share: a list, and beside it a panel for one of its rows.

const sitePages: Page[] = [
  { to: '/sites', label: 'Sites' },
  { to: '/sites/departments', label: 'Departments', needs: wholeCompany },
  { to: '/sites/fixers', label: 'Fixers' },
  { to: '/sites/tags', label: 'Tags', needs: wholeCompany },
];

export function useSetUp() {
  const [setUp, setSetUp] = useState<SetUp | null>(null);
  const [problem, setProblem] = useState('');
  useEffect(() => {
    request<SetUp>('GET', '/api/setup').then(setSetUp, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    });
  }, []);
  return { setUp, problem, setSetUp };
}

export type Opened<Row> = { id: string; row: Row | null };

// Which row is open in the panel. The id of a new one is made here, so that saving it twice makes one.
export function useOpened<Row extends { id: string }>() {
  const [opened, setOpened] = useState<Opened<Row> | null>(null);
  const [note, setNote] = useState('');
  // Said in the panel when the person picks another row before they saved this one.
  const [hold, setHold] = useState('');
  const unsaved = useRef(false);
  const before = useRef('');

  // Whoever closes the panel goes on where they opened it. For a new one that is the button, also when its row is there
  // already.
  useEffect(() => {
    if (opened) before.current = opened.row ? `open-${opened.id}` : 'add';
    else if (before.current) (document.getElementById(before.current) ?? document.getElementById('add'))?.focus();
  }, [opened]);

  function open(row: Row | null) {
    if (opened && unsaved.current) return setHold('Save or cancel your changes first.');
    setNote('');
    setHold('');
    setOpened({ id: row?.id ?? newId(), row });
  }

  function close(text = '') {
    unsaved.current = false;
    setHold('');
    setNote(text);
    setOpened(null);
  }

  return { opened, note, hold, unsaved, open, close };
}

export type Opener<Row extends { id: string }> = ReturnType<typeof useOpened<Row>>;

// pages are the ones of its group, or else those of Sites. A page that stands alone has none.
type PageProps = { title: string; pages?: Page[]; problem: string; ready: boolean; note: string; action?: ReactNode; filters?: ReactNode; panel?: ReactNode; children: ReactNode };

// On a narrower screen the panel takes the place of the list.
export function SetUpPage({ title, pages = sitePages, problem, ready, note, action, filters, panel, children }: PageProps) {
  return (
    <WebFrame title={title} action={ready && action && <div className="flex flex-wrap gap-3">{action}</div>}>
      {pages.length > 0 && <PageTabs label="Parts of the company" pages={pages} />}
      <Notice>{note}</Notice>
      {problem ? (
        <EmptyState title="This page did not load" action={<Button onClick={() => location.reload()}>Try again</Button>}>
          {problem}
        </EmptyState>
      ) : (
        ready && (
          <div className={`grid items-start gap-6 ${panel ? 'min-[1200px]:grid-cols-[minmax(0,1fr)_400px]' : ''}`}>
            <div className={`min-w-0 flex-col gap-4 ${panel ? 'hidden min-[1200px]:flex' : 'flex'}`}>
              {filters && <div className="flex flex-wrap gap-3">{filters}</div>}
              {children}
            </div>
            {panel}
          </div>
        )
      )}
    </WebFrame>
  );
}

export function AddButton({ children, onClick }: { children: ReactNode; onClick: () => void }) {
  return (
    <Button id="add" onClick={onClick}>
      <Icon name="plus" />
      {children}
    </Button>
  );
}

type RowButtonProps = { id: string; name: string; mark?: ReactNode; detail?: ReactNode; open: boolean; onOpen: () => void };

// The first cell of a row. It opens the row in the panel. mark is a small sign in front of the name.
export function RowButton({ id, name, mark, detail, open, onOpen }: RowButtonProps) {
  return (
    <button type="button" id={`open-${id}`} aria-expanded={open} onClick={onOpen} className="-my-1 block min-h-12 w-full rounded-control text-left">
      <span className="block font-semibold text-link">
        {mark}
        {name}
      </span>
      {detail && <span className="block text-small text-secondary">{detail}</span>}
    </button>
  );
}

// Sends a form, and says what the server refuses. shown are the fields that can be marked.
export function useSaving(shown: readonly string[]) {
  const [problems, setProblems] = useState<Problems>({});
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);
  const [refusals, setRefusals] = useState(0);
  const form = useRef<HTMLFormElement>(null);

  // After a refusal the person goes on in the first field to correct.
  useEffect(() => {
    if (refusals > 0) form.current?.querySelector<HTMLElement>('[aria-invalid=true], [data-wrong] button')?.focus();
  }, [refusals]);

  function refuse(message: string, found: Problems) {
    setProblems(found);
    setNote(refusalNote(message, found, shown));
    setRefusals((n) => n + 1);
  }

  async function run(call: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setNote('');
    try {
      await call();
      refreshSoon();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      refuse(error.message, error.detail.fields);
    } finally {
      setBusy(false);
    }
  }

  // Call it with the fields that change.
  function forget(...fields: string[]) {
    setNote('');
    setProblems(Object.fromEntries(Object.entries(problems).filter(([field]) => !fields.includes(field))));
  }

  // tried is whether something was refused or its answer never came. The row can have changed by then.
  return { form, problems, note, busy, tried: refusals > 0, run, refuse, forget };
}

type EditorProps = {
  title: string;
  saving: ReturnType<typeof useSaving>;
  changed: boolean;
  unsaved: RefObject<boolean>;
  hold: string;
  // What the first button says, and what else can be done with the form.
  save?: string;
  more?: ReactNode;
  onSave: () => void;
  onCancel: () => void;
  // What archives the row or brings it back. It waits until nothing is unsaved.
  foot?: ReactNode;
  children: ReactNode;
};

const panelLook =
  'max-w-[620px] min-w-0 rounded-panel border border-hairline bg-surface min-[1200px]:sticky min-[1200px]:top-4 min-[1200px]:max-h-[calc(100dvh-32px)] min-[1200px]:overflow-y-auto';

export function Editor({ title, saving, changed, unsaved, hold, save = 'Save', more, onSave, onCancel, foot, children }: EditorProps) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current!.focus(), []);
  useEffect(() => {
    unsaved.current = changed;
  }, [changed, unsaved]);
  return (
    <section
      aria-labelledby="editor"
      className={panelLook}
    >
      <form
        ref={saving.form}
        noValidate
        className="flex flex-col gap-4 p-4 *:empty:-mb-4"
        onSubmit={(e) => {
          e.preventDefault();
          onSave();
        }}
      >
        <h2 id="editor" ref={heading} tabIndex={-1} className="text-section font-semibold break-words outline-none">
          {title}
        </h2>
        <p className="-mt-3 text-small text-secondary">Fields marked * are required.</p>
        {children}
        <Notice look="problem">{saving.note || hold}</Notice>
        <div className="flex flex-wrap gap-3">
          <Button type="submit" aria-disabled={saving.busy}>
            {saving.busy ? 'Saving' : save}
          </Button>
          {more}
          <Button look="secondary" onClick={onCancel}>
            Cancel
          </Button>
        </div>
      </form>
      {foot && !changed && <div className="border-t border-hairline p-4">{foot}</div>}
    </section>
  );
}

// The panel of a row that this person cannot change. It says why.
export function ClosedPanel({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => heading.current!.focus(), []);
  return (
    <section aria-labelledby="editor" className={`${panelLook} flex flex-col items-start gap-4 p-4`}>
      <h2 id="editor" ref={heading} tabIndex={-1} className="text-section font-semibold break-words outline-none">
        {title}
      </h2>
      {children}
      <Button look="secondary" onClick={onClose}>
        Close
      </Button>
    </section>
  );
}

type FoldProps = { name: string; summary: string; problem: boolean; children: ReactNode };

// A part of a form that is folded away. It opens by itself when something in it is wrong.
export function Fold({ name, summary, problem, children }: FoldProps) {
  const [open, setOpen] = useState(problem);
  if (problem && !open) setOpen(true);
  return (
    <div role="group" aria-label={name} className="flex flex-col gap-4 border-t border-hairline pt-3">
      <div className="flex items-center justify-between gap-3">
        <span className="min-w-0">
          <span className="block font-medium">{name}</span>
          {!open && <span className="block text-small break-words text-secondary">{summary}</span>}
        </span>
        <Button look="text" className="-mr-2" aria-expanded={open} aria-label={`${open ? 'Hide' : 'Change'} ${name.toLowerCase()}`} onClick={() => setOpen(!open)}>
          {open ? 'Hide' : 'Change'}
        </Button>
      </div>
      {open && children}
    </div>
  );
}

type ArchiveProps = { what: string; name: string; archived: boolean; busy: boolean; children: ReactNode; onArchive: (archived: boolean) => void };

// Archiving asks first, and children says what it does. Bringing back does not.
export function Archive({ what, name, archived, busy, children, onArchive }: ArchiveProps) {
  const [asking, setAsking] = useState(false);
  if (archived) {
    return (
      <div className="flex flex-col items-start gap-3">
        <p className="text-small text-secondary">{`This ${what} is archived.`}</p>
        <Button look="secondary" aria-disabled={busy} onClick={() => onArchive(false)}>
          {`Bring back this ${what}`}
        </Button>
      </div>
    );
  }
  return (
    <>
      <Button look="text" className="-ml-2" aria-disabled={busy} onClick={() => setAsking(true)}>
        {`Archive this ${what}`}
      </Button>
      {asking && (
        <Sheet labelledBy="archive" onClose={() => setAsking(false)}>
          {(close) => (
            <>
              <h2 id="archive" className="text-section font-semibold break-words">
                {`Archive ${name}?`}
              </h2>
              <p>{children}</p>
              <Button autoFocus onClick={close}>
                Keep it
              </Button>
              <Button
                look="secondary"
                onClick={() => {
                  close();
                  onArchive(true);
                }}
              >
                {`Archive ${what}`}
              </Button>
            </>
          )}
        </Sheet>
      )}
    </>
  );
}
