import { ApiError, unreachable } from './api/client';

// Handing a file over to the person: to the share sheet of a phone that has one for it, or as a download.

export function sharesFiles(file: File): boolean {
  return matchMedia('(pointer: coarse)').matches && Boolean(navigator.canShare?.({ files: [file] }));
}

// Has to follow a tap at once. Returns false when the phone could not do it. Closing the share sheet, or tapping
// twice, is not that.
export async function share(file: File): Promise<boolean> {
  try {
    await navigator.share({ files: [file] });
    return true;
  } catch (error) {
    return ['AbortError', 'InvalidStateError'].includes((error as DOMException).name);
  }
}

// Leaves the person on the screen they are on. The name is for a file from the phone: the server names its own.
export function download(address: string, name = ''): void {
  const link = document.createElement('a');
  link.href = address;
  link.download = name;
  link.click();
}

export function downloadFile(file: File): void {
  const address = URL.createObjectURL(file);
  download(address, file.name);
  // The browser reads it after the click.
  setTimeout(() => URL.revokeObjectURL(address), 60_000);
}

// The file that a response brings, with the name that the server gave it.
export async function fileOf(response: Response, otherName: string): Promise<File> {
  try {
    const bytes = await response.blob();
    return new File([bytes], nameIn(response.headers.get('Content-Disposition') ?? '') || otherName, { type: bytes.type });
  } catch {
    throw new ApiError(0, unreachable);
  }
}

export function nameIn(disposition: string): string {
  const encoded = /filename\*=utf-8''([^;]+)/i.exec(disposition)?.[1];
  if (encoded) return decodeURIComponent(encoded);
  const [, quoted, plain] = /filename=(?:"((?:[^"\\]|\\.)*)"|([^;]+))/i.exec(disposition) ?? [];
  return quoted?.replace(/\\(.)/g, '$1') ?? plain?.trim() ?? '';
}
