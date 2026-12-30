import type { ReactNode } from 'react';

type Props = { title: ReactNode; children: ReactNode; action?: ReactNode };

export function EmptyState({ title, children, action }: Props) {
  return (
    <div className="flex flex-col items-start gap-4 px-4 py-6">
      <div>
        <div className="font-semibold">{title}</div>
        <p className="mt-1 text-small text-secondary">{children}</p>
      </div>
      {action}
    </div>
  );
}
