import { ApiError } from './api/client';
import { hash } from './scaling';

// A file that was chosen to be read by the server. What was read from it here stays the same until the end, also when
// the file itself changes.
export type Chosen = { name: string; bytes: ArrayBuffer; sha256: string };

const largest = 5 * 1024 * 1024;

// What is wrong with the file is in the detail under "file", as when the server says it.
export async function take(file: File): Promise<Chosen> {
  if (file.size > largest) throw refused('This file is too large. It can be up to 5 MB.');
  let bytes: ArrayBuffer;
  try {
    bytes = await file.arrayBuffer();
  } catch {
    throw refused('This file could not be read. Choose it again.');
  }
  return { name: file.name, bytes, sha256: await hash(bytes) };
}

const refused = (message: string) => new ApiError(422, { code: 'invalid_fields', message, fields: { file: message } });

export const headersOf = ({ name, sha256 }: Chosen) => ({ 'X-Content-Sha256': sha256, 'X-File-Name': encodeURIComponent(name) });

export function base64(bytes: ArrayBuffer): string {
  const all = new Uint8Array(bytes);
  // In pieces, since a function takes only so many arguments.
  const piece = 0x8000;
  let text = '';
  for (let i = 0; i < all.length; i += piece) text += String.fromCharCode(...all.subarray(i, i + piece));
  return btoa(text);
}
