import { expect, test } from 'vitest';
import { gridOf, groupsOf, placeOf, rowsIn, type Shown } from './photos';

const some = (count: number, date: string, siteId: string) => Array.from({ length: count }, (_, i) => ({ id: `${siteId}-${date}-${i}`, date, siteId, siteName: `Site ${siteId}` }) as Shown);

test('the photos are grouped by day and site', () => {
  expect(groupsOf([])).toEqual([]);
  const groups = groupsOf([...some(2, '2027-01-12', 'a'), ...some(1, '2027-01-12', 'b'), ...some(3, '2027-01-11', 'a')]);
  expect(groups.map(({ siteName, date, photos }) => [siteName, date, photos.length])).toEqual([
    ['Site a', '2027-01-12', 2],
    ['Site b', '2027-01-12', 1],
    ['Site a', '2027-01-11', 3],
  ]);
});

test('there are two beside each other on a phone and more on a wide page', () => {
  expect([288, 358, 640, 1008].map((width) => gridOf([], width, 16).columns)).toEqual([2, 2, 3, 5]);
  expect(gridOf([], 358, 16)).toEqual({ large: false, columns: 2, picture: 128, tile: 248, heading: 36, groups: [], height: 0 });
  // Larger letters need more room.
  expect(gridOf([], 640, 24)).toMatchObject({ columns: 2, tile: 384, heading: 48 });
  // On a phone there is one beside each other then, and the day is below the site.
  expect(gridOf([], 358, 24)).toMatchObject({ large: true, columns: 1, tile: 419, heading: 84 });
  // With the largest the day itself takes two lines.
  expect(gridOf([], 358, 32)).toMatchObject({ large: true, columns: 1, heading: 156 });
});

test('each group begins where the one before ends', () => {
  const grid = gridOf(groupsOf([...some(3, '2027-01-12', 'a'), ...some(1, '2027-01-11', 'a')]), 358, 16);
  expect(grid.groups.map(({ top, height }) => [top, height])).toEqual([
    [0, 36 + 2 * 264],
    [580, 36 + 264],
  ]);
  expect(grid.height).toBe(880);
  expect(placeOf(grid, 'a-2027-01-12-2')).toEqual({ top: 300, bottom: 548 });
  expect(placeOf(grid, 'a-2027-01-11-0')).toEqual({ top: 616, bottom: 864 });
  expect(placeOf(grid, 'gone')).toBeNull();
});

test('only the rows near the screen are drawn', () => {
  const grid = gridOf(groupsOf(some(101, '2027-01-12', 'a')), 358, 16);
  const group = grid.groups[0]!;
  expect(rowsIn(grid, group, -500, 500)).toEqual([0, 4]);
  // The first row ends at 36 + 264.
  expect(rowsIn(grid, group, 299, 400)).toEqual([0, 4]);
  expect(rowsIn(grid, group, 300, 400)).toEqual([2, 4]);
  expect(rowsIn(grid, group, 13_000, 99_999)).toEqual([98, 101]);
  // Rows that are before or after it.
  expect(rowsIn(grid, group, 99_000, 99_999)).toEqual([101, 101]);
  expect(rowsIn(grid, group, -900, -500)[1]).toBe(0);
});
