import { useEffect, useId, useRef, useState, type PointerEvent } from 'react';
import { ApiError, ask } from '../api/client';
import { useConnection } from '../connection';
import { dayText } from '../dates';
import type { Shown } from '../photos';
import { downloadFile, fileOf } from '../share';
import { answerText, askedText } from '../wording';
import { Button } from './Button';
import { Icon } from './Icon';
import { LinkButton } from './LinkButton';
import { Notice } from './Notice';
import { Photo } from './Picture';
import { StatusText } from './StatusText';

// What the question of a photo was answered, in words and with a mark when it passed or failed.
export function PhotoAnswer({ photo: { asked, value, how }, className = '' }: { photo: Shown; className?: string }) {
  const text = answerText(asked, value);
  return <span className={`text-small ${className}`}>{how === 'passed' || how === 'failed' ? <StatusText status={how === 'passed' ? 'pass' : 'fail'}>{text}</StatusText> : <span className="text-secondary">{text}</span>}</span>;
}

// The server draws on it first, which can take it a while.
const longest = 90_000;

// Gets a photo with what is drawn on it, as large as it was taken.
export const getPhoto = async (id: string) => downloadFile(await fileOf(await ask('GET', `/api/photos/${id}/file`, { time: longest }), 'Photo.jpg'));

// How far a finger goes to the side for the next one.
const swipe = 48;

type Props = { photos: Shown[]; id: string; total: number; onMove: (id: string) => void; onClose: () => void };

// One photo large, with what it is of. The others of the list are a step away.
export function PhotoViewer({ photos, id, total, onMove, onClose }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const title = useId();
  const { offline } = useConnection();
  const down = useRef<{ x: number; y: number } | null>(null);
  const [getting, setGetting] = useState('');
  const [problem, setProblem] = useState({ id: '', text: '' });
  const at = photos.findIndex((photo) => photo.id === id);
  const photo = photos[at];

  useEffect(() => dialog.current?.showModal(), []);
  const move = (by: number) => {
    const next = photos[at + by];
    if (next) onMove(next.id);
  };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
      if (e.key === 'ArrowRight') move(1);
      if (e.key === 'ArrowLeft') move(-1);
    };
    addEventListener('keydown', onKey);
    return () => removeEventListener('keydown', onKey);
  });
  // It went out of the list meanwhile.
  useEffect(() => {
    if (!photo) onClose();
  }, [photo]);
  if (!photo) return null;

  const release = (e: PointerEvent) => {
    const from = down.current;
    down.current = null;
    if (!from || !e.isPrimary) return;
    const [x, y] = [e.clientX - from.x, e.clientY - from.y];
    if (Math.abs(x) >= swipe && Math.abs(x) > 2 * Math.abs(y)) move(x < 0 ? 1 : -1);
  };

  async function get() {
    if (getting) return;
    setGetting(id);
    setProblem({ id: '', text: '' });
    try {
      await getPhoto(id);
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem({ id, text: error.message });
    }
    setGetting('');
  }

  const { asked, comment, siteName, checklistName, auditorName, date, status, auditId } = photo;
  const facts = [
    { name: 'Comment', text: comment },
    { name: 'Site', text: siteName },
    { name: 'Checklist', text: checklistName },
    { name: 'Date', text: dayText(date, true) },
    { name: 'Auditor', text: auditorName },
    { name: 'Report', text: status === 'waiting' ? askedText() : '' },
  ].filter(({ text }) => text);
  return (
    <dialog
      ref={dialog}
      aria-labelledby={title}
      onClose={onClose}
      className="m-0 h-dvh max-h-none w-full max-w-none bg-surface p-4 text-ink backdrop:bg-ink/45 md:m-auto md:h-fit md:max-h-[96dvh] md:max-w-[min(1120px,94vw)] md:rounded-panel md:p-6"
    >
      <div className="flex items-center justify-between gap-4 pb-2">
        <p className="text-secondary tabular-nums">{`${(at + 1).toLocaleString('en-GB')} of ${total.toLocaleString('en-GB')}`}</p>
        <Button look="text" onClick={() => dialog.current!.close()}>
          <Icon name="fail" />
          Close
        </Button>
      </div>
      <div className="grid gap-x-6 gap-y-4 md:grid-cols-[minmax(0,1fr)_300px]">
        <div className="flex min-w-0 flex-col gap-3">
          <div
            className="touch-pan-y touch-pinch-zoom"
            onPointerDown={(e) => {
              down.current = e.isPrimary && e.pointerType !== 'mouse' ? { x: e.clientX, y: e.clientY } : null;
            }}
            onPointerUp={release}
            onPointerCancel={() => {
              down.current = null;
            }}
          >
            {/* A new one for each, so that none stands under the words of another while it loads. */}
            <Photo key={id} file={photo} src={`/api/files/${id}/report`} small={`/api/files/${id}/thumb`} label="Photo" className="h-[44dvh] w-full rounded-mark md:h-[68dvh]" />
          </div>
          <div className="flex justify-between gap-3">
            <Button look="secondary" aria-disabled={at === 0} className={at === 0 ? 'text-secondary' : ''} onClick={() => move(-1)}>
              <Icon name="back" />
              Previous
            </Button>
            <Button look="secondary" aria-disabled={at === photos.length - 1} className={at === photos.length - 1 ? 'text-secondary' : ''} onClick={() => move(1)}>
              Next
              <Icon name="forward" />
            </Button>
          </div>
        </div>
        <div className="flex min-w-0 flex-col gap-4">
          <div aria-live="polite">
            <PhotoAnswer photo={photo} />
            <h2 id={title} className="text-section font-semibold wrap-anywhere">
              {asked.text}
            </h2>
          </div>
          <dl className="grid grid-cols-[88px_minmax(0,1fr)] gap-x-3 gap-y-2">
            {facts.map(({ name, text }) => (
              <div key={name} className="contents">
                <dt className="text-secondary">{name}</dt>
                <dd className="whitespace-pre-line wrap-anywhere">{text}</dd>
              </div>
            ))}
          </dl>
          <div className="flex flex-wrap gap-2">
            <LinkButton to={`/audits/${auditId}/report`}>Open report</LinkButton>
            <Button look="secondary" disabled={offline} aria-disabled={getting !== ''} onClick={() => void get()}>
              <Icon name="download" />
              Download
            </Button>
          </div>
          <Notice look={problem.id === id ? 'problem' : 'plain'}>{problem.id === id ? problem.text : getting === id && 'Getting the photo.'}</Notice>
        </div>
      </div>
    </dialog>
  );
}
