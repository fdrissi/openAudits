import { lazy, Suspense, useState } from 'react';
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router';
import { ApiError, request } from '../api/client';
import type { Me } from '../api/types';
import { Button } from '../parts/Button';
import { Entrance } from '../parts/Entrance';
import { Notice } from '../parts/Notice';
import { PasswordField } from '../parts/PasswordField';
import { TextField } from '../parts/TextField';
import { endSession, lapsedEmail, safeBack, type AtSignIn } from '../session';
import { useWide } from '../useWide';
import { validEmail } from '../validation';

const LeftWork = lazy(async () => ({ default: (await import('../parts/LeftWork')).LeftWork }));

export function SignIn() {
  const navigate = useNavigate();
  const [search] = useSearchParams();
  const from = useLocation().state as AtSignIn | null;
  const [email, setEmail] = useState(from?.email ?? lapsedEmail);
  const [password, setPassword] = useState('');
  const [sending, setSending] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [note, setNote] = useState<{ look: 'plain' | 'problem'; text: string } | null>(from?.note ? { look: 'plain', text: from.note } : null);
  // Who gave the right password and may not come in any more.
  const [ended, setEnded] = useState('');
  const device = useWide() ? 'computer' : 'phone';
  const ready = validEmail(email) && password !== '';

  function change(field: string, set: (value: string) => void) {
    return (value: string) => {
      set(value);
      setErrors(({ [field]: _, ...others }) => others);
      setNote(null);
      setEnded('');
    };
  }

  async function signIn() {
    if (!ready || sending) return;
    setSending(true);
    setNote(null);
    setEnded('');
    try {
      const { id, newPassword } = await request<Me>('POST', '/api/session', { email, password });
      endSession(id);
      const back = safeBack(search.get('back'), location.origin);
      await navigate(newPassword ? '/new-password' : back, { replace: true, state: newPassword ? { back } : null });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const { fields, personId = '' } = error.detail;
      // Whoever was signed in here before is not the one who is asked for now.
      if (personId) endSession(personId);
      setEnded(personId);
      setErrors(fields);
      setNote({ look: 'problem', text: error.message });
    } finally {
      setSending(false);
    }
  }

  return (
    <Entrance
      title="Sign in"
      under={(company) => (company ? `to ${company} audits` : 'to your audits')}
      onSubmit={() => void signIn()}
      foot={
        <>
          <Button type="submit" disabled={!ready} aria-disabled={sending}>
            {!ready ? 'Enter your email and password' : sending ? 'Signing in' : 'Sign in'}
          </Button>
          <p className="text-small text-secondary">You stay signed in on this {device}, also when you are offline.</p>
        </>
      }
    >
      <TextField
        label="Email"
        type="email"
        autoComplete="username"
        autoCapitalize="none"
        value={email}
        error={errors.email}
        onChange={change('email', setEmail)}
        onBlur={() => {
          if (email.trim() && !validEmail(email)) setErrors({ ...errors, email: 'Enter an email address, such as name@company.com' });
        }}
      />
      <PasswordField label="Password" value={password} error={errors.password} onChange={change('password', setPassword)}>
        <Link to="/forgotten" state={{ email } satisfies AtSignIn} className="flex min-h-12 items-center px-2 font-semibold text-link">
          Forgotten password?
        </Link>
      </PasswordField>
      <Notice look={note?.look}>{note?.text}</Notice>
      {ended && (
        <Suspense>
          <LeftWork personId={ended} />
        </Suspense>
      )}
    </Entrance>
  );
}
