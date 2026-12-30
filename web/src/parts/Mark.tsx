import { useState } from 'react';

type Props = { name: string; src: string | null; alt?: string | undefined; large?: boolean };

// The logo from an address, or the first letter of the name when there is none or it does not load. alt is for one that has
// no name beside it.
export function Mark({ name, src, alt = '', large = false }: Props) {
  const [failed, setFailed] = useState<string | null>(null);
  if (src && src !== failed) {
    return <img src={src} alt={alt} onError={() => setFailed(src)} className={`shrink-0 rounded-mark object-contain ${large ? 'h-12 max-w-48' : 'h-7 max-w-24'}`} />;
  }
  if (!name.trim()) return null;
  return (
    <span aria-hidden="true" className="grid size-[1.75rem] shrink-0 place-items-center rounded-mark border border-edge bg-brand font-semibold text-on-brand">
      {name.trim().charAt(0).toUpperCase()}
    </span>
  );
}
