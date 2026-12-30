import { useEffect, useRef } from 'react';
import { NavLink } from 'react-router';
import type { May } from '../api/types';
import { may } from '../companies';
import { useSession } from '../session';

// needs is for one that not everybody has access to.
export type Page = { to: string; label: string; needs?: May[] };

// The pages that belong together, one tap from each other.
export function PageTabs({ label, pages }: { label: string; pages: Page[] }) {
  const { me } = useSession();
  const row = useRef<HTMLElement>(null);
  // On a phone the one that is open can stand outside the screen.
  useEffect(() => void row.current!.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' }), []);
  return (
    <nav ref={row} aria-label={label} className="-mx-1 flex gap-2 overflow-x-auto p-1">
      {pages.filter(({ needs = [] }) => may(me, ...needs)).map(({ to, label }) => (
        <NavLink
          key={to}
          to={to}
          end
          className="flex min-h-12 shrink-0 items-center rounded-control border border-control bg-surface px-3 font-medium aria-[current=page]:border-link aria-[current=page]:bg-tint aria-[current=page]:text-link"
        >
          {label}
        </NavLink>
      ))}
    </nav>
  );
}
