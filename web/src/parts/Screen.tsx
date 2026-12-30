import { Link } from 'react-router';
import { useSession } from '../session';
import { Icon, type IconName } from './Icon';
import { Page, type PageProps } from './Page';

type Props = Omit<PageProps, 'start' | 'windowTitle'> & { back: { to: string; label: string; icon?: IconName } };

// One step of an audit, or one action, with the way back.
export function Screen({ back, title, ...page }: Props) {
  const { company } = useSession();
  return <Page title={title} windowTitle={`${title}, ${company.name}`} start={<BackLink {...back} />} {...page} />;
}

export function BackLink({ to, label, icon = 'back' }: Props['back']) {
  return (
    <Link to={to} aria-label={label} className="grid size-12 shrink-0 place-items-center rounded-control">
      <Icon name={icon} />
    </Link>
  );
}
