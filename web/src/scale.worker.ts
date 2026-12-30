import { fit } from './sizes';

export type Scaled = { full: ArrayBuffer; thumb: ArrayBuffer; width: number; height: number };
type Job = { bytes: ArrayBuffer; longest: number; thumb: number };

// Opening a photo of a modern phone takes long enough to hold up a tap, so it happens here, beside the screen.
// A photo that this browser cannot open gives null.
addEventListener('message', async ({ data }: MessageEvent<Job>) => {
  const scaled = await scale(data).catch(() => null);
  postMessage(scaled, { transfer: scaled ? [scaled.full, scaled.thumb] : [] });
});

async function scale({ bytes, longest, thumb }: Job): Promise<Scaled> {
  // The browser turns it upright.
  const photo = await createImageBitmap(new Blob([bytes]));
  try {
    const full = draw(photo, photo.width, photo.height, longest);
    const small = draw(full, full.width, full.height, thumb);
    return { full: await jpeg(full, 0.85), thumb: await jpeg(small, 0.8), width: full.width, height: full.height };
  } finally {
    photo.close();
  }
}

function draw(photo: CanvasImageSource, width: number, height: number, longest: number): OffscreenCanvas {
  const canvas = new OffscreenCanvas(...fit(width, height, longest));
  const pen = canvas.getContext('2d')!;
  // Where the picture is see-through a JPEG would be black.
  pen.fillStyle = '#ffffff';
  pen.fillRect(0, 0, canvas.width, canvas.height);
  pen.imageSmoothingQuality = 'high';
  pen.drawImage(photo, 0, 0, canvas.width, canvas.height);
  return canvas;
}

async function jpeg(canvas: OffscreenCanvas, quality: number): Promise<ArrayBuffer> {
  return (await canvas.convertToBlob({ type: 'image/jpeg', quality })).arrayBuffer();
}
