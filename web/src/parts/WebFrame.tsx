import { useState, type ReactNode } from 'react';
import { NavLink } from 'react-router';
import type { May, Me } from '../api/types';
import { may } from '../companies';
import { useSession } from '../session';
import { Button } from './Button';
import { CompanyMark } from './CompanyMark';
import { EmptyState } from './EmptyState';
import { Icon, type IconName } from './Icon';
import { NewVersion } from './NewVersion';
import { Person } from './Person';
import { PhoneFull } from './PhoneFull';
import { SignOut } from './SignOut';

// What a screen needs from the person: permissions, or being the owner. Nothing when everybody can open it.
type Needs = May[] | 'owner';

const has = (me: Me, needs: Needs = []) => (needs === 'owner' ? me.isOwner : may(me, ...needs));

// For what belongs to the whole company.
export const wholeCompany: May[] = ['set_up', 'everywhere'];

// Only screens that exist are here.
const menu: { name: string; links: { to: string; label: string; icon: IconName; needs?: Needs }[] }[] = [
  {
    name: 'Work',
    links: [
      { to: '/', label: 'Today', icon: 'today' },
      { to: '/overview', label: 'Overview', icon: 'overview', needs: ['see_results'] },
      { to: '/reports', label: 'Reports', icon: 'report' },
      { to: '/actions', label: 'Actions', icon: 'flag' },
      { to: '/schedule', label: 'Schedule', icon: 'schedule' },
      { to: '/trends', label: 'Trends', icon: 'trends', needs: ['see_results'] },
    ],
  },
  {
    name: 'Set up',
    links: [
      { to: '/get-started', label: 'Get started', icon: 'pass', needs: wholeCompany },
      { to: '/checklists', label: 'Checklists', icon: 'checklist' },
      { to: '/sites', label: 'Sites', icon: 'site', needs: ['set_up'] },
      { to: '/people', label: 'People', icon: 'people', needs: ['manage_people'] },
      { to: '/rules', label: 'Rules', icon: 'rules', needs: ['set_up'] },
      { to: '/report-design', label: 'Report design', icon: 'design', needs: ['set_up'] },
      { to: '/messages/write', label: 'Messages', icon: 'comment', needs: ['manage_people'] },
      { to: '/photos', label: 'Photos', icon: 'image', needs: ['see_results'] },
      { to: '/branding', label: 'Branding', icon: 'brand', needs: wholeCompany },
      { to: '/settings', label: 'Settings', icon: 'settings' },
      { to: '/connections', label: 'Connections', icon: 'connection', needs: 'owner' },
    ],
  },
];

type Props = { title: string; detail?: string; action?: ReactNode; children: ReactNode };

export function WebFrame({ title, detail, action, children }: Props) {
  const { company, me } = useSession();
  // Counts only at phone width, where the menu is folded away behind its button.
  const [open, setOpen] = useState(false);
  return (
    <div className="web-page min-h-dvh md:flex">
      <title>{`${title}, ${company.name}`}</title>
      <div className="flex shrink-0 flex-col gap-4 border-b border-hairline bg-surface p-4 md:w-[13rem] md:border-r md:border-b-0 print:hidden">
        <div className="flex min-h-12 items-center gap-3 px-2 max-[18rem]:flex-wrap md:flex-wrap md:gap-y-1">
          <CompanyMark name={company.name} logoId={company.logoId} />
          <span className="min-w-0 flex-1 truncate font-semibold max-[18rem]:min-w-[6rem] md:max-w-full md:flex-none">{company.name}</span>
          <Button look="secondary" className="md:hidden" aria-expanded={open} aria-controls="menu" onClick={() => setOpen(!open)}>
            <Icon name="menu" />
            Menu
          </Button>
        </div>
        <div id="menu" className={`flex-col gap-4 md:flex md:flex-1 ${open ? 'flex' : 'hidden'}`}>
          <nav aria-label="Main" className="flex flex-col gap-4">
            {menu.map((group) => (
              <div key={group.name}>
                <h2 className="px-3 pb-1 text-small font-semibold text-secondary">{group.name}</h2>
                {group.links
                  .filter(({ to, needs }) => has(me, needs) && !(me.startPutAway && to === '/get-started'))
                  .map((link) => (
                    <NavLink
                      key={link.to}
                      to={link.to}
                      className="flex min-h-12 items-center gap-3 rounded-control px-3 font-medium text-secondary aria-[current=page]:bg-tint aria-[current=page]:font-semibold aria-[current=page]:text-link"
                    >
                      <Icon name={link.icon} />
                      {link.label}
                    </NavLink>
                  ))}
              </div>
            ))}
          </nav>
          <div className="flex flex-col gap-3 border-t border-hairline pt-4 md:mt-auto">
            <Person me={me} className="px-3" />
            <SignOut />
          </div>
        </div>
      </div>
      {/* An empty live region takes no gap. */}
      <main className="flex min-w-0 flex-1 flex-col gap-6 px-[clamp(16px,2.4vw,32px)] pt-6 pb-8 *:empty:-mb-6 print:p-0">
        <NewVersion />
        <header className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
          <div className="flex flex-wrap items-baseline gap-x-4">
            <h1 className="text-title-web font-semibold">{title}</h1>
            {detail && <span className="text-small text-secondary">{detail}</span>}
          </div>
          {action}
        </header>
        {children}
        <PhoneFull />
      </main>
    </div>
  );
}

// Whom to ask for each kind of screen.
const ask = (needs: Needs) => {
  if (needs === 'owner') return 'Only the owner of the company can open this page.';
  if (needs.includes('everywhere')) return 'This is for the whole company. Ask the owner, or somebody who sets things up for all of it.';
  return `Ask the owner of the company, or somebody who ${needs.some((one) => one === 'manage_people' || one === 'see_results') ? 'manages people' : 'sets things up'}.`;
};

// Shows a screen to those who have what it needs. Nobody else gets anything from the server either. also is what
// somebody without it can do.
export function NeedsAccess({ title, needs, also, children }: { title: string; needs: Needs; also?: string; children: ReactNode }) {
  if (has(useSession().me, needs)) return children;
  return (
    <WebFrame title={title}>
      <EmptyState title="You have no access to this page">{[ask(needs), also].filter(Boolean).join(' ')}</EmptyState>
    </WebFrame>
  );
}
