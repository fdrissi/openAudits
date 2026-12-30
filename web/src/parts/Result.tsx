import type { ReactNode } from 'react';
import type { Content, Outcome } from '../api/types';
import { countsText, criticalCount, criticalText, outcomeTitle, restText, scoreText } from '../wording';
import { Icon } from './Icon';

// asked is how many questions there are with these answers. names is off for a report that leaves out the questions.
type Props = { content: Content; outcome: Outcome; asked: number; names?: boolean };

// The result in words, with the score on the right.
export function Result({ content, outcome, asked, names = true }: Props) {
  const reason = names ? criticalText(content, outcome) : criticalCount(outcome);
  const rest = restText(outcome);
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-4">
        <p className={`min-w-0 text-section font-semibold ${outcome.result === 'failed' ? 'text-fail' : ''}`}>
          {outcome.result === 'failed' && <Icon name="warning" small className="mr-2 inline align-[-2px]" />}
          {outcomeTitle(outcome, asked - outcome.unanswered)}
        </p>
        <p className="shrink-0 text-score font-semibold tabular-nums">{scoreText(outcome)}</p>
      </div>
      {reason && <p className="break-words">{reason} One critical failure fails the audit at any score.</p>}
      <p className="text-small text-secondary">
        <span className="block">{countsText(outcome)}</span>
        {rest && <span className="block">{rest}</span>}
      </p>
    </div>
  );
}

// On a phone with large text the figures go below the name, and the row stays one row of the table.
const narrow = 'max-[18rem]:grid max-[18rem]:grid-cols-3';

const cell = 'py-2.5 pl-2 text-right tabular-nums';

// The rows of a table. end goes below the last ones, as many as keep says, in one piece with them.
export function Rows({ children: rows, columns, end, keep = 1 }: { children: ReactNode[]; columns: number; end?: ReactNode; keep?: number }) {
  if (!end) return <tbody>{rows}</tbody>;
  return (
    <>
      <tbody>{rows.slice(0, -keep)}</tbody>
      <tbody className="break-inside-avoid">
        {rows.slice(-keep)}
        <tr>
          <td colSpan={columns}>{end}</td>
        </tr>
      </tbody>
    </>
  );
}

export function SectionTable({ content, outcome, end }: Pick<Props, 'content' | 'outcome'> & { end?: ReactNode }) {
  return (
    <table aria-label="Score by section" className="w-full table-fixed text-left align-baseline">
      <thead>
        <tr className={`border-b border-control text-small text-secondary ${narrow}`}>
          <th scope="col" className="py-2 font-normal max-[18rem]:col-span-3">
            Section
          </th>
          <th scope="col" className="w-[4rem] py-2 max-[18rem]:w-auto print:w-16 pl-2 text-right font-normal">
            Passed
          </th>
          <th scope="col" className="w-[4rem] py-2 max-[18rem]:w-auto print:w-16 pl-2 text-right font-normal">
            Failed
          </th>
          <th scope="col" className="w-[5.5rem] py-2 max-[18rem]:w-auto print:w-22 pl-2 text-right font-normal">
            Score
          </th>
        </tr>
      </thead>
      <Rows columns={4} end={end}>
        {outcome.sections.map((tally) => {
          const rest = restText(tally);
          return (
            <tr key={tally.id} className={`break-inside-avoid border-b border-hairline align-baseline ${narrow}`}>
              <th scope="row" className="py-2.5 font-normal break-words max-[18rem]:col-span-3 max-[18rem]:pb-0">
                {content.sections.find((section) => section.id === tally.id)?.name}
                {rest && <span className="block text-small text-secondary">{rest}</span>}
              </th>
              <td className={cell}>{tally.passed}</td>
              <td className={`${cell} ${tally.failed > 0 ? 'text-fail' : ''}`}>{tally.failed}</td>
              <td className={`${cell} ${tally.score === null ? '' : 'font-semibold'}`}>{scoreText(tally)}</td>
            </tr>
          );
        })}
      </Rows>
    </table>
  );
}

export function Critical() {
  return (
    <span className="text-small font-semibold">
      <Icon name="warning" small className="mr-1 inline align-[-3px]" />
      Critical
    </span>
  );
}
