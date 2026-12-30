import { useEffect, useState } from 'react';

// An address for a picture in memory, given back when it is no longer on screen.
export function useObjectUrl(bytes: ArrayBuffer | null | undefined): string | null {
  const [url, setUrl] = useState<string | null>(null);
  useEffect(() => {
    if (!bytes) return setUrl(null);
    const made = URL.createObjectURL(new Blob([bytes], { type: 'image/jpeg' }));
    setUrl(made);
    return () => URL.revokeObjectURL(made);
  }, [bytes]);
  return url;
}
