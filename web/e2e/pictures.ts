import type { Page } from '@playwright/test';
import { expect, question } from './app';

const jpeg = (page: Page, draw: string, width: number, height: number) =>
  page
    .evaluate(
      ([draw, width, height]) => {
        const canvas = document.createElement('canvas');
        canvas.width = width;
        canvas.height = height;
        const pen = canvas.getContext('2d', { willReadFrequently: true })!;
        const box = (colour: string, x: number, y: number, w: number, h: number) => {
          pen.fillStyle = colour;
          pen.fillRect(x * width, y * height, w * width, h * height);
        };
        if (draw === 'quarters') {
          box('#f00', 0, 0, 0.5, 0.5);
          box('#0f0', 0.5, 0, 0.5, 0.5);
          box('#00f', 0, 0.5, 0.5, 0.5);
          box('#ff0', 0.5, 0.5, 0.5, 0.5);
        } else {
          // The inside of a fridge, with a display that reads what was asked for.
          box('#c9ced1', 0, 0, 1, 1);
          box('#eef0f0', 0.06, 0.06, 0.88, 0.94);
          for (const y of [0.42, 0.64, 0.86]) box('#9aa3a8', 0.06, y, 0.88, 0.015);
          for (const [colour, x, y, w, h] of [['#b9543f', 0.12, 0.5, 0.16, 0.14], ['#d8b15a', 0.32, 0.53, 0.2, 0.11], ['#6f8f5e', 0.6, 0.48, 0.13, 0.16], ['#5d7f9c', 0.14, 0.71, 0.24, 0.15], ['#a8a29a', 0.5, 0.74, 0.3, 0.12]] as const) box(colour, x, y, w, h);
          box('#23292c', 0.34, 0.13, 0.32, 0.17);
          pen.fillStyle = '#e8f3ee';
          pen.font = `600 ${height * 0.11}px sans-serif`;
          pen.textAlign = 'center';
          pen.fillText(draw, width / 2, height * 0.255);
          // Grain, so that it is as heavy as what a camera makes.
          const pixels = pen.getImageData(0, 0, width, height);
          let seed = 7;
          for (let i = 0; i < pixels.data.length; i += 4) {
            seed = (seed * 1103515245 + 12345) & 0x7fffffff;
            const grain = ((seed >> 16) % 25) - 12;
            for (let c = 0; c < 3; c++) pixels.data[i + c]! += grain;
          }
          pen.putImageData(pixels, 0, 0);
        }
        return canvas.toDataURL('image/jpeg', 0.9).split(',')[1]!;
      },
      [draw, width, height] as const,
    )
    .then((text) => Buffer.from(text, 'base64'));

// A photo of a fridge that shows a temperature.
export const fridge = (page: Page, reading: string, width = 1600, height = 1200) => jpeg(page, reading, width, height);

// A logo: a word on a band of one colour, with nothing behind it.
export const logo = (page: Page, word: string, colour: string, width = 480, height = 160) =>
  page
    .evaluate(
      ([word, colour, width, height]) => {
        const canvas = document.createElement('canvas');
        canvas.width = width;
        canvas.height = height;
        const pen = canvas.getContext('2d')!;
        pen.fillStyle = colour;
        pen.fillRect(0, 0, height, height);
        pen.fillRect(height, height * 0.86, width - height, height * 0.14);
        pen.font = `600 ${height * 0.5}px sans-serif`;
        pen.fillText(word, height * 1.15, height * 0.66, width - height * 1.2);
        return canvas.toDataURL('image/png').split(',')[1]!;
      },
      [word, colour, width, height] as const,
    )
    .then((text) => Buffer.from(text, 'base64'));

// Red and green above blue and yellow, as the camera stores it when the phone is held upright: a viewer has to turn
// it a quarter to the right.
export async function turnedPhoto(page: Page): Promise<Buffer> {
  const photo = await jpeg(page, 'quarters', 1200, 900);
  const exif = Buffer.from('ffe1 0022 457869660000 4d4d002a00000008 0001 0112 0003 00000001 00060000 00000000'.replaceAll(' ', ''), 'hex');
  return Buffer.concat([photo.subarray(0, 2), exif, photo.subarray(2)]);
}

// The colours in the middle of the quarters of a picture on the page: top left, top right, bottom left, bottom right.
export function quarters(page: Page, name: string): Promise<string[]> {
  return page.getByRole('img', { name, exact: true }).evaluate((element) => {
    const image = element instanceof HTMLImageElement ? element : element.querySelector('img')!;
    const canvas = document.createElement('canvas');
    canvas.width = image.naturalWidth;
    canvas.height = image.naturalHeight;
    const pen = canvas.getContext('2d')!;
    pen.drawImage(image, 0, 0);
    return [[1, 1], [3, 1], [1, 3], [3, 3]].map(([x, y]) => {
      const [red, green, blue] = pen.getImageData((canvas.width * x!) / 4, (canvas.height * y!) / 4, 1, 1).data;
      return red! > 128 ? (green! > 128 ? 'yellow' : 'red') : green! > 128 ? 'green' : blue! > 128 ? 'blue' : 'dark';
    });
  });
}

export const turnedUpright = ['blue', 'red', 'yellow', 'green'];

export const photoInput = (page: Page, number: number) => question(page, number).locator('input[type=file]').first();
export const fileInput = (page: Page, number: number) => question(page, number).locator('input[type=file]').last();

// Adds photos to a question, as if they were chosen on the phone, and waits until they show.
export async function addPhotos(page: Page, number: number, ...photos: { name: string; body: Buffer }[]) {
  const shown = question(page, number).getByRole('list', { name: `Photos of question ${number}` }).locator('img');
  const before = await shown.count();
  await photoInput(page, number).setInputFiles(photos.map(({ name, body }) => ({ name, mimeType: 'image/jpeg', buffer: body })));
  await expect(shown).toHaveCount(before + photos.length);
}
