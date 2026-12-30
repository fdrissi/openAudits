import { useEffect, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import { ApiError, request } from '../api/client';
import type { AskPassword, ChangePassword, Me, NewPassword as SaveByLink, PasswordHelp, PasswordLink, PasswordToken } from '../api/types';
import { Button } from '../parts/Button';
import { EmptyState } from '../parts/EmptyState';
import { Entrance } from '../parts/Entrance';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { passwordHint, PasswordField } from '../parts/PasswordField';
import { TextField } from '../parts/TextField';
import { safeBack, type AtSignIn } from '../session';
import { validEmail } from '../validation';

// The screens for somebody who has no password, or not one of their own. None of them needs a person who is signed
// in with everything that belongs to it.

type Problem = { message: string; fields: Record<string, string>; status: number };
const nothing: Problem = { message: '', fields: {}, status: 200 };

// What went wrong with the last request, and whether one is on its way.
function useAsking() {
  const [problem, setProblem] = useState(nothing);
  const [busy, setBusy] = useState(false);
  async function run(work: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setProblem(nothing);
    try {
      await work();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem({ message: error.message, fields: error.detail.fields, status: error.status });
    } finally {
      setBusy(false);
    }
  }
  return { problem, busy, run, forget: () => setProblem(nothing) };
}

const toSignIn = (
  <Link to="/sign-in" className="flex min-h-12 items-center self-start font-semibold text-link">
    Back to sign in
  </Link>
);

export function Forgotten() {
  const [email, setEmail] = useState((useLocation().state as AtSignIn | null)?.email ?? '');
  const [help, setHelp] = useState<PasswordHelp | null>(null);
  const [asked, setAsked] = useState('');
  const { problem, busy, run, forget } = useAsking();
  const ready = validEmail(email);

  const load = () => void run(async () => setHelp(await request<PasswordHelp>('GET', '/api/password')));
  useEffect(load, []);

  const ask = () =>
    run(async () => {
      await request('POST', '/api/password/ask', { email } satisfies AskPassword);
      setAsked(email.trim());
    });

  if (help && !help.mailServer) {
    return (
      <Entrance title="Forgotten password" under={() => 'Somebody else has to set a new one'} onSubmit={() => {}} foot={toSignIn}>
        <p>This app cannot send emails yet, so no link would arrive. Ask the owner of the app in your company, or whoever adds the people there, to set a new password for you.</p>
        <p className="text-small text-secondary">If you are the owner: run audit owner --reset on the server.</p>
      </Entrance>
    );
  }
  if (asked) {
    return (
      <Entrance title="Look in your email" under={() => asked} onSubmit={() => {}} foot={toSignIn}>
        <p>If somebody signs in here with this address, an email with a link is on its way. The link works once and for one hour.</p>
        <p className="text-small text-secondary">Nothing after a few minutes? Look in the spam folder, and check the address. A person gets at most 3 of these emails in an hour.</p>
      </Entrance>
    );
  }
  return (
    <Entrance
      title="Forgotten password"
      under={() => 'We send you a link to choose a new one'}
      onSubmit={() => (help ? ready && void ask() : load())}
      foot={
        <>
          {help ? (
            <Button type="submit" disabled={!ready} aria-disabled={busy}>
              {!ready ? 'Enter your email' : busy ? 'Sending' : 'Send the link'}
            </Button>
          ) : (
            problem.message && <Button type="submit">Try again</Button>
          )}
          {toSignIn}
        </>
      }
    >
      {help && (
        <TextField
          label="Email"
          type="email"
          autoComplete="username"
          autoCapitalize="none"
          value={email}
          error={problem.fields.email}
          onChange={(value) => {
            setEmail(value);
            forget();
          }}
        />
      )}
      <Notice look="problem">{!problem.fields.email && problem.message}</Notice>
    </Entrance>
  );
}

// Opened from an email. The token stands after the # so that no server sees it, and leaves the address at once.
export function ByPasswordLink() {
  const navigate = useNavigate();
  const [token] = useState(tokenOnce);
  const [link, setLink] = useState<PasswordLink | null>(null);
  const [password, setPassword] = useState('');
  const { problem, busy, run, forget } = useAsking();

  const open = () => void run(async () => setLink(await request<PasswordLink>('POST', '/api/password/link', { token } satisfies PasswordToken)));
  useEffect(() => {
    open();
    // Another link opened in this window: only what follows the # changes then.
    const again = () => location.reload();
    addEventListener('hashchange', again);
    return () => removeEventListener('hashchange', again);
  }, []);

  const save = () =>
    run(async () => {
      const { email } = await request<PasswordLink>('PUT', '/api/password', { token, password } satisfies SaveByLink);
      taken = '';
      await navigate('/sign-in', { replace: true, state: { email, note: 'Your password is saved. Sign in with it now.' } satisfies AtSignIn });
    });

  if (problem.status === 404) {
    return (
      <main className="flex min-h-dvh flex-col justify-center md:mx-auto md:max-w-[620px]">
        <title>Choose a password</title>
        <EmptyState title={<h1>This link cannot be opened</h1>} action={<LinkButton to="/forgotten">Ask for a new link</LinkButton>}>
          {token ? problem.message : 'Open the link in your email again.'} If you have a password already,{' '}
          <Link to="/sign-in" className="text-link underline">
            sign in
          </Link>
          .
        </EmptyState>
      </main>
    );
  }
  if (!link) {
    return (
      <Entrance title="Choose a password" under={() => ''} onSubmit={open} foot={problem.message && <Button type="submit">Try again</Button>}>
        <Notice look="problem">{problem.message}</Notice>
      </Entrance>
    );
  }
  return (
    <Entrance
      title={link.kind === 'welcome' ? 'Choose your password' : 'Choose a new password'}
      under={() => <Whose name={link.name} email={link.email} company={link.company} />}
      onSubmit={() => password && void save()}
      foot={<SaveButton password={password} busy={busy} />}
    >
      <NewField
        email={link.email}
        value={password}
        error={problem.fields.password}
        onChange={(value) => {
          setPassword(value);
          forget();
        }}
      />
      <Notice look="problem">{!problem.fields.password && problem.message}</Notice>
    </Entrance>
  );
}

// Taken out of the address when the screen opens, and kept for as long as the window is open.
let taken = '';
function tokenOnce(): string {
  const token = location.hash.slice(1);
  if (token) {
    taken = token;
    history.replaceState(history.state, '', '/password');
  }
  return taken;
}

// After signing in with a password that somebody else set.
export function NewPassword() {
  const navigate = useNavigate();
  const back = safeBack((useLocation().state as { back?: string } | null)?.back ?? null, location.origin);
  const [me, setMe] = useState<Me | null>(null);
  const [password, setPassword] = useState('');
  const { problem, busy, run, forget } = useAsking();

  const signedIn = (work: () => Promise<void>) =>
    void run(async () => {
      try {
        await work();
      } catch (error) {
        if (!(error instanceof ApiError) || error.status !== 401) throw error;
        await navigate('/sign-in', { replace: true });
      }
    });
  const load = () =>
    signedIn(async () => {
      const me = await request<Me>('GET', '/api/me');
      if (me.newPassword) setMe(me);
      else await navigate(back, { replace: true });
    });
  useEffect(load, []);

  const save = () =>
    signedIn(async () => {
      await request('PUT', '/api/me/password', { old: '', password } satisfies ChangePassword);
      await navigate(back, { replace: true });
    });
  const signOut = () =>
    signedIn(async () => {
      await request('DELETE', '/api/session');
      await navigate('/sign-in', { replace: true, state: { email: me!.email } satisfies AtSignIn });
    });

  if (!me) {
    return (
      <Entrance title="Choose your own password" under={() => ''} onSubmit={load} foot={problem.message && <Button type="submit">Try again</Button>}>
        <Notice look="problem">{problem.message}</Notice>
      </Entrance>
    );
  }
  return (
    <Entrance
      title="Choose your own password"
      under={() => <Whose name={`${me.firstName} ${me.lastName}`.trim()} email={me.email} />}
      onSubmit={() => password && save()}
      foot={
        <>
          <SaveButton password={password} busy={busy} />
          <Button look="text" className="self-start" onClick={signOut}>
            Sign out
          </Button>
        </>
      }
    >
      <p>Somebody else set the password that you signed in with. Choose one that only you know, and then you can start.</p>
      <NewField
        email={me.email}
        value={password}
        error={problem.fields.password}
        onChange={(value) => {
          setPassword(value);
          forget();
        }}
      />
      <Notice look="problem">{!problem.fields.password && problem.message}</Notice>
    </Entrance>
  );
}

const Whose = ({ name, email, company }: { name: string; email: string; company?: string }) => (
  <>
    <p>{company ? `${name}, ${company}` : name}</p>
    <p>{email}</p>
  </>
);

const SaveButton = ({ password, busy }: { password: string; busy: boolean }) => (
  <Button type="submit" disabled={!password} aria-disabled={busy}>
    {!password ? 'Enter a new password' : busy ? 'Saving' : 'Save password'}
  </Button>
);

// With the email in it, a password manager knows what the new password is for.
const NewField = ({ email, ...field }: { email: string; value: string; error: string | undefined; onChange: (value: string) => void }) => (
  <>
    <input hidden readOnly type="email" autoComplete="username" value={email} />
    <PasswordField label="New password" isNew hint={passwordHint} {...field} />
  </>
);
