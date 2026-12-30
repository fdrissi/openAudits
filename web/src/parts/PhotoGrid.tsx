import { useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type Ref } from 'react';
import { dayText } from '../dates';
import { gridOf, groupsOf, placeOf, rowsIn, type Group, type Shown } from '../photos';
import { Tick } from './Picked';
import { Photo } from './Picture';
import { PhotoAnswer } from './PhotoViewer';

export type GridHandle = { show: (id: string) => void };

type Props = {
  ref: Ref<GridHandle>;
  photos: Shown[];
  picked: ReadonlySet<string>;
  // False while nothing can be downloaded.
  picks: boolean;
  onPick: (id: string, on: boolean) => void;
  onOpen: (id: string) => void;
  // When the last ones are close.
  onNearEnd: () => void;
};

// The photos small, by site and day. However many there are, only the ones on the screen and a screen before and after
// it are in the page.
export function PhotoGrid({ ref, photos, picked, picks, onPick, onOpen, onNearEnd }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ width: 0, rem: 16 });
  const [{ from, to }, setRange] = useState({ from: 0, to: 0 });
  // The photo that gets the focus as soon as it is there.
  const next = useRef('');
  const grid = useMemo(() => gridOf(groupsOf(photos), size.width, size.rem), [photos, size]);

  useLayoutEffect(() => {
    const measure = () => setSize({ width: box.current!.clientWidth, rem: parseFloat(getComputedStyle(document.documentElement).fontSize) });
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(box.current!);
    // Larger letters make the page higher, also where the box stays as wide as it is.
    observer.observe(document.documentElement);
    return () => observer.disconnect();
  }, []);

  const step = grid.tile;
  const look = () => {
    // In whole rows, so that most of the scrolling changes nothing.
    const top = Math.floor(-box.current!.getBoundingClientRect().top / step) * step;
    const next = { from: top - innerHeight, to: top + step + 2 * innerHeight };
    setRange((range) => (range.from === next.from && range.to === next.to ? range : next));
  };
  useLayoutEffect(look, [grid]);
  useEffect(() => {
    addEventListener('scroll', look, { passive: true });
    addEventListener('resize', look);
    return () => {
      removeEventListener('scroll', look);
      removeEventListener('resize', look);
    };
  }, [step]);

  const nearEnd = size.width > 0 && to + innerHeight >= grid.height;
  useEffect(() => {
    if (nearEnd) onNearEnd();
  });

  const idOf = (id: string) => `photo-${id}`;
  const focus = () => {
    const tile = next.current && document.getElementById(idOf(next.current));
    if (!tile) return;
    tile.focus({ preventScroll: true });
    next.current = '';
  };
  useLayoutEffect(focus);
  useImperativeHandle(ref, () => ({
    // Brings a photo back into view, such as the last one that was open.
    show(id) {
      const place = placeOf(grid, id);
      if (!place) return;
      const top = box.current!.getBoundingClientRect().top;
      if (top + place.top < 80 || top + place.bottom > innerHeight) scrollTo({ top: scrollY + top + place.top - 120 });
      next.current = id;
      look();
      focus();
    },
  }));

  const near = grid.groups.filter(({ top, height }) => top + height > from && top < to);
  return (
    <div ref={box} className="relative" style={{ height: grid.height }}>
      {near.map((group) => {
        const [first, end] = rowsIn(grid, group, from, to);
        return (
          <section key={group.key} aria-label={nameOf(group)} className="absolute inset-x-0" style={{ top: group.top, height: group.height }}>
            <h2 className={`flex gap-x-2 text-section ${grid.large ? 'flex-col' : ''}`}>
              <span className="min-w-0 truncate font-semibold">{group.siteName}</span>
              <span className="shrink-0 text-secondary">{dayText(group.date, true)}</span>
            </h2>
            <ul
              className="absolute inset-x-0 grid gap-4"
              style={{
                top: grid.heading + (first / grid.columns) * (grid.tile + 16),
                gridTemplateColumns: `repeat(${grid.columns}, minmax(0, 1fr))`,
                gridAutoRows: grid.tile,
              }}
            >
              {group.photos.slice(first, end).map((photo) => (
                <Tile
                  key={photo.id}
                  id={idOf(photo.id)}
                  photo={photo}
                  height={grid.picture}
                  picked={picked.has(photo.id)}
                  onPick={picks ? (on) => onPick(photo.id, on) : undefined}
                  onOpen={() => onOpen(photo.id)}
                />
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}

const nameOf = ({ siteName, date }: Group) => `${siteName}, ${dayText(date, true)}`;

type TileProps = { id: string; photo: Shown; height: number; picked: boolean; onPick: ((on: boolean) => void) | undefined; onOpen: () => void };

function Tile({ id, photo, height, picked, onPick, onOpen }: TileProps) {
  const { asked, checklistName, siteName, date } = photo;
  return (
    <li className={`flex flex-col overflow-hidden rounded-panel border bg-surface ${picked ? 'border-edge bg-tint' : 'border-hairline'}`}>
      <button id={id} type="button" onClick={onOpen} className="block w-full rounded-panel text-left text-small -outline-offset-2">
        <span className="block" style={{ height }}>
          <Photo file={photo} src={`/api/files/${photo.id}/thumb`} label="Photo" crop className="size-full" />
        </span>
        <span className="mx-3 mt-2 block h-[3lh]">
          <span className="line-clamp-2 font-semibold wrap-anywhere">{asked.text}</span>
          <span className="block truncate text-secondary">{checklistName}</span>
        </span>
      </button>
      <span className="flex h-12 items-center justify-between gap-2 pl-3">
        <PhotoAnswer photo={photo} className="min-w-0 truncate" />
        {onPick && <Tick label={`Select the photo of ${asked.text}, ${checklistName}, ${siteName}, ${dayText(date)}`} checked={picked} onChange={onPick} />}
      </span>
    </li>
  );
}
