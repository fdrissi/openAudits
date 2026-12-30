import type { CSSProperties } from 'react';

const white = '#ffffff';
const ink = '#1b2430';
const black = '#000000';
const ground = '#f6f7f8';
// The line around controls, made darker: that one has less than 3 to 1 against the ground.
const line = '#808a96';

export type Brand = { brand: string; onBrand: string; link: string; tint: string; edge: string };

// Works out the colours that go with a brand colour, so that text stays readable (4.5 to 1) with any of them.
export function brandColours(colour: string): Brand {
  const brand = /^#[0-9a-f]{6}$/i.test(colour) ? colour.toLowerCase() : '#1f3a5f';
  const tint = mix(brand, white, 0.9);
  const link = [tint, ground].every((behind) => contrast(brand, behind) >= 4.5) ? brand : ink;
  // Black is for a colour from before this was checked. It or white always passes, so one is always found.
  const onBrand = [white, ink, black].find((text) => contrast(text, brand) >= 4.5)!;
  // The line around a button, so that it can be seen with a very light colour too.
  const edge = [white, ground].every((around) => contrast(brand, around) >= 3) ? brand : line;
  return { brand, onBrand, link, tint, edge };
}

// Says why a colour cannot be the one of a company. internal/validation/colours.go has the same rule.
export function colourProblem(colour: string): string {
  if (!/^#[0-9a-f]{6}$/i.test(colour)) return 'Use a hex colour, like #1F3A5F.';
  if (Math.max(contrast(white, colour), contrast(ink, colour)) < 4.5) return 'Text on this colour is hard to read. Choose a darker or a lighter one.';
  return '';
}

export function applyBrand(colour: string): void {
  for (const [name, value] of Object.entries(brandStyle(colour))) document.documentElement.style.setProperty(name, value as string);
}

// For a part of the page that has a colour of its own.
export function brandStyle(colour: string): CSSProperties {
  const { brand, onBrand, link, tint, edge } = brandColours(colour);
  return { '--color-brand': brand, '--color-on-brand': onBrand, '--color-link': link, '--color-tint': tint, '--color-edge': edge } as CSSProperties;
}

export function contrast(a: string, b: string): number {
  const x = luminance(a);
  const y = luminance(b);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

function channels(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16);
  return [n >> 16, (n >> 8) & 255, n & 255];
}

function mix(from: string, to: string, share: number): string {
  const end = channels(to);
  return '#' + channels(from).map((v, i) => Math.round(v + (end[i]! - v) * share).toString(16).padStart(2, '0')).join('');
}

function luminance(hex: string): number {
  const [r, g, b] = channels(hex).map((v) => {
    const c = v / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
