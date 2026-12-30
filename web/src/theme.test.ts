import { expect, it } from 'vitest';
import { brandColours, contrast } from './theme';

it.each(['#1F3A5F', '#FFD400', '#7FB2E5', '#FFFFFF', '#000000', '#C2410C', '#777777'])('keeps text readable with the brand colour %s', (colour) => {
  const { brand, onBrand, link, tint } = brandColours(colour);
  expect(contrast(onBrand, brand)).toBeGreaterThanOrEqual(4.5);
  expect(contrast(link, tint)).toBeGreaterThanOrEqual(4.5);
  expect(contrast(link, '#ffffff')).toBeGreaterThanOrEqual(4.5);
});

it.each([
  ['#FFFFFF', '#808a96'],
  ['#B9C7D3', '#808a96'],
  ['#1F3A5F', '#1f3a5f'],
])('shows where a button with the brand colour %s ends', (colour, want) => {
  const { edge } = brandColours(colour);
  expect(edge).toBe(want);
  expect(contrast(edge, '#ffffff')).toBeGreaterThanOrEqual(3);
  expect(contrast(edge, '#f6f7f8')).toBeGreaterThanOrEqual(3);
});

it('uses the usual colour when the company has none that can be read', () => {
  expect(brandColours('blue').brand).toBe('#1f3a5f');
});
