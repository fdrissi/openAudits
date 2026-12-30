import type { LocalAudit } from '../store/db';

// Above an audit that was sent back: who did that and why, and whether it was changed on another phone since.
export function SentBack({ audit: { approval, changedAt } }: { audit: LocalAudit }) {
  if (!approval && !changedAt) return null;
  return (
    <div role="note" aria-label="Sent back" className="flex flex-col gap-1 border-b border-hairline bg-tint px-4 py-3 text-small">
      {approval && (
        <>
          <p className="font-semibold">{`Sent back by ${approval.byName}`}</p>
          <p className="break-words whitespace-pre-line">{approval.comment}</p>
        </>
      )}
      {changedAt && <p className="font-semibold text-fail">This audit was changed on another phone. Check it and sign it again.</p>}
    </div>
  );
}
