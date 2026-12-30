import type { LeftOut } from '../api/types';
import { reasonsOf } from '../reports';

// The reports or photos that something was not done for, with the reasons.
export function LeftOutList({ title, leftOut, of }: { title: string; leftOut: LeftOut[]; of?: string }) {
  if (leftOut.length === 0) return null;
  return (
    <div className="text-small text-secondary">
      <p>{title}</p>
      <ul className="list-disc pl-5">
        {reasonsOf(leftOut, of).map(({ reason, those }) => (
          <li key={reason} className="wrap-anywhere">{`${those}. ${reason}`}</li>
        ))}
      </ul>
    </div>
  );
}
