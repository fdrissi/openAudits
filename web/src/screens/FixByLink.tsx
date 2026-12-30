import { useEffect, useRef, useState } from 'react';
import { isOpen, leftOf, noWork, stepOf, type Work } from '../actions';
import { ApiError, ask, request } from '../api/client';
import type { ActionChange, ActionDetail, FileDetails } from '../api/types';
import { useNow } from '../dates';
import { newId } from '../ids';
import { ActionProblem, History, LastWord } from '../parts/ActionParts';
import { fromServer } from '../parts/FromServer';
import { FixForm, MoreTime, SendFix, Sent } from '../parts/FixForm';
import { Notice } from '../parts/Notice';
import { Page } from '../parts/Page';
import { hash, longestSide, scale } from '../scaling';
import { cleanName, takeFiles } from '../taking';

type Step = Pick<ActionChange, 'step' | 'text'> & Partial<Pick<ActionChange, 'date' | 'photos'>>;

// The action of a link, with the same form as for people who sign in. Everything here goes to the server at once.
export function FixByLink({ first }: { first: ActionDetail }) {
  const now = useNow();
  const [action, setAction] = useState(first);
  const [work, setWork] = useState(() => leftOf(kept(first.id), first));
  const [busy, setBusy] = useState(false);
  const [adding, setAdding] = useState(false);
  const [problem, setProblem] = useState('');
  // The change that got no answer. The same one again counts once.
  const last = useRef({ id: '', said: '' });
  const { id, fix } = action;
  const { draft, photos, sent } = work;
  const path = `/api/fix/${id}`;
  const working = isOpen(action);

  useEffect(() => keep(id, work), [id, work]);

  // Read again when the person comes back to the window: the answer may be there by now. One that was read before a
  // step went through is older than what is on the screen.
  useEffect(() => {
    request<ActionDetail>('GET', path).then(
      (read) => {
        setAction((shown) => (read.rev < shown.rev ? shown : read));
        setWork((before) => leftOf(before, read));
        // The last step got through, only its answer did not.
        if (read.events.some(({ id }) => id === last.current.id)) setProblem('');
      },
      () => {},
    );
  }, [path, now]);

  function show(newer: ActionDetail, answered?: string) {
    setAction(newer);
    setWork((before) => leftOf(before, newer, answered));
  }

  function put(next: Partial<Work>) {
    setWork((before) => ({ ...before, ...next, sent: false }));
  }

  // form says that it is what stands in the form.
  async function take(step: Step, form = false): Promise<boolean> {
    const said = JSON.stringify([action.rev, step]);
    if (last.current.said !== said) last.current = { id: newId(), said };
    const { id } = last.current;
    if (form) setWork((before) => ({ ...before, tried: { id, draft } }));
    const change: ActionChange = { date: '', photos: [], ...step, rev: action.rev, at: new Date().toISOString() };
    setBusy(true);
    setProblem('');
    try {
      show(await request<ActionDetail>('PUT', `${path}/changes/${id}`, change), id);
      return true;
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
      const newer = error.detail.action;
      if (newer) show(newer);
      return false;
    } finally {
      setBusy(false);
    }
  }

  function send() {
    const step = stepOf(draft, action);
    void take({ step, text: draft.text.trim(), date: step === 'fixed' ? draft.date : '', photos }, true);
  }

  async function add(chosen: File[]): Promise<string> {
    let why = '';
    setAdding(true);
    const problem = await takeFiles(
      'photo',
      chosen,
      fix.length + photos.length,
      async ({ name }, original) => {
        const fileId = newId();
        const scaled = await scale(original, longestSide.standard);
        const bytes = scaled?.full ?? original;
        const { width, height } = scaled ?? { width: 0, height: 0 };
        const sha256 = await hash(bytes);
        const details: FileDetails = { auditId: '', questionId: '', kind: 'photo', name: cleanName(name), size: bytes.byteLength, sha256, width, height, marks: [], takenAt: new Date().toISOString(), rev: 1 };
        try {
          await request('PUT', `${path}/files/${fileId}`, details);
          await ask('PUT', `${path}/files/${fileId}/content`, { bytes, headers: { 'X-Content-Sha256': sha256 } });
        } catch (error) {
          if (!(error instanceof ApiError)) throw error;
          why = ` ${error.message}`;
          return false;
        }
        setWork((before) => ({ ...before, photos: [...before.photos, fileId], sent: false }));
        return true;
      },
      'An action',
    );
    setAdding(false);
    return problem + why;
  }

  function remove(photo: string) {
    put({ photos: photos.filter((id) => id !== photo) });
    // Nobody sees one that no step brought, so it does not matter when this does not get through.
    request('DELETE', `${path}/files/${photo}`).catch(() => {});
  }

  const { Shot } = fromServer(`${path}/files`);
  const shown = photos.map((id, i) => ({
    id,
    problem: '',
    picture: <Shot photo={{ id, width: 0, height: 0, marks: [], eventId: '' }} copy="thumb" crop label={`New photo ${i + 1}`} className="size-18 shrink-0 rounded-mark" />,
  }));
  const started = draft.text !== '' || draft.status !== '' || photos.length > 0;
  const footer =
    sent && !started ? <Sent action={action} /> : working ? <SendFix action={action} now={now} draft={draft} photos={shown} busy={busy || adding} onSend={send} /> : null;
  return (
    <Page
      title={action.status === 'closed' ? 'Action' : 'Fix action'}
      detail={action.siteName}
      footer={
        (footer || problem) && (
          <>
            <Notice look="problem">{problem}</Notice>
            {footer}
          </>
        )
      }
    >
      <ActionProblem action={action} now={now} Shot={Shot} />
      <LastWord action={action} now={now} />
      <MoreTime key={action.askedDate} action={action} now={now} mayAsk={working} onAsk={(date, text) => take({ step: 'ask_time', date, text: text.trim() })} />
      {working && <FixForm action={action} now={now} draft={draft} onDraft={(draft) => put({ draft })} photos={shown} onAdd={add} onRemove={remove} />}
      <History action={action} now={now} Shot={Shot} />
    </Page>
  );
}

const keyOf = (id: string) => `fix ${id}`;

// A phone can close the page behind its camera. What was in the form is there again after that, for this window only.
function kept(id: string): Work {
  try {
    return { ...noWork, ...(JSON.parse(sessionStorage.getItem(keyOf(id)) ?? 'null') as Work | null), sent: false };
  } catch {
    return noWork;
  }
}

function keep(id: string, work: Work): void {
  try {
    sessionStorage.setItem(keyOf(id), JSON.stringify(work));
  } catch {}
}
