import { useEffect, useState } from 'react';
import { ApiError, ask, read, request } from '../api/client';
import type { MailConnection, MailSecurity, Proxy, SaveMailServer, Storages, TestMail, TestMailResult } from '../api/types';
import { Button } from '../parts/Button';
import { EmptyState } from '../parts/EmptyState';
import { Notice } from '../parts/Notice';
import { Panel } from '../parts/Panel';
import { PhotoStorage } from '../parts/PhotoStorage';
import { SelectField } from '../parts/SelectField';
import { Sheet } from '../parts/Sheet';
import { StatusText } from '../parts/StatusText';
import { TextField } from '../parts/TextField';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { validAddress } from '../send';
import { refusalNote } from '../storage';

const securities: { value: MailSecurity; label: string }[] = [
  { value: 'starttls', label: 'STARTTLS, usually port 587' },
  { value: 'tls', label: 'TLS, usually port 465' },
  { value: 'none', label: 'None, only for a server on this computer' },
];

// The port as it is typed.
type Draft = Omit<SaveMailServer, 'port'> & { port: string };
type Problems = Partial<Record<keyof Draft, string>>;

const empty: Draft = { server: '', port: '587', security: 'starttls', userName: '', password: '', fromName: '', fromAddress: '', replyTo: '' };
const draftOf = ({ server }: MailConnection): Draft => (server ? { ...server, port: String(server.port), password: '' } : empty);

// What can be marked in the form.
const shown = Object.keys(empty);

// The server gives a test 30 seconds, and says itself which step took too long.
const longestTest = 40_000;

export function Connections() {
  return (
    <NeedsAccess title="Connections" needs="owner">
      <Both />
    </NeedsAccess>
  );
}

function Both() {
  const [loaded, setLoaded] = useState<{ mail: MailConnection; storages: Storages; proxy: Proxy } | null>(null);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    Promise.all([request<MailConnection>('GET', '/api/connections/mail'), request<Storages>('GET', '/api/connections/storage'), request<Proxy>('GET', '/api/connections/proxy')]).then(
      ([mail, storages, proxy]) => setLoaded({ mail, storages, proxy }),
      (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        setProblem(error.message);
      },
    );
  }, []);

  return (
    <WebFrame title="Connections">
      {problem ? (
        <EmptyState title="The connections did not load" action={<Button onClick={() => location.reload()}>Try again</Button>}>
          {problem}
        </EmptyState>
      ) : (
        loaded && (
          <div className="flex max-w-[620px] flex-col gap-6">
            <Notice>
              {loaded.proxy.seen &&
                'This app is behind another server, a proxy, and sees only its address. Wrong passwords are therefore counted for everybody together: too many by one person stop everybody from signing in for up to 15 minutes.'}
            </Notice>
            <Mail connection={loaded.mail} onSaved={(mail) => setLoaded({ ...loaded, mail })} />
            <PhotoStorage initial={loaded.storages} />
          </div>
        )
      )}
    </WebFrame>
  );
}

function Mail({ connection, onSaved }: { connection: MailConnection; onSaved: (connection: MailConnection) => void }) {
  const [draft, setDraft] = useState(() => draftOf(connection));
  const [problems, setProblems] = useState<Problems>({});
  const [note, setNote] = useState({ text: '', problem: false });
  const [busy, setBusy] = useState<'' | 'saving' | 'removing'>('');
  const [asking, setAsking] = useState(false);
  const { server, password } = connection;
  const changed = JSON.stringify(draft) !== JSON.stringify(draftOf(connection));

  function change(part: Partial<Draft>) {
    setDraft({ ...draft, ...part });
    setNote({ text: '', problem: false });
    setProblems(Object.fromEntries(Object.entries(problems).filter(([field]) => !(field in part))));
  }

  const save = () =>
    settle('saving', 'Saved. Reports that are sent from now on go through this mail server.', () =>
      request<MailConnection>('PUT', '/api/connections/mail', { ...draft, port: Number(draft.port) || 0 } satisfies SaveMailServer),
    );
  const remove = () => settle('removing', 'The mail server and its password are removed.', () => request<MailConnection>('DELETE', '/api/connections/mail'));

  async function settle(what: 'saving' | 'removing', done: string, call: () => Promise<MailConnection>) {
    if (busy) return;
    setBusy(what);
    setNote({ text: '', problem: false });
    try {
      const saved = await call();
      onSaved(saved);
      setDraft(draftOf(saved));
      setProblems({});
      setNote({ text: done, problem: false });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblems(error.detail.fields);
      setNote({ text: refusalNote(error.message, error.detail.fields, shown), problem: true });
    } finally {
      setBusy('');
    }
  }

  return (
    <>
      <Panel aria-labelledby="mail" className="p-4">
        <form
          noValidate
          className="flex flex-col gap-4 *:empty:-mb-4"
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <div className="flex flex-col gap-1">
            <h2 id="mail" className="text-section font-semibold">
              Mail server
            </h2>
            {server ? (
              <p>
                <StatusText status={password === 'lost' ? 'fail' : 'pass'}>{password === 'lost' ? 'Enter the password again' : 'Set up'}</StatusText>
              </p>
            ) : (
              <p>
                <StatusText status="warning">No mail server is set up</StatusText>
              </p>
            )}
            <p className="text-small text-secondary">
              {!server
                ? 'Reports are saved as files on the server, and nobody gets them. Emails go out once a mail server is saved here.'
                : password === 'lost'
                  ? 'The saved password cannot be read any more, so no email can go out.'
                  : `Reports go out through ${server.server}, from ${server.fromAddress}.`}
            </p>
          </div>
          <TextField label="Server" required inputMode="url" autoCapitalize="none" autoComplete="off" spellCheck={false} placeholder="mail.example.com" value={draft.server} error={problems.server} onChange={(server) => change({ server })} />
          <SelectField label="Encryption" required options={securities} value={draft.security} error={problems.security} onChange={(security) => change({ security: security as MailSecurity })} />
          <TextField label="Port" required inputMode="numeric" autoComplete="off" value={draft.port} error={problems.port} onChange={(port) => change({ port })} />
          <TextField label="User name" autoCapitalize="none" autoComplete="off" spellCheck={false} value={draft.userName} error={problems.userName} onChange={(userName) => change({ userName })} />
          <div className="flex flex-col gap-2">
            <TextField label="Password" type="password" autoComplete="new-password" value={draft.password} error={problems.password} onChange={(password) => change({ password })} />
            <p className="text-small text-secondary">
              {password === 'saved' ? 'A password is saved. Leave this empty to keep it. It is never shown again.' : 'It is kept encrypted and never shown again.'}
            </p>
          </div>
          <TextField label="From name" autoComplete="off" maxLength={100} value={draft.fromName} error={problems.fromName} onChange={(fromName) => change({ fromName })} />
          <TextField label="From email" required type="email" autoCapitalize="none" autoComplete="off" value={draft.fromAddress} error={problems.fromAddress} onChange={(fromAddress) => change({ fromAddress })} />
          <TextField label="Reply to" type="email" autoCapitalize="none" autoComplete="off" value={draft.replyTo} error={problems.replyTo} onChange={(replyTo) => change({ replyTo })} />
          <Notice look={note.problem ? 'problem' : 'plain'}>{note.text}</Notice>
          <Button type="submit" disabled={!changed} aria-disabled={!!busy} className="self-start">
            {busy === 'saving' ? 'Saving' : 'Save changes'}
          </Button>
        </form>
        {server && (
          <Button look="text" aria-disabled={!!busy} className="mt-2 -ml-2" onClick={() => setAsking(true)}>
            Remove this mail server
          </Button>
        )}
      </Panel>
      <Test unsaved={changed} />
      {asking && (
        <Sheet labelledBy="remove-mail" onClose={() => setAsking(false)}>
          {(close) => (
            <>
              <h2 id="remove-mail" className="text-section font-semibold">
                Remove this mail server?
              </h2>
              <p>Its password is deleted. Reports sent after this are saved as files on the server until you add a mail server again.</p>
              <Button onClick={close}>Keep it</Button>
              <Button
                look="secondary"
                onClick={() => {
                  close();
                  void remove();
                }}
              >
                Remove mail server
              </Button>
            </>
          )}
        </Sheet>
      )}
    </>
  );
}

// Sends one short email with what is saved, and says how far it got.
function Test({ unsaved }: { unsaved: boolean }) {
  const [email, setEmail] = useState('');
  const [problem, setProblem] = useState('');
  const [result, setResult] = useState<TestMailResult | null>(null);
  const [busy, setBusy] = useState(false);

  async function send() {
    if (busy) return;
    setResult(null);
    if (!validAddress(email.trim())) return setProblem('Type a full email, like name@example.com.');
    setBusy(true);
    try {
      setResult(await read<TestMailResult>(await ask('POST', '/api/connections/mail/test', { body: { email: email.trim() } satisfies TestMail, time: longestTest })));
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setResult({ ok: false, message: error.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <Panel aria-labelledby="test" className="p-4">
      <form
        noValidate
        className="flex flex-col gap-4 *:empty:-mb-4"
        onSubmit={(e) => {
          e.preventDefault();
          void send();
        }}
      >
        <h2 id="test" className="text-section font-semibold">
          Send a test email
        </h2>
        <TextField
          label="Send it to"
          type="email"
          autoCapitalize="none"
          autoComplete="off"
          value={email}
          error={problem}
          onChange={(value) => {
            setEmail(value);
            setProblem('');
          }}
        />
        <Notice look={result && !result.ok ? 'problem' : 'plain'}>{result?.message ?? (busy && 'Sending. This can take up to 30 seconds.')}</Notice>
        {unsaved && <p className="text-small text-secondary">Save the changes first. The test uses what is saved.</p>}
        <Button look="secondary" type="submit" disabled={unsaved} aria-disabled={busy} className="self-start">
          Send a test
        </Button>
      </form>
    </Panel>
  );
}
