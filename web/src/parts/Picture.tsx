import { useEffect, useRef, useState, type ComponentProps } from 'react';
import type { AuditFile } from '../api/types';
import { Icon } from './Icon';
import { Marks } from './Marks';

// Photos wherever they come from. The ones of this phone are in Photo.tsx, so that a page without the store does not
// load it.

export type Frame = { file: Pick<AuditFile, 'width' | 'height' | 'marks'>; label: string; crop?: boolean; className?: string };

// A photo with what is drawn on it. src is null while there is nothing to show, and small is what to show when it
// does not load. With crop the frame has a size of its own, otherwise it takes the shape of the photo.
export function Photo({ file, src, small = null, label, crop = false, className = '' }: Frame & { src: string | null; small?: string | null }) {
  const [failed, setFailed] = useState<string | null>(null);
  const shown = src !== failed ? src : small !== failed ? small : null;
  const { width, height, marks } = file;
  const words = marks.filter(({ kind }) => kind === 'text').map(({ text }) => text);
  const name = [label, words.length > 0 && `marked: ${words.join(', ')}`].filter(Boolean).join(', ');
  return (
    <span className={`relative block overflow-hidden bg-photo ${className}`} style={crop ? undefined : { aspectRatio: width > 0 ? `${width} / ${height}` : '4 / 3' }}>
      {shown ? (
        <>
          <Picture src={shown} alt={name} onError={() => setFailed(shown)} className={`absolute inset-0 size-full ${crop ? 'object-cover' : 'object-contain'}`} />
          <Marks marks={marks} width={width} height={height} crop={crop} />
        </>
      ) : (
        <span role="img" aria-label={`${label}, not shown yet`} className="absolute inset-0 grid place-items-center text-secondary">
          <Icon name="image" />
        </span>
      )}
    </span>
  );
}

// How many pictures come from the server at the same time. A browser has six lines to it, so while a photo storage
// is slow the others are free for what the app itself asks.
const atOnce = 3;
let coming = 0;
const waiting: (() => void)[] = [];

// Has the image load when it is its turn. What it gives back ends that, also on the way.
function inTurn(image: HTMLImageElement, src: string): () => void {
  let loads = false;
  const start = () => {
    loads = true;
    coming++;
    image.addEventListener('load', end);
    image.addEventListener('error', end);
    image.src = src;
  };
  const end = () => {
    if (!loads) return;
    loads = false;
    coming--;
    waiting.shift()?.();
  };
  if (coming < atOnce) start();
  else waiting.push(start);
  return () => {
    const place = waiting.indexOf(start);
    if (place >= 0) waiting.splice(place, 1);
    image.removeAttribute('src');
    end();
  };
}

// A picture in memory is there at once. A new address gets a new element, so that none is left without one.
export const Picture = ({ src, ...props }: ComponentProps<'img'> & { src: string }) => (src.startsWith('blob:') ? <img src={src} {...props} /> : <FromServer key={src} src={src} {...props} />);

function FromServer({ src, ...props }: ComponentProps<'img'> & { src: string }) {
  const image = useRef<HTMLImageElement>(null);
  useEffect(() => inTurn(image.current!, src), [src]);
  return <img ref={image} {...props} />;
}
