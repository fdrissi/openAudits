import { useId, useState, type ComponentType } from 'react';
import type { ActionPhoto } from '../api/types';
import { Button } from './Button';
import { Sheet } from './Sheet';

export type ShotProps = { photo: ActionPhoto; copy: 'thumb' | 'report'; label: string; crop?: boolean; className?: string };

// Shows one photo of an action. Where it comes from is not the same for a person who signed in and for a link.
export type Shot = ComponentType<ShotProps>;

type Props = { photos: ActionPhoto[]; label: string; large?: boolean; Shot: Shot };

// The photos of an action, small. Each one opens.
export function Shots({ photos, label, large = false, Shot }: Props) {
  const [openId, setOpenId] = useState('');
  const title = useId();
  const opened = photos.findIndex(({ id }) => id === openId);
  const name = (i: number) => (photos.length === 1 ? label : `${label} ${i + 1}`);
  if (photos.length === 0) return null;
  return (
    <>
      <ul className="flex flex-wrap gap-2">
        {photos.map((photo, i) => (
          <li key={photo.id}>
            <button type="button" onClick={() => setOpenId(photo.id)} className="block rounded-mark">
              <Shot photo={photo} copy="thumb" crop label={name(i)} className={`rounded-mark ${large ? 'size-24' : 'size-18'}`} />
            </button>
          </li>
        ))}
      </ul>
      {opened >= 0 && (
        <Sheet labelledBy={title} onClose={() => setOpenId('')}>
          {(close) => (
            <>
              <h2 id={title} className="text-section font-semibold">
                {name(opened)}
              </h2>
              <div className="grid justify-items-center bg-photo">
                <Shot photo={photos[opened]!} copy="report" label={name(opened)} className="max-h-[60dvh] w-full max-w-full" />
              </div>
              <Button onClick={close}>Close</Button>
            </>
          )}
        </Sheet>
      )}
    </>
  );
}
