import { useEffect, useState } from 'react';
import type { Me } from '../api/types';
import { hasStore, openStore } from '../store/db';
import { waiting } from '../store/waiting';
import { waitingText } from '../wording';
import { SaveCopy } from './SaveCopy';

// Work on this device of somebody who may not send it any more. Only for who gave the right password.
export function LeftWork({ personId }: { personId: string }) {
  const [left, setLeft] = useState<{ me: Me; what: string } | null>(null);

  useEffect(() => {
    void find(personId).then(setLeft);
  }, [personId]);

  if (!left) return null;
  return (
    <>
      <p>{`Not sent yet: ${left.what}. It stays on this device, and is sent if you get your access back and sign in here.`}</p>
      <SaveCopy me={left.me} />
    </>
  );
}

async function find(personId: string) {
  if (!(await hasStore(personId))) return null;
  const last = await openStore(personId).bootstrap.get('last');
  const what = waitingText(await waiting());
  return last && what ? { me: last.me, what } : null;
}
