import type { PhotoQuality } from './api/types';
import type { Scaled } from './scale.worker';

// Makes a photo smaller, upright, and without what a camera writes in it, such as the place. None of this needs the
// store of the phone.

// The longest side of a photo for each setting, and of its small copy.
export const longestSide: Record<PhotoQuality, number> = { small: 1280, standard: 2048, full: 4096 };
export const thumbSide = 320;

export async function hash(bytes: ArrayBuffer): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', bytes);
  return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('');
}

let worker: Worker | null = null;

// Loads the worker, so that it is there when the signal is gone.
export function startWorker(): Worker {
  worker ??= new Worker(new URL('./scale.worker.ts', import.meta.url), { type: 'module' });
  return worker;
}

// Null when this browser cannot open the photo. Only one runs at a time.
export function scale(bytes: ArrayBuffer, longest: number): Promise<Scaled | null> {
  return new Promise((resolve) => {
    const scaler = startWorker();
    scaler.onmessage = ({ data }: MessageEvent<Scaled | null>) => resolve(data);
    scaler.onerror = () => {
      scaler.terminate();
      worker = null;
      resolve(null);
    };
    scaler.postMessage({ bytes, longest, thumb: thumbSide });
  });
}
