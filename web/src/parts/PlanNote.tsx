import type { AuditPlan } from '../api/types';
import { alsoText, apartText, clockText } from '../planned';
import { useSession } from '../session';

type Props = { auditId: string; plan: AuditPlan | undefined; occurrenceId?: string; open: boolean };

// Above an audit: what the person should know about its place in the schedule, or nothing.
export function PlanNote({ auditId, plan, occurrenceId = plan?.occurrenceId, open }: Props) {
  const { occurrences } = useSession();
  // The first one hears of the others with the start-up data.
  const also = plan?.alsoStarted ?? occurrences.find(({ id, auditId: holds }) => id === occurrenceId && holds === auditId)?.alsoStarted ?? [];
  const lines = [
    plan?.apart && `${apartText(plan)} This audit is kept, but it does not count for the schedule.${open ? ' You can finish it, or remove it.' : ''}`,
    !plan?.apart && also.length > 0 && `${alsoText(also)} This audit is the one that counts for the schedule.`,
    plan?.clockOff && clockText(plan.clockOff),
  ].filter(Boolean);
  if (lines.length === 0) return null;
  return (
    <div role="note" aria-label="About this audit" className="flex flex-col gap-1 border-b border-hairline bg-tint px-4 py-3 text-small">
      {lines.map((line) => (
        <p key={String(line)} className="break-words">
          {line}
        </p>
      ))}
    </div>
  );
}
