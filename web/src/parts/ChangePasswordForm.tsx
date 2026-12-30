import { useState } from 'react';
import { ApiError, request } from '../api/client';
import type { ChangePassword } from '../api/types';
import { Button } from './Button';
import { Notice } from './Notice';
import { passwordHint, PasswordField } from './PasswordField';

type Props = { onSaved: () => void; onCancel: () => void };

export function ChangePasswordForm({ onSaved, onCancel }: Props) {
  const [draft, setDraft] = useState<ChangePassword>({ old: '', password: '' });
  const [fields, setFields] = useState<Record<string, string>>({});
  const [problem, setProblem] = useState('');
  const [busy, setBusy] = useState(false);
  const ready = draft.old !== '' && draft.password !== '';

  function change(part: Partial<ChangePassword>) {
    setDraft({ ...draft, ...part });
    setFields({});
    setProblem('');
  }

  async function save() {
    if (!ready || busy) return;
    setBusy(true);
    setProblem('');
    try {
      await request('PUT', '/api/me/password', draft);
      onSaved();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const known = error.detail.fields;
      setFields(known);
      if (Object.keys(known).length === 0) setProblem(error.message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <form
      noValidate
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <PasswordField label="Password you have now" value={draft.old} error={fields.old} onChange={(old) => change({ old })} />
      <PasswordField label="New password" isNew hint={passwordHint} value={draft.password} error={fields.password} onChange={(password) => change({ password })} />
      <Notice look="problem">{problem}</Notice>
      <div className="flex flex-wrap gap-3">
        <Button type="submit" disabled={!ready} aria-disabled={busy}>
          {busy ? 'Saving' : 'Save password'}
        </Button>
        <Button look="secondary" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
