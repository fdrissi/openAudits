import type { Me } from '../api/types';

export function Person({ me, className = '' }: { me: Me; className?: string }) {
  return (
    <div className={`min-w-0 ${className}`}>
      <p className="font-semibold break-words">{`${me.firstName} ${me.lastName}`.trim()}</p>
      {me.jobTitle && <p className="text-small text-secondary">{me.jobTitle}</p>}
    </div>
  );
}
