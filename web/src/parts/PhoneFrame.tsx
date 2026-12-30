import type { ReactNode } from 'react';
import { Link, NavLink } from 'react-router';
import type { May } from '../api/types';
import { may } from '../companies';
import { useSession } from '../session';
import { CompanyMark } from './CompanyMark';
import { Icon, type IconName } from './Icon';
import { MessageButton } from './MessageLine';
import { NewVersion } from './NewVersion';
import { PhoneFull } from './PhoneFull';
import { BackLink } from './Screen';

// Only screens that exist are here.
const tabs: { to: string; label: string; icon: IconName; needs?: May }[] = [
  { to: '/', label: 'Today', icon: 'today' },
  { to: '/audits', label: 'Audits', icon: 'checklist' },
  { to: '/actions', label: 'Actions', icon: 'flag' },
  { to: '/insights', label: 'Insights', icon: 'overview', needs: 'see_results' },
];

// back is for a screen that is not a tab. aside is beside the title, top is under it, and footer is always in view
// above the tabs.
type Props = { title: string; back?: { to: string; label: string }; detail?: string; aside?: ReactNode; top?: ReactNode; footer?: ReactNode; children: ReactNode };

export function PhoneFrame({ title, back, detail, aside, top, footer, children }: Props) {
  const { company, me } = useSession();
  return (
    <div className="flex h-dvh flex-col">
      <title>{`${title}, ${company.name}`}</title>
      {back ? (
        <header className="flex min-h-16 shrink-0 items-center gap-1 border-b border-hairline bg-surface pr-4 pl-1">
          <BackLink {...back} />
          <h1 className="text-title font-semibold">{title}</h1>
        </header>
      ) : (
        <header className="shrink-0 border-b border-hairline bg-surface px-4 pt-1 pb-3">
          <div className="flex min-h-12 items-center gap-3">
            <CompanyMark name={company.name} logoId={company.logoId} />
            <span className="min-w-0 flex-1 truncate font-semibold">{company.name}</span>
            <MessageButton />
            <Link to="/settings" aria-label="Settings" className="-mr-3 grid size-12 shrink-0 place-items-center rounded-control text-secondary">
              <Icon name="settings" />
            </Link>
          </div>
          <div className="flex items-baseline justify-between gap-4 pt-1">
            <h1 className="text-title font-semibold">{title}</h1>
            {detail && <span className="text-small text-secondary">{detail}</span>}
            {aside}
          </div>
          {top && <div className="pt-1">{top}</div>}
        </header>
      )}
      <main className="min-h-0 flex-1 overflow-y-auto">{children}</main>
      <NewVersion />
      <PhoneFull />
      {footer && <div className="shrink-0 border-t border-hairline bg-surface px-4 py-3">{footer}</div>}
      <nav aria-label="Main" className="grid shrink-0 auto-cols-[minmax(max-content,1fr)] grid-flow-col border-t border-hairline bg-surface pb-[env(safe-area-inset-bottom)] max-[18rem]:auto-cols-auto">
        {tabs.filter(({ needs }) => !needs || may(me, needs)).map((tab) => (
          <NavLink
            key={tab.to}
            to={tab.to}
            end
            className="flex h-16 flex-col items-center justify-center gap-1 text-small font-medium text-secondary aria-[current=page]:font-semibold aria-[current=page]:text-link"
          >
            <Icon name={tab.icon} />
            {tab.label}
          </NavLink>
        ))}
      </nav>
    </div>
  );
}
