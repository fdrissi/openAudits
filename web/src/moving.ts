import { useState } from 'react';
import { ApiError, request } from './api/client';
import type { OccurrencePerson, OccurrenceSkip, OccurrenceView } from './api/types';
import { refreshSoon } from './session';

export type Moved = {
  onMoved: (now: OccurrenceView) => void;
  // It is not any more what this screen shows. The message says what came in between.
  onOutdated: (message: string) => void;
};

// Changes one planned audit from the state that the person sees. The same change sent twice is one.
export function useMoving(one: OccurrenceView, { onMoved, onOutdated }: Moved) {
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState('');
  const [wrong, setWrong] = useState('');

  async function move(path: 'person' | 'skipped', change: Omit<OccurrencePerson, 'rev'> | Omit<OccurrenceSkip, 'rev'>) {
    if (busy) return;
    setBusy(true);
    setNote('');
    setWrong('');
    try {
      onMoved(await request<OccurrenceView>('PUT', `/api/occurrences/${one.id}/${path}`, { ...change, rev: one.rev + 1 }));
      refreshSoon();
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const [field] = Object.values(error.detail.fields);
      if ([403, 404, 409].includes(error.status)) onOutdated(error.message);
      else if (field) setWrong(field);
      else setNote(error.message);
    }
    setBusy(false);
  }
  return { busy, note, wrong, setWrong, move };
}
