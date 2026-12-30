import { expect, test } from 'vitest';
import { base64, headersOf, take } from './upload';

test('takes a file with its sum, and says what is wrong with one that is too large', async () => {
  const chosen = await take(new File(['Question\nDoors?'], 'Café round.csv'));
  expect(new TextDecoder().decode(chosen.bytes)).toBe('Question\nDoors?');
  expect(headersOf(chosen)).toEqual({ 'X-Content-Sha256': chosen.sha256, 'X-File-Name': 'Caf%C3%A9%20round.csv' });
  expect(chosen.sha256).toMatch(/^[0-9a-f]{64}$/);
  const large = take(new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'large.csv'));
  await expect(large).rejects.toMatchObject({ detail: { fields: { file: 'This file is too large. It can be up to 5 MB.' } } });
});

test.each([0, 1, 2, 3, 0x8000, 0x8000 * 2 + 1])('writes %d bytes as base64', (size) => {
  const bytes = Uint8Array.from({ length: size }, (_, i) => (i * 7) % 256);
  expect(base64(bytes.buffer)).toBe(Buffer.from(bytes).toString('base64'));
});
