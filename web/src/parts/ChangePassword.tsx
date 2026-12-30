import { useState } from 'react';
import { Button } from './Button';
import { Notice } from './Notice';
import { WithConnection } from './WithConnection';

export function ChangePassword() {
  const [open, setOpen] = useState(false);
  const [saved, setSaved] = useState(false);

  function show(open: boolean, saved = false) {
    setOpen(open);
    setSaved(saved);
  }

  if (open) {
    return (
      <WithConnection load={() => import('./ChangePasswordForm')} onClose={() => show(false)}>
        {({ ChangePasswordForm }) => <ChangePasswordForm onSaved={() => show(false, true)} onCancel={() => show(false)} />}
      </WithConnection>
    );
  }
  return (
    <>
      <Button look="secondary" onClick={() => show(true)}>
        Change password
      </Button>
      <Notice>{saved && 'Your password is changed. On your other phones and computers you have to sign in again.'}</Notice>
    </>
  );
}
