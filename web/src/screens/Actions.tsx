import { lazy, Suspense } from 'react';
import { useSearchParams } from 'react-router';
import { onlyOwnText, tabs } from '../actions';
import { may } from '../companies';
import { ActionRows } from '../parts/ActionRows';
import { Button } from '../parts/Button';
import { Choice } from '../parts/Choice';
import { PhoneFrame } from '../parts/PhoneFrame';
import { useSession } from '../session';
import { useActions } from '../useActions';
import { useWide } from '../useWide';

const WebActions = lazy(async () => ({ default: (await import('./WebActions')).WebActions }));

// The actions of finished audits.
export function Actions() {
  return useWide() ? (
    <Suspense>
      <WebActions />
    </Suspense>
  ) : (
    <List />
  );
}

// By how they stand. The choices are in the address, so that the way back from an action leads to the same list.
function List() {
  const { me } = useSession();
  const [search, setSearch] = useSearchParams();
  const mayAll = may(me, 'see_all_actions');
  const mine = !mayAll || search.get('of') === 'me';
  const tab = tabs.find(({ tab }) => tab === search.get('show'))?.tab ?? 'overdue';
  const { ready, rows, counts, more, onlyOwn, now } = useActions(tab, mine);

  const choose = (next: { show?: string; of?: string }) => setSearch({ show: tab, ...(mine && mayAll && { of: 'me' }), ...next }, { replace: true, preventScrollReset: true });

  const filters = (
    <div className="flex flex-col gap-2">
      {mayAll && (
        <div role="group" aria-label="Whose actions" className="grid grid-cols-2 gap-2">
          <Choice chosen={!mine} onChoose={() => setSearch({ show: tab }, { replace: true })}>
            Everyone's
          </Choice>
          <Choice chosen={mine} onChoose={() => choose({ of: 'me' })}>
            Mine
          </Choice>
        </div>
      )}
      <div role="group" aria-label="Show" className="grid grid-cols-2 gap-2">
        {tabs.map(({ tab: value, name }) => (
          <Choice key={value} chosen={tab === value} onChoose={() => choose({ show: value })}>
            <span className="flex-1 text-left">{name}</span>
            <span className="font-semibold">{counts[value].toLocaleString('en-GB')}</span>
          </Choice>
        ))}
      </div>
    </div>
  );
  return (
    <PhoneFrame title="Actions" top={<div className="pt-3">{filters}</div>}>
      <div className="border-b border-hairline bg-surface">
        <ActionRows key={tab} rows={rows} now={now} search={search.size > 0 ? `?${search}` : ''} />
        {ready && rows.length === 0 && <p className="px-4 py-6 text-secondary">Nothing here right now.</p>}
      </div>
      <div className="flex flex-col gap-2 px-4 pt-3 pb-4">
        {more && (
          <Button look="secondary" onClick={more}>
            Show more
          </Button>
        )}
        <p aria-live="polite" className="text-small text-secondary">
          {onlyOwn && onlyOwnText}
        </p>
      </div>
    </PhoneFrame>
  );
}
