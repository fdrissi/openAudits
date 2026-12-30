import { useState, type ReactNode } from 'react';
import { Button } from './Button';
import { Icon } from './Icon';
import { TextField } from './TextField';

// How long a new password is at least. internal/auth has the same number, and the rest of the rules.
export const shortestPassword = 12;

// Said under a field for one that somebody chooses for themselves.
export const passwordHint = `At least ${shortestPassword} characters. A few words that do not belong together are easy to remember and hard to guess.`;

// isNew is for one that somebody chooses here. hint is said until something is wrong, and children come beside the
// button that shows the password.
type Props = { label: string; isNew?: boolean; required?: boolean; value: string; error?: string | undefined; hint?: string; onChange: (value: string) => void; children?: ReactNode };

export function PasswordField({ label, isNew = false, hint, children, ...field }: Props) {
  const [shown, setShown] = useState(false);
  return (
    <div className="flex flex-col gap-2">
      <TextField {...field} label={label} type={shown ? 'text' : 'password'} autoComplete={isNew ? 'new-password' : 'current-password'} autoCapitalize="none" spellCheck={false} />
      {hint && !field.error && <p className="text-small text-secondary">{hint}</p>}
      <div className="-mx-2 flex flex-wrap justify-between gap-x-2">
        <Button look="text" aria-pressed={shown} onClick={() => setShown(!shown)}>
          <Icon name="eye" />
          {shown ? 'Hide password' : 'Show password'}
        </Button>
        {children}
      </div>
    </div>
  );
}
