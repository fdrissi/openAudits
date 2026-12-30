import { useEffect, useState, type ComponentProps, type ReactNode } from 'react';
import type { Counted, PeriodKind, Periods } from '../api/types';
import { edges } from '../edges';
import { notesOf, periodNames, periodsText } from '../results';
import { useSession } from '../session';
import { counted as countOf } from '../setup';
import { Button } from './Button';
import { Choice } from './Choice';
import { EmptyState } from './EmptyState';
import { Icon } from './Icon';
import { LinkButton } from './LinkButton';
import { Panel } from './Panel';
import { TextField } from './TextField';

// What the pages with figures have in common.

type SwitchProps<Id extends string> = { label: string; options: { id: Id; name: string }[]; value: Id; onChange: (id: Id) => void };

export function Switch<Id extends string>({ label, options, value, onChange }: SwitchProps<Id>) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-2">
      {options.map(({ id, name }) => (
        <Choice key={id} chosen={id === value} onChoose={() => onChange(id)}>
          {name}
        </Choice>
      ))}
    </div>
  );
}

export type View = 'chart' | 'table';

export const views: { id: View; name: string }[] = [
  { id: 'chart', name: 'Chart' },
  { id: 'table', name: 'Table' },
];

type PeriodProps = {
  period: PeriodKind;
  from: string;
  to: string;
  // The days on screen, which own dates begin with.
  shown: Periods | undefined;
  choose: (next: Record<string, string>) => void;
};

export function PeriodFields({ period, from, to, shown, choose }: PeriodProps) {
  const options = (Object.keys(periodNames) as PeriodKind[]).map((id) => ({ id, name: periodNames[id].name }));
  return (
    <>
      <Switch label="Period" options={options} value={period} onChange={(period) => choose({ period, from: '', to: '', ...(period === 'dates' && shown?.this) })} />
      {period === 'dates' && (
        <div className="side-by-side gap-2 md:max-w-[22rem] print:hidden">
          <div>
            <TextField label="From" type="date" max={to || undefined} value={from} onChange={(from) => choose({ from })} />
          </div>
          <div>
            <TextField label="To" type="date" min={from || undefined} value={to} error={!inOrder(from, to) ? 'Before the first day.' : undefined} onChange={(to) => choose({ to })} />
          </div>
        </div>
      )}
    </>
  );
}

const inOrder = (from: string, to: string) => !from || !to || from <= to;

// Whether there is a period to ask for. Own dates need both days.
export const isPeriod = ({ period, from, to }: Pick<PeriodProps, 'period' | 'from' | 'to'>) => period !== 'dates' || (from !== '' && to !== '' && inOrder(from, to));

type AboutProps = { periods?: Periods; counted: Counted; filters?: string[]; children?: ReactNode };

// Which days and which audits the figures are of.
export function About({ periods, counted, filters = [], children }: AboutProps) {
  const notes = notesOf(counted, periods);
  return (
    <div className="flex flex-col gap-1">
      {periods && <p className="font-medium">{periodsText(periods)}</p>}
      {children}
      {filters.length > 0 && <p className="hidden print:block">{filters.join('. ')}</p>}
      {notes && <p className="text-small text-secondary">{notes}</p>}
    </div>
  );
}

type PartProps = {
  title: string;
  aside?: ReactNode;
  // Not cut by the end of a printed page, for a short one.
  whole?: boolean;
  children: ReactNode;
};

export function Part({ title, aside, whole = false, children }: PartProps) {
  return (
    <Panel className={`flex flex-col gap-4 p-4 md:p-6 print:border-0 print:p-0 ${whole ? 'print:break-inside-avoid' : ''}`}>
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <h2 className="text-section font-semibold">{title}</h2>
        {aside}
      </div>
      {children}
    </Panel>
  );
}

const step = 100;

type MoreProps = {
  shown: number;
  all: number;
  // How many come with each press when there are more than a few.
  by?: number;
  onMore: (rows: number) => void;
};

export function ShowMore({ shown, all, by = step, onMore }: MoreProps) {
  if (shown >= all) return null;
  return (
    <>
      <Button look="secondary" className="self-start" onClick={() => onMore(all - shown <= by ? all : shown + by)}>
        {all - shown <= by ? `Show all ${all.toLocaleString('en-GB')}` : `Show ${by} more`}
      </Button>
      <p className="text-small text-secondary">{`${shown.toLocaleString('en-GB')} of ${all.toLocaleString('en-GB')} shown`}</p>
    </>
  );
}

// Instead of figures that did not load, or nothing yet.
export function NoFigures({ problem, onAgain }: { problem: string; onAgain: () => void }) {
  if (!problem) return null;
  return (
    <EmptyState title="The figures did not load" action={<Button onClick={onAgain}>Try again</Button>}>
      {problem}
    </EmptyState>
  );
}

// Prints the page as it is, with what it is at the foot of each sheet.
export function PrintButton({ name, disabled }: { name: string; disabled: boolean }) {
  const { company } = useSession();
  useEffect(() => {
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(edges(`${company.name}. ${name}`, ''));
    document.adoptedStyleSheets.push(sheet);
    return () => {
      document.adoptedStyleSheets = document.adoptedStyleSheets.filter((one) => one !== sheet);
    };
  }, [company.name, name]);
  return (
    <Button look="secondary" disabled={disabled} onClick={() => print()}>
      <Icon name="report" />
      Print
    </Button>
  );
}

// How many rows of each list are on screen. It begins anew with other figures.
export function useRowCounts<Name extends string>(key: string, first: Record<Name, number>) {
  const [counts, setCounts] = useState({ key, rows: first });
  const rows = counts.key === key ? counts.rows : first;
  return { rows, show: (name: Name) => (count: number) => setCounts({ key, rows: { ...rows, [name]: count } }) };
}

type PagesProps = { page: number; pages: number; all: number; size: number; shown: number; of: 'site' | 'question'; to: (page: number) => ComponentProps<typeof LinkButton>['to'] };

// The way to the other pages of a list.
export function Pages({ page, pages, all, size, shown, of, to }: PagesProps) {
  if (pages < 2) return null;
  const first = (page - 1) * size + 1;
  return (
    <div className="flex flex-wrap items-center gap-3">
      {page > 1 && (
        <LinkButton look="secondary" className="print:hidden" to={to(page - 1)}>{`Previous ${of}s`}</LinkButton>
      )}
      <span className="text-small text-secondary">{`${first.toLocaleString('en-GB')} to ${(first + shown - 1).toLocaleString('en-GB')} of ${countOf(all, of)}`}</span>
      {page < pages && (
        <LinkButton look="secondary" className="print:hidden" to={to(page + 1)}>{`Next ${of}s`}</LinkButton>
      )}
    </div>
  );
}
