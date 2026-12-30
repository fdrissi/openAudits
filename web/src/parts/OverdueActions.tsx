import { may } from '../companies';
import { useSession } from '../session';
import { useActions } from '../useActions';
import { useWide } from '../useWide';
import { ActionRows } from './ActionRows';
import { LinkButton } from './LinkButton';
import { Panel } from './Panel';

const shown = 3;

// The actions that are over their date, on the first screen. Nothing when there are none.
export function OverdueActions() {
  const { me } = useSession();
  const wide = useWide();
  const { ready, rows, counts, now } = useActions('overdue', !may(me, 'see_all_actions'));
  if (!ready || rows.length === 0) return null;
  const list = <ActionRows rows={rows.slice(0, shown)} now={now} />;
  const all = (
    <LinkButton look="text" to="/actions?show=overdue" className="mx-2">
      {counts.overdue > shown ? `See all ${counts.overdue.toLocaleString('en-GB')} overdue` : 'See all actions'}
    </LinkButton>
  );
  if (wide) {
    return (
      <Panel aria-labelledby="overdue">
        <h2 id="overdue" className="border-b border-hairline px-4 py-3 text-section font-semibold">
          Overdue actions
        </h2>
        {list}
        <div className="border-t border-hairline py-1">{all}</div>
      </Panel>
    );
  }
  return (
    <section aria-labelledby="overdue">
      <h2 id="overdue" className="px-4 pt-6 pb-2 text-section font-semibold">
        Overdue actions
      </h2>
      <div className="border-y border-hairline bg-surface">
        {list}
        <div className="border-t border-hairline py-1">{all}</div>
      </div>
    </section>
  );
}
