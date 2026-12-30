import { useEffect, useMemo, useState, type ComponentProps } from 'react';
import { ApiError, request } from '../api/client';
import type { AuditList, AuditReport, Checklist, ReportDesign, Site } from '../api/types';
import { companyFor } from '../companies';
import { dayText } from '../dates';
import { sampleReport } from '../sample';
import { useSession } from '../session';
import { fromServer } from './FromServer';
import { LogoMark } from './LogoField';
import { Photo } from './Picture';
import { ReportDocument, type Logo, type Picture } from './ReportDocument';

type Props = {
  checklist: Checklist;
  design: ReportDesign;
  // The logos that were chosen just now, by their id.
  chosen: Record<string, ArrayBuffer>;
};

// The newest finished audit of a checklist. null when there is none, or none that this person may see.
async function newest(checklist: string): Promise<AuditReport | null> {
  const { audits } = await request<AuditList>('GET', `/api/audits?${new URLSearchParams({ checklist, status: 'finished' })}`);
  return audits[0] ? request<AuditReport>('GET', `/api/audits/${audits[0].id}`) : null;
}

const SamplePhoto = ({ copy: _, ...rest }: ComponentProps<Picture>) => <Photo {...rest} src={null} />;

// The report as this design makes it, with the same component that shows every report and prints it.
export function ReportPreview({ checklist, design, chosen }: Props) {
  const session = useSession();
  // The answer for the checklist that was asked about last.
  const [found, setFound] = useState<{ checklist: string; report: AuditReport | null } | null>(null);

  useEffect(() => {
    let late = false;
    newest(checklist.id)
      .catch((error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        return null;
      })
      .then((report) => {
        if (!late) setFound({ checklist: checklist.id, report });
      });
    return () => {
      late = true;
    };
  }, [checklist.id]);

  const Logo = useMemo<Logo>(() => ({ id, ...rest }) => <LogoMark logo={{ id, bytes: chosen[id] ?? null }} {...rest} large />, [chosen]);
  const { me, sites } = session;
  const sample = useMemo(() => {
    const site: Site = sites[0] ?? { id: '', name: 'Example site', code: '', address: '', postcode: '', latitude: null, longitude: null, timeZone: me.timeZone };
    return sampleReport(checklist, companyFor(session, site), site, { id: me.id, name: `${me.firstName} ${me.lastName}`.trim(), jobTitle: me.jobTitle }, new Date());
  }, [checklist, session]);

  const settled = found?.checklist === checklist.id;
  const real = settled ? found.report : null;
  const { changes: _, ...report } = real ?? sample;
  return (
    <section aria-labelledby="preview" className="flex flex-col gap-3 lg:sticky lg:top-6">
      <div>
        <h2 id="preview" className="text-section font-semibold">
          Preview
        </h2>
        <p className="text-small text-secondary">
          {!settled
            ? 'Loading'
            : real
              ? `With the latest finished audit: ${real.site.name}, ${dayText(real.date, true)}.`
              : 'With example answers, because there is no finished audit of this checklist yet.'}
        </p>
      </div>
      {settled && (
        <div tabIndex={0} role="group" aria-label="Report preview" className="overflow-y-auto rounded-panel border border-hairline bg-surface lg:max-h-[calc(100dvh-112px)]">
          <ReportDocument report={{ ...report, design }} Logo={Logo} Picture={real ? fromServer('/api/files').Picture : SamplePhoto} />
        </div>
      )}
    </section>
  );
}
