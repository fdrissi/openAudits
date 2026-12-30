import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import { ApiError, ask, read, request } from '../api/client';
import type { SaveStorage, StartMove, Storage, StorageMove, StoragePlace, Storages } from '../api/types';
import { newId } from '../ids';
import { cleanStorage, endpointFor, presets, providerName, refusalNote, storageProblems, type Preset, type StorageProblems } from '../storage';
import { sizeText } from '../wording';
import { Button } from './Button';
import { CheckRow } from './CheckRow';
import { Notice } from './Notice';
import { Panel } from './Panel';
import { SelectField } from './SelectField';
import { Sheet } from './Sheet';
import { StatusText } from './StatusText';
import { TextField } from './TextField';

const path = '/api/connections/storage';

// The server gives a test 25 seconds, and says itself which step took too long.
const longestTest = 40_000;
const testing = 'Testing with a small file. This can take up to 30 seconds.';

type Note = { text: string; problem: boolean };
const noNote: Note = { text: '', problem: false };

const filesText = (count: number) => (count === 1 ? '1 file' : `${count.toLocaleString('en-GB')} files`);
const holdsText = ({ files, bytes }: Storage) => (files > 0 ? `${filesText(files)}, ${sizeText(bytes)}` : 'No files');
const placeText = ({ provider, endpoint, bucket, folder }: Storage) => `${providerName(provider)}, bucket ${bucket}${folder && `, folder ${folder}`}, ${endpoint}`;

const mindOf = (storage: Storage) => presets.find(({ provider }) => provider === storage.provider)?.mind;

// Where the photos and the other files of the audits are kept, for the owner.
export function PhotoStorage({ initial }: { initial: Storages }) {
  const [{ storages, move }, setList] = useState(initial);
  const [form, setForm] = useState<{ id: string; storage: Storage | null } | null>(null);
  const [asking, setAsking] = useState<{ what: 'move' | 'remove'; storage: Storage } | null>(null);
  const [busy, setBusy] = useState('');
  const [note, setNote] = useState(noNote);
  const active = storages.find((storage) => storage.active)!;
  const running = move?.status === 'running';

  useEffect(() => {
    if (!running) return;
    // One after the other, so that an old answer never comes after a newer one.
    let stopped = false;
    let timer = 0;
    const look = async () => {
      const list = await request<Storages>('GET', path).catch(() => null); // the next round asks again
      if (stopped) return;
      if (list) setList(list);
      timer = window.setTimeout(look, 2000);
    };
    timer = window.setTimeout(look, 1000);
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [running, busy]);

  async function settle(id: string, done: string, call: () => Promise<Response>) {
    if (busy) return;
    setBusy(id);
    setNote(noNote);
    try {
      setList(await read<Storages>(await call()));
      setNote({ text: done, problem: false });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setNote({ text: error.message, problem: true });
    } finally {
      setBusy('');
    }
  }

  const use = ({ id, name }: Storage) => settle(id, `New photos go to ${name} from now on.`, () => ask('POST', `${path}/${id}/use`, { time: longestTest }));
  const remove = ({ id, name }: Storage) => settle(id, `${name} and its keys are removed from this app.`, () => ask('DELETE', `${path}/${id}`));
  const start = (fromId: string) => settle('move', '', () => ask('POST', `${path}/move`, { body: { fromId } satisfies StartMove }));
  const stop = () => settle('move', '', () => ask('DELETE', `${path}/move`));

  return (
    <>
      <Panel aria-labelledby="storage" className="p-4">
        <div className="flex flex-col gap-4 *:empty:-mb-4">
          <div className="flex flex-col gap-1">
            <h2 id="storage" className="text-section font-semibold">
              Photo storage
            </h2>
            <p className="text-small text-secondary">Photos, attached files and example pictures are kept here. New ones go to the storage in use, and the others stay where they are until you move them.</p>
          </div>
          <ul aria-label="Storages" className="border-t border-hairline">
            {storages.map((storage) => (
              <li key={storage.id} className="border-b border-hairline pt-3 pb-1">
                <div className="flex flex-wrap items-baseline justify-between gap-x-4">
                  <h3 className="min-w-0 font-semibold break-words">{storage.name}</h3>
                  {storage.active && <StatusText status="pass">In use</StatusText>}
                </div>
                {storage.secret === 'lost' && (
                  <p>
                    <StatusText status="fail">Enter the secret key again</StatusText>
                  </p>
                )}
                <p className="text-small break-words text-secondary">{storage.provider === 'local' ? 'The folder of this app on the server' : placeText(storage)}</p>
                <p className="text-small text-secondary">{holdsText(storage)}</p>
                {mindOf(storage) && <p className="pt-1 text-small text-secondary">{mindOf(storage)}</p>}
                <div className="-ml-2 flex flex-wrap gap-x-2 empty:pb-2">
                  {!storage.active && (
                    <Button look="text" aria-disabled={!!busy} aria-label={`Use ${storage.name}`} onClick={() => void use(storage)}>
                      {busy === storage.id ? 'Testing' : 'Use this one'}
                    </Button>
                  )}
                  {!storage.active && storage.files > 0 && !running && (
                    <Button look="text" aria-disabled={!!busy} aria-label={`Move the files of ${storage.name}`} onClick={() => setAsking({ what: 'move', storage })}>
                      Move its files
                    </Button>
                  )}
                  {storage.provider !== 'local' && (
                    <Button look="text" aria-disabled={!!busy} aria-label={`Edit ${storage.name}`} onClick={() => setForm({ id: storage.id, storage })}>
                      Edit
                    </Button>
                  )}
                  {storage.provider !== 'local' && !storage.active && storage.files === 0 && (
                    <Button look="text" aria-disabled={!!busy} aria-label={`Remove ${storage.name}`} onClick={() => setAsking({ what: 'remove', storage })}>
                      Remove
                    </Button>
                  )}
                </div>
              </li>
            ))}
          </ul>
          <Notice look={note.problem ? 'problem' : 'plain'}>{note.text || (storages.some(({ id }) => id === busy) && testing)}</Notice>
          {move && <Move move={move} storages={storages} busy={!!busy} onStart={() => void start(move.fromId)} onStop={() => void stop()} />}
          <div className="flex flex-col gap-2 text-small text-secondary">
            <p>A bucket costs money at its provider, for the space and for what goes in and out. Moving files leaves the old copies where they are, even when you remove a photo later.</p>
            <p>PDFs, saved emails and the database stay on the server. Only the database knows which photo is which, and APP_SECRET opens the keys, so keep a copy of both.</p>
          </div>
          {!form && (
            <Button look="secondary" className="self-start" onClick={() => setForm({ id: newId(), storage: null })}>
              Add a storage
            </Button>
          )}
        </div>
      </Panel>
      {form && (
        <StorageForm
          key={form.id}
          id={form.id}
          storage={form.storage}
          onClose={() => setForm(null)}
          onSaved={(list, text) => {
            setList(list);
            setNote({ text, problem: false });
            setForm(null);
          }}
        />
      )}
      {asking && (
        <Sheet labelledBy="ask-storage" onClose={() => setAsking(null)}>
          {(close) =>
            asking.what === 'move' ? (
              <>
                <h2 id="ask-storage" className="text-section font-semibold">{`Move the files of ${asking.storage.name}?`}</h2>
                <p>{`${holdsText(asking.storage)}. Each one is copied to ${active.name}, read back and compared, and opened from there after that. The copies in the old place stay.`}</p>
                <p>On a slow line this can take hours. You can go on working, and stop it and carry on later.</p>
                <Button
                  onClick={() => {
                    close();
                    void start(asking.storage.id);
                  }}
                >
                  Move files
                </Button>
                <Button look="secondary" onClick={close}>
                  Not now
                </Button>
              </>
            ) : (
              <>
                <h2 id="ask-storage" className="text-section font-semibold">{`Remove ${asking.storage.name}?`}</h2>
                <p>This app forgets the storage and its keys. The bucket and what is still in it stay at the provider.</p>
                <Button onClick={close}>Keep it</Button>
                <Button
                  look="secondary"
                  onClick={() => {
                    close();
                    void remove(asking.storage);
                  }}
                >
                  Remove storage
                </Button>
              </>
            )
          }
        </Sheet>
      )}
    </>
  );
}

type MoveProps = { move: StorageMove; storages: Storage[]; busy: boolean; onStart: () => void; onStop: () => void };

// How far the last move is or got.
function Move({ move: { fromId, toId, status, reason, moved, total, failed, failures }, storages, busy, onStart, onStop }: MoveProps) {
  const name = (id: string) => storages.find((storage) => storage.id === id)?.name ?? 'a removed storage';
  const from = storages.find(({ id }) => id === fromId);
  // Files only go to the storage in use, so a move to another one cannot carry on.
  const canStart = from && storages.some(({ id, active }) => id === toId && active) && from.files > 0;
  return (
    <section aria-labelledby="move" className="flex flex-col gap-2 border-b border-hairline pb-4">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4">
        <h3 id="move" className="min-w-0 font-semibold break-words">{`From ${name(fromId)} to ${name(toId)}`}</h3>
        {status === 'done' ? (
          <StatusText status={failed > 0 ? 'warning' : 'pass'}>{failed > 0 ? 'Done, with files left' : 'Moved'}</StatusText>
        ) : (
          <StatusText status={status === 'running' ? 'open' : 'warning'}>{status === 'running' ? 'Moving' : 'Stopped'}</StatusText>
        )}
      </div>
      {status !== 'done' && (
        <div aria-hidden="true" className="h-1 overflow-hidden rounded-[2px] bg-hairline">
          <div className="h-full bg-link" style={{ width: `${(100 * (moved + failed)) / Math.max(total, 1)}%` }} />
        </div>
      )}
      <p aria-live="polite" className="text-small text-secondary">{`${moved.toLocaleString('en-GB')} of ${filesText(total)} moved`}</p>
      {reason && <p className="text-small text-fail">{reason}</p>}
      {failed > 0 && (
        <div className="text-small">
          <p>{`${filesText(failed)} could not be moved and ${failed === 1 ? 'stays' : 'stay'} in the old place${failures.length < failed ? `. The first ${failures.length}:` : ':'}`}</p>
          <ul aria-label="Files that were not moved">
            {failures.map((failure) => (
              <li key={failure.fileId} className="border-t border-hairline py-2 break-words first:mt-2">
                {failure.auditId ? (
                  <Link to={`/audits/${failure.auditId}/report`} className="font-semibold text-link underline">
                    {failure.name}
                  </Link>
                ) : (
                  <span className="font-semibold">{failure.name}</span>
                )}
                <span className="block text-secondary">{failure.reason}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      {status === 'running' ? (
        <Button look="secondary" aria-disabled={busy} className="self-start" onClick={onStop}>
          Stop moving
        </Button>
      ) : (
        canStart && (
          <Button look="secondary" aria-disabled={busy} className="self-start" onClick={onStart}>
            {status === 'done' ? 'Try again' : 'Carry on'}
          </Button>
        )
      )}
    </section>
  );
}

const providers = [{ value: '', label: 'Choose a provider' }, ...presets.map(({ provider, name }) => ({ value: provider, label: name }))];

// The values of a provider that are the same for everyone.
const startOf = ({ endpoint, region, pathStyle }: Preset): Pick<StoragePlace, 'endpoint' | 'region' | 'pathStyle'> => ({ endpoint: '', region: endpoint ? '' : region, pathStyle });

type Draft = Omit<SaveStorage, 'provider'> & { provider: SaveStorage['provider'] | '' };

const empty: Draft = { provider: '', name: '', endpoint: '', region: '', bucket: '', folder: '', pathStyle: false, keyId: '', secret: '' };

const draftOf = ({ provider, name, endpoint, region, bucket, folder, pathStyle, keyId }: Storage): Draft => ({ provider, name, endpoint, region, bucket, folder, pathStyle, keyId, secret: '' });

// The fields there are for a storage that exists.
const changeable = ['name', 'keyId', 'secret'];

type FormProps = { id: string; storage: Storage | null; onClose: () => void; onSaved: (list: Storages, note: string) => void };

// A new storage, or another name or key for one that exists. Where the files of one are never changes.
function StorageForm({ id, storage, onClose, onSaved }: FormProps) {
  const [draft, setDraft] = useState(() => (storage ? draftOf(storage) : empty));
  const [problems, setProblems] = useState<StorageProblems>({});
  const [note, setNote] = useState(noNote);
  const [busy, setBusy] = useState<'' | 'testing' | 'saving'>('');
  const preset = presets.find(({ provider }) => provider === draft.provider);
  const secretSaved = storage?.secret === 'saved' && storage.keyId === draft.keyId.trim();

  function change(part: Partial<Draft>) {
    if (busy) return; // what is saved is what was tested
    setDraft({ ...draft, ...part });
    setNote(noNote);
    setProblems(Object.fromEntries(Object.entries(problems).filter(([field]) => !(field in part))));
  }

  function changeProvider(provider: string) {
    const chosen = presets.find((one) => one.provider === provider);
    change({ provider: chosen?.provider ?? '', ...(chosen ? startOf(chosen) : {}) });
  }

  // The endpoint follows the region until it is changed by hand.
  function changeRegion(region: string) {
    const follows = preset?.endpoint && draft.endpoint === endpointFor(preset, draft.region);
    change({ region, ...(follows ? { endpoint: endpointFor(preset, region) } : {}) });
  }

  async function send(what: 'testing' | 'saving') {
    if (busy) return;
    const clean = cleanStorage(draft as SaveStorage);
    const wrong = storageProblems(clean, secretSaved);
    setProblems(wrong);
    if (Object.keys(wrong).length > 0) return setNote({ text: 'Check the fields marked above.', problem: true });
    setBusy(what);
    setNote(noNote);
    try {
      if (what === 'testing') {
        await ask('POST', `${path}/${id}/test`, { body: clean, time: longestTest });
        setNote({ text: 'It works. A small file was written, read back and deleted. Nothing is saved yet.', problem: false });
        return;
      }
      const list = await read<Storages>(await ask('PUT', `${path}/${id}`, { body: clean, time: longestTest }));
      const saved = list.storages.find((one) => one.id === id)!;
      onSaved(list, storage ? `${saved.name} is saved.` : `New photos go to ${saved.name} from now on. The files you have stay where they are until you move them.`);
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblems(error.detail.fields);
      setNote({ text: refusalNote(error.message, error.detail.fields, storage ? changeable : Object.keys(empty)), problem: true });
    } finally {
      setBusy('');
    }
  }

  const text = { autoCapitalize: 'none', autoComplete: 'off', spellCheck: false } as const;
  return (
    <Panel aria-labelledby="storage-form" className="p-4">
      <form
        noValidate
        className="flex flex-col gap-4 *:empty:-mb-4"
        onSubmit={(e) => {
          e.preventDefault();
          void send('saving');
        }}
      >
        <h2 id="storage-form" className="text-section font-semibold break-words">
          {storage ? `Edit ${storage.name}` : 'Add a storage'}
        </h2>
        {storage ? (
          <p className="text-small break-words text-secondary">{`${placeText(storage)}. The place cannot change, because files are kept there. For another bucket, add a storage.`}</p>
        ) : (
          <>
            <div className="flex flex-col gap-2">
              <SelectField label="Provider" required autoFocus options={providers} value={draft.provider} error={problems.provider} onChange={changeProvider} />
              {preset && <p className="text-small break-words text-secondary">{preset.where}</p>}
              {preset?.mind && <p className="text-small text-secondary">{preset.mind}</p>}
            </div>
            <TextField label="Region" required {...text} placeholder={preset?.region} value={draft.region} error={problems.region} onChange={changeRegion} />
            <TextField label="Endpoint" required inputMode="url" {...text} placeholder={preset?.example} value={draft.endpoint} error={problems.endpoint} onChange={(endpoint) => change({ endpoint })} />
            <div className="flex flex-col gap-2">
              <TextField label="Bucket" required {...text} value={draft.bucket} error={problems.bucket} onChange={(bucket) => change({ bucket })} />
              <p className="text-small text-secondary">Make it private and use it for nothing else.</p>
            </div>
            <TextField label="Folder" {...text} value={draft.folder} error={problems.folder} onChange={(folder) => change({ folder })} />
            <div className="-mx-4 border-t border-hairline">
              <CheckRow name="Path style" detail="The bucket is written after the endpoint. The provider you choose sets this." checked={draft.pathStyle} onChange={(pathStyle) => change({ pathStyle })} />
            </div>
          </>
        )}
        <TextField label="Name in this app" autoComplete="off" maxLength={100} value={draft.name} error={problems.name} onChange={(name) => change({ name })} />
        <TextField label="Key ID" required {...text} value={draft.keyId} error={problems.keyId} onChange={(keyId) => change({ keyId })} />
        <div className="flex flex-col gap-2">
          <TextField label="Secret key" required={!secretSaved} type="password" autoComplete="new-password" value={draft.secret} error={problems.secret} onChange={(secret) => change({ secret })} />
          <p className="text-small text-secondary">
            {secretSaved ? 'A secret key is saved. Leave this empty to keep it. It is never shown again.' : 'It is kept encrypted and never shown again.'}
          </p>
        </div>
        <Notice look={note.problem ? 'problem' : 'plain'}>{note.text || (busy && testing)}</Notice>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" aria-disabled={!!busy}>
            {busy === 'saving' ? 'Saving' : storage ? 'Save changes' : 'Save and use'}
          </Button>
          <Button look="secondary" aria-disabled={!!busy} onClick={() => void send('testing')}>
            Test connection
          </Button>
          <Button look="text" aria-disabled={!!busy} onClick={() => !busy && onClose()}>
            Cancel
          </Button>
        </div>
      </form>
    </Panel>
  );
}
