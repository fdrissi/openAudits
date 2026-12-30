import { useState, type ReactNode } from 'react';
import { same } from '../recipients';
import { useSession } from '../session';
import type { Session } from '../store/db';
import { validEmail } from '../validation';
import { Choice, ChoiceRow } from './Choice';
import { TextField } from './TextField';

export type Fixer = { outside: boolean; userId: string; email: string };

// What is still missing, or nothing.
export function fixerProblem({ outside, userId, email }: Fixer, people: Session['people']): string {
  if (outside) return validEmail(email) ? '' : 'Enter their email';
  return people.some(({ id }) => id === userId) ? '' : 'Choose who fixes it';
}

export const fixerIds = ({ outside, userId, email }: Fixer) => ({ fixerUserId: outside ? '' : userId, fixerEmail: outside ? email.trim() : '' });

// Empty for somebody outside the team who is not in the list of fixers.
export function fixerName({ outside, userId, email }: Fixer, { people, fixers }: Pick<Session, 'people' | 'fixers'>): string {
  if (outside) return fixers.find((other) => !other.userId && same(other.email, email.trim()))?.name ?? '';
  return people.find(({ id }) => id === userId)?.name ?? '';
}

type Props = { value: Fixer; onChange: (value: Fixer) => void };

// Who fixes an action: somebody of the team, or an email address.
export function FixerField({ value, onChange }: Props) {
  const session = useSession();
  const [left, setLeft] = useState(false);
  const { outside, userId, email } = value;
  return (
    <Group label="Who fixes it">
      <div className="grid grid-cols-2 gap-2">
        <Choice chosen={!outside} onChoose={() => onChange({ ...value, outside: false })}>
          Team
        </Choice>
        <Choice chosen={outside} onChoose={() => onChange({ ...value, outside: true })}>
          Outside the team
        </Choice>
      </div>
      {outside ? (
        <div>
          <TextField
            label="Their email"
            type="email"
            required
            autoCapitalize="none"
            value={email}
            error={left && email && !validEmail(email) ? 'Enter an email address, such as name@company.com' : undefined}
            onChange={(email) => onChange({ ...value, email })}
            onFocus={() => setLeft(false)}
            onBlur={() => setLeft(true)}
          />
          <p aria-live="polite" className="mt-1 text-small text-secondary">
            {fixerName(value, session)}
          </p>
        </div>
      ) : (
        <div className="overflow-hidden rounded-control border border-hairline">
          {session.people.map((person) => (
            <ChoiceRow key={person.id} name={person.name} chosen={person.id === userId} onChoose={() => onChange({ ...value, userId: person.id })}>
              {person.jobTitle}
            </ChoiceRow>
          ))}
        </div>
      )}
    </Group>
  );
}

export function Group({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label} className="flex flex-col gap-2">
      <p aria-hidden="true" className="font-medium">
        {label}
        <span className="text-fail"> *</span>
      </p>
      {children}
    </div>
  );
}
