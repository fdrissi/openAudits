import { useState } from 'react';
import type { Me } from '../api/types';
import { downloadFile, share, sharesFiles } from '../share';
import { unsentCopy } from '../store/copy';
import { Button } from './Button';
import { Icon } from './Icon';
import { Notice } from './Notice';

// A way out if sending never works.
export function SaveCopy({ me }: { me: Me }) {
  const [busy, setBusy] = useState(false);
  // For the phone's share sheet, which only opens straight after a tap.
  const [ready, setReady] = useState<File | null>(null);
  const [note, setNote] = useState('');

  async function save() {
    if (busy) return;
    setBusy(true);
    setNote('');
    try {
      const file = await unsentCopy(me);
      if (sharesFiles(file)) return setReady(file);
      downloadFile(file);
      setNote('A copy was saved as a file. Everything is still here too.');
    } finally {
      setBusy(false);
    }
  }

  async function shareIt(file: File) {
    if (!(await share(file))) downloadFile(file);
    setReady(null);
  }

  return (
    <>
      {ready ? (
        <Button look="secondary" onClick={() => shareIt(ready)}>
          <Icon name="share" />
          Copy ready, share it
        </Button>
      ) : (
        <Button look="secondary" aria-disabled={busy} onClick={save}>
          {busy ? 'Making the copy' : 'Save a copy of unsent work'}
        </Button>
      )}
      <p className="text-small text-secondary">One file with the answers, photos and files that are not sent yet. It works with no signal and changes nothing here.</p>
      <Notice>{note}</Notice>
    </>
  );
}
