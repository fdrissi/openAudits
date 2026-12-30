import type { ReactNode } from 'react';

const looks = { plain: 'bg-tint text-ink', problem: 'bg-fail-tint text-fail' };

type Props = { look?: keyof typeof looks; children?: ReactNode };

// Stays in the page while it is empty, so that screen readers read out what appears in it.
export function Notice({ look = 'plain', children }: Props) {
  return (
    <div aria-live="polite" className="contents">
      {children && <p className={`rounded-control px-4 py-3 text-small ${looks[look]}`}>{children}</p>}
    </div>
  );
}
