import type { PhotoList, PhotoRow, Question } from './api/types';

// The photos of the reports, by site and day, and where each is on the page. Only the ones near the screen are drawn,
// so the place of each has to be known without drawing it: every tile is as high as the others.

export const gap = 16;
// Narrower than this there are fewer beside each other, but never fewer than two, or than one with large text.
const narrowest = 10.625; // rem

// A photo with the question that it is of, as it was worded then.
export type Shown = PhotoRow & { asked: Question };

export const shownIn = ({ photos, questions }: PhotoList): Shown[] => photos.map((photo) => ({ ...photo, asked: questions[photo.question]! }));

export type Group = { key: string; siteName: string; date: string; photos: Shown[] };

// They come by day and site from the server, so a group is never in two places.
export function groupsOf(photos: Shown[]): Group[] {
  const groups: Group[] = [];
  for (const photo of photos) {
    const key = `${photo.date} ${photo.siteId}`;
    if (groups.at(-1)?.key !== key) groups.push({ key, siteName: photo.siteName, date: photo.date, photos: [] });
    groups.at(-1)!.photos.push(photo);
  }
  return groups;
}

export type Placed = Group & { top: number; height: number };
export type Grid = { large: boolean; columns: number; picture: number; tile: number; heading: number; groups: Placed[]; height: number };

// The places on a page of a width. rem is how large the person has the letters.
export function gridOf(groups: Group[], width: number, rem: number): Grid {
  const large = width > 0 && width < 16 * rem;
  const columns = Math.max(large ? 1 : 2, Math.floor((width + gap) / (narrowest * rem + gap)));
  const picture = Math.round((((width - gap * (columns - 1)) / columns) * 3) / 4);
  // Under the picture two lines for the question, one for the checklist, and the row with the answer and the tick.
  const tile = picture + Math.ceil(3.75 * rem) + 60;
  // The site and the day, below each other when there is no room for both. The longest day is 12.4 rem wide, and takes
  // two lines where that is too much.
  const lines = !large ? 1 : width < 12.5 * rem ? 3 : 2;
  const heading = Math.ceil(lines * 1.5 * rem) + 12;
  let top = 0;
  const placed = groups.map((group) => {
    const height = heading + Math.ceil(group.photos.length / columns) * (tile + gap);
    const at = { ...group, top, height };
    top += height + gap;
    return at;
  });
  return { large, columns, picture, tile, heading, groups: placed, height: Math.max(0, top - gap) };
}

// The rows of a group between two places on the page, as the numbers of their first photo and the one after the last.
export function rowsIn({ columns, tile, heading }: Grid, { top, photos }: Placed, from: number, to: number): [number, number] {
  const row = (at: number) => Math.floor((at - top - heading) / (tile + gap));
  const first = Math.max(0, row(from)) * columns;
  return [Math.min(first, photos.length), Math.max(0, Math.min(photos.length, (row(to) + 1) * columns))];
}

// Where on the page a photo is.
export function placeOf(grid: Grid, id: string): { top: number; bottom: number } | null {
  for (const group of grid.groups) {
    const i = group.photos.findIndex((photo) => photo.id === id);
    if (i < 0) continue;
    const top = group.top + grid.heading + Math.floor(i / grid.columns) * (grid.tile + gap);
    return { top, bottom: top + grid.tile };
  }
  return null;
}
