import { useObjectUrl } from '../objectUrl';
import { store } from '../store/db';
import { useLive } from '../store/live';
import { Mark } from './Mark';

type Props = { name: string; logoId?: string | undefined; alt?: string; large?: boolean };

// The logo of the company, or the first letter of its name. It stands beside the name, so it says nothing without an alt.
export function CompanyMark({ logoId, ...rest }: Props) {
  return logoId ? <Kept key={logoId} logoId={logoId} {...rest} /> : <Mark src={null} {...rest} />;
}

// The same for a report.
export const ReportLogo = ({ id, ...rest }: { id: string; name: string; alt?: string }) => <CompanyMark logoId={id} {...rest} large />;

// The logo is kept on this phone. Until it is here it comes from the server.
function Kept({ logoId, ...rest }: Props & { logoId: string }) {
  const bytes = useLive(`logo ${logoId}`, async () => (await store().pictures.get(logoId))?.bytes ?? null);
  const url = useObjectUrl(bytes);
  if (bytes === undefined || (bytes && !url)) return <span className={rest.large ? 'h-12' : 'size-7'} />;
  return <Mark src={bytes ? url : `/api/logos/${logoId}`} {...rest} />;
}
