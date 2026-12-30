import { useState } from 'react';
import { Navigate } from 'react-router';
import type { AuditStatus } from '../api/types';
import { may } from '../companies';
import { useConnection } from '../connection';
import { AuditRows } from '../parts/AuditRows';
import { Button } from '../parts/Button';
import { Choice } from '../parts/Choice';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { PhoneFrame } from '../parts/PhoneFrame';
import { SearchField } from '../parts/SearchField';
import { useSession } from '../session';
import { filtersOf, foundText, useAudits } from '../useAudits';
import { useWide } from '../useWide';

export function Audits() {
  // A computer has the same list as a table.
  return useWide() ? <Navigate to="/reports" replace /> : <List />;
}

function List() {
  const [query, setQuery] = useState('');
  const [status, setStatus] = useState<AuditStatus | ''>('');
  const { offline } = useConnection();
  const { ready, rows, counts, more } = useAudits({ search: query, status });
  // Those about approving take no room while there are none.
  const filters = filtersOf(counts).filter(({ value, count }) => count > 0 || value === status || (value !== 'waiting' && value !== 'sent_back'));
  return (
    <PhoneFrame
      title="Audits"
      aside={
        may(useSession().me, 'do_audits') && (
          <LinkButton to="/start" className="-my-2 self-center pr-4 pl-3">
            <Icon name="plus" />
            Start audit
          </LinkButton>
        )
      }
      top={
        <div className="flex flex-col gap-2 pt-4">
          <SearchField label="Search checklist, site or person" value={query} onChange={setQuery} />
          <div role="group" aria-label="Show" className="grid grid-cols-2 gap-2">
            {filters.map(({ value, name, count }) => (
              <Choice key={value} chosen={status === value} onChoose={() => setStatus(value)}>
                <span className="flex-1 text-left">{name}</span>
                <span className="font-semibold">{count}</span>
              </Choice>
            ))}
          </div>
        </div>
      }
    >
      <div className="border-b border-hairline bg-surface">
        <AuditRows rows={rows} />
        {ready && rows.length === 0 && (
          <p className="px-4 py-6 text-secondary">{query || status ? 'No audits match. Clear the search or the filter.' : 'No audits yet.'}</p>
        )}
      </div>
      <div className="flex flex-col gap-2 px-4 pt-3 pb-4">
        {more && (
          <Button look="secondary" onClick={more}>
            Show older
          </Button>
        )}
        <p aria-live="polite" className="text-small text-secondary">
          {ready && foundText(counts, status)}
          {offline && '. Offline, so there may be more'}
        </p>
      </div>
    </PhoneFrame>
  );
}
