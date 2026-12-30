import type { ReactNode } from 'react';
import { Link, type To } from 'react-router';
import type { ComparedRow, QuestionRow } from '../api/types';
import { answersText, averageText, comparedName, percentText, pointsText } from '../results';

// The charts: bars from zero, each with its figure beside it. The bars are pictures of what stands there in words,
// so a screen reader gets the words only.

const thick = 8;

type BarProps = { percent: number | null; look: string };

function Bar({ percent, look }: BarProps) {
  return (
    <svg aria-hidden="true" height={thick} className="w-full">
      <rect width="100%" height={thick} rx="1" className="fill-disabled" />
      {percent !== null && <rect width={`${percent}%`} height={thick} rx="1" className={look} />}
      {/* Where zero is, so that 0% does not look like no figure. */}
      {percent !== null && <rect width="2" height={thick} className={look} />}
    </svg>
  );
}

const nowLook = 'fill-link';
const beforeLook = 'fill-before';

export function Key({ looks }: { looks: { name: string; look: string; hatched?: boolean }[] }) {
  return (
    <p className="flex flex-wrap gap-x-6 gap-y-1 text-small">
      {looks.map(({ name, look, hatched }) => (
        <span key={name} className="flex items-center gap-2">
          <svg aria-hidden="true" width="16" height={thick}>
            <rect width="16" height={thick} rx="1" className={look} />
            {hatched && <Hatched x="0" width="16px" />}
          </svg>
          {name}
        </span>
      ))}
    </p>
  );
}

type ComparedProps = {
  label: string;
  rows: ComparedRow[];
  names: { this: string; before: string };
  // What the figures stand on, such as "3 audits".
  of: (n: number) => string;
  link?: (row: ComparedRow) => To | null;
};

// Two bars for each row: this period, and the one before in grey.
export function ComparedChart({ label, rows, names, of, link }: ComparedProps) {
  const compares = rows.some(({ before }) => before !== null);
  return (
    <div className="flex flex-col gap-3">
      <Key looks={[{ name: names.this, look: nowLook }, ...(compares ? [{ name: names.before, look: beforeLook }] : [])]} />
      <ul aria-label={label}>
        {rows.map((row) => {
          const to = link?.(row);
          const name = comparedName(row);
          return (
            <li key={`${row.checklistId ?? ''} ${row.id}`} className={rowLook}>
              <span className="min-w-0 flex-[1_1_220px]">
                <Named to={to ?? null}>{name}</Named>
                <span className="block text-small text-secondary">{[row.checklistName, of(row.of)].filter(Boolean).join(', ')}</span>
              </span>
              <span className="flex min-w-0 flex-[3_1_260px] flex-col">
                <span className={barLook}>
                  <Bar percent={row.this} look={nowLook} />
                  <span className="font-semibold tabular-nums">
                    <span className="sr-only">{`${names.this} `}</span>
                    {percentText(row.this)}
                  </span>
                </span>
                {compares && (
                  <span className={barLook}>
                    <Bar percent={row.before} look={beforeLook} />
                    <span className="text-small text-secondary tabular-nums">
                      <span className="sr-only">{`${names.before} `}</span>
                      {percentText(row.before)}
                    </span>
                  </span>
                )}
              </span>
              {compares && <span className={`flex-[0_0_9rem] text-small ${row.change === null ? 'text-secondary' : 'font-semibold'}`}>{pointsText(row.change)}</span>}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

// One bar for each row, where there is little room: the period before stands beside it as a figure.
export function ScoreBars({ label, rows }: { label: string; rows: ComparedRow[] }) {
  return (
    <ul aria-label={label}>
      {rows.map((row) => (
        <li key={row.id} className="flex flex-col gap-2 py-2">
          <span className="flex items-baseline justify-between gap-3">
            <span className="min-w-0 wrap-anywhere">{comparedName(row)}</span>
            <span className="shrink-0 font-semibold tabular-nums">
              {averageText({ audits: row.of, score: row.this })}
              {row.before !== null && <span className="pl-2 text-small font-normal text-secondary">{`was ${row.before}%`}</span>}
            </span>
          </span>
          <Bar percent={row.this} look={nowLook} />
        </li>
      ))}
    </ul>
  );
}

const rowLook = 'flex break-inside-avoid flex-wrap items-center gap-x-6 gap-y-2 border-t border-hairline py-3';
const barLook = 'grid grid-cols-[minmax(0,1fr)_3.25rem] items-center gap-2 leading-[1.25rem]';

function Named({ to, children }: { to: To | null; children: ReactNode }) {
  const look = 'block font-semibold wrap-anywhere';
  return to ? (
    <Link to={to} className={`${look} text-link`}>
      {children}
    </Link>
  ) : (
    <span className={look}>{children}</span>
  );
}

const gap = 2;
const answers = [
  { key: 'passed', name: 'Passed', look: 'fill-pass' },
  { key: 'failed', name: 'Failed', look: 'fill-fail', hatched: true },
  { key: 'notApplicable', name: 'N/A', look: 'fill-before' },
] as const;

type AnsweredProps = { label: string; rows: QuestionRow[]; link: (row: QuestionRow) => To };

// How each question was answered, as parts of all its answers.
export function AnsweredChart({ label, rows, link }: AnsweredProps) {
  return (
    <div className="flex flex-col gap-3">
      <Hatch />
      <Key looks={[...answers]} />
      <ul aria-label={label}>
        {rows.map((row) => (
          <li key={`${row.checklistId} ${row.questionId}`} className={rowLook}>
            <span className="min-w-0 flex-[2_1_200px]">
              <Named to={link(row)}>{row.text}</Named>
              <span className="block text-small text-secondary">{`${row.sectionName}, ${row.checklistName}`}</span>
            </span>
            <Parts row={row} />
            <span className="flex-[1_1_170px] text-small tabular-nums">{answersText(row)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function Parts({ row }: { row: QuestionRow }) {
  const all = row.passed + row.failed + row.notApplicable;
  let done = 0;
  return (
    <svg aria-hidden="true" height={thick} className="min-w-0 flex-[2_1_140px]">
      {answers.map(({ key, look, ...rest }) => {
        if (row[key] === 0) return null;
        const x = `${(done / all) * 100}%`;
        done += row[key];
        // The last one goes to the end, the others leave a gap.
        const width = `calc(${(row[key] / all) * 100}% - ${done < all ? gap : 0}px)`;
        return (
          <g key={key}>
            <rect x={x} height={thick} rx="1" className={look} style={{ width }} />
            {'hatched' in rest && <Hatched x={x} width={width} />}
          </g>
        );
      })}
    </svg>
  );
}

// Lines over what failed, only on paper: without colour it would look like what passed.
const Hatched = ({ x, width }: { x: string; width: string }) => <rect x={x} height={thick} fill="url(#failed)" className="hidden print:block" style={{ width }} />;

const Hatch = () => (
  <svg aria-hidden="true" width="0" height="0" className="absolute">
    <pattern id="failed" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
      <rect width="2" height="4" className="fill-surface" />
    </pattern>
  </svg>
);
