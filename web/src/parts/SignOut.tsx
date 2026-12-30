import { useState } from 'react';
import { ApiError, currentPerson, request } from '../api/client';
import { forgetUser } from '../session';
import { waiting } from '../store/waiting';
import { saveUnsaved, stopWarning, unsavedNames } from '../unsaved';
import { list, waitingText } from '../wording';
import { Button } from './Button';
import { Notice } from './Notice';

export function SignOut() {
  const [problem, setProblem] = useState('');
  const [saving, setSaving] = useState(false);
  // What is still to be sent and the checklists that are not saved, when the person has to choose.
  const [left, setLeft] = useState<{ unsent: string; unsaved: string[] } | null>(null);

  async function signOut() {
    setProblem('');
    try {
      await request('DELETE', '/api/session');
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
      return;
    }
    forgetUser();
    stopWarning();
    // A fresh start of the app, so that nothing of this person stays in memory.
    location.assign('/sign-in');
  }

  // Signs out once nothing is left that the person was not told about.
  async function ask() {
    if (saving) return;
    setSaving(unsavedNames(currentPerson()).length > 0);
    const unsaved = await saveUnsaved(currentPerson());
    const unsent = waitingText(await waiting());
    setSaving(false);
    const told = left ? unsaved.every((name) => left.unsaved.includes(name)) : !unsent && unsaved.length === 0;
    if (told) await signOut();
    else setLeft({ unsent, unsaved });
  }

  if (left) {
    return (
      <div className="flex flex-col gap-3">
        <Notice look="problem">
          {left.unsaved.length > 0 && `Not saved: your changes to ${list(left.unsaved)}. They are only in this window, and are lost when you sign out.`}
        </Notice>
        <Notice look="problem">
          {left.unsent && `Not sent yet: ${left.unsent}. It all stays on this device, and is sent when you sign in here again. Nobody else can see it until then.`}
        </Notice>
        <Button autoFocus onClick={() => setLeft(null)}>
          Stay signed in
        </Button>
        <Button look="secondary" aria-disabled={saving} onClick={ask}>
          Sign out anyway
        </Button>
        <Notice look="problem">{problem}</Notice>
      </div>
    );
  }
  return (
    <>
      <Button look="secondary" aria-disabled={saving} onClick={ask}>
        {saving ? 'Saving your changes' : 'Sign out'}
      </Button>
      <Notice look="problem">{problem}</Notice>
    </>
  );
}
