import { Link } from 'react-router';
import { dayAt, dayText } from '../dates';
import { apartText } from '../planned';
import { useSession } from '../session';
import { isOpen } from '../store/approval';
import { statusNames, type Row } from '../useAudits';
import { askedText, countsText, notFilledIn, restText, scoreText } from '../wording';
import { StatusText } from './StatusText';

export function auditAddress({ id, status, onPhone }: Row): string {
  return onPhone && isOpen({ status }) ? `/audits/${id}` : `/audits/${id}/report`;
}

export function statusText({ status, sending }: Row): string {
  if (sending === 'refused') return 'Could not be sent';
  return sending && status === 'finished' ? 'Waiting to send' : statusNames[status];
}

// The day of an audit, with the year when it is not this one.
export function useAuditDay(): (row: Row) => string {
  const year = dayAt(new Date(), useSession().me.timeZone).slice(0, 4);
  return ({ date }) => dayText(date, !date.startsWith(year));
}

export function AuditRows({ rows }: { rows: Row[] }) {
  return (
    <ul>
      <AuditItems rows={rows} />
    </ul>
  );
}

// The extra fields that the list shows.
export function FieldsLine({ row: { fields = [] }, className }: { row: Row; className: string }) {
  return fields.length > 0 && <span className={`text-small text-secondary ${className}`}>{fields.map(({ label, value }) => `${label}: ${value || notFilledIn}`).join(', ')}</span>;
}

type Back = { id: string; checklistName: string; siteName: string; byName?: string; comment?: string };

// The audits that were sent back, with who did that and why.
export function SentBackItems({ audits }: { audits: Back[] }) {
  return audits.map(({ id, checklistName, siteName, byName, comment }) => (
    <li key={id} className="border-t border-hairline first:border-t-0">
      <Link to={`/audits/${id}`} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 px-4 py-3">
        <span className="font-semibold break-words">{checklistName}</span>
        <StatusText status="fail">{statusNames.sent_back}</StatusText>
        <span className="col-span-2 text-small break-words text-secondary">{siteName}</span>
        <span className="col-span-2 line-clamp-4 text-small break-words whitespace-pre-line">{`${byName}: ${comment}`}</span>
      </Link>
    </li>
  ));
}

// The same as part of a longer list. when says more about the day of an audit than its date, such as when it is due.
export function AuditItems({ rows, when }: { rows: Row[]; when?: (row: Row) => string | undefined }) {
  const day = useAuditDay();
  return (
    <>
      {rows.map((row) => (
        <li key={row.id} className="border-t border-hairline first:border-t-0">
          <Link to={auditAddress(row)} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 px-4 py-3">
            <span className="font-semibold break-words">{row.checklistName}</span>
            <span className="text-right font-semibold tabular-nums">{scoreText(row)}</span>
            <span className="text-small break-words text-secondary">{`${row.siteName}, ${when?.(row) ?? day(row)}`}</span>
            <span className={`text-right text-small ${row.sending === 'refused' ? 'font-semibold text-fail' : 'text-secondary'}`}>{row.status === 'waiting' && row.sending !== 'refused' ? '' : statusText(row)}</span>
            <span className="col-span-2 text-small text-secondary">
              {[row.progress, countsText(row), restText(row.progress ? { ...row, unanswered: 0 } : row)].filter(Boolean).join(', ')}
              {row.critical.length > 0 && (
                <>
                  , <span className="font-semibold whitespace-nowrap text-fail">{`${row.critical.length} critical`}</span>
                </>
              )}
            </span>
            <FieldsLine row={row} className="col-span-2 line-clamp-3 break-words" />
            {row.status === 'waiting' && <span className="col-span-2 text-small font-medium break-words">{askedText(row.askedName)}</span>}
            {row.plan?.apart && <span className="col-span-2 text-small text-secondary">{`Not counted for the schedule. ${apartText(row.plan)}`}</span>}
          </Link>
        </li>
      ))}
    </>
  );
}
