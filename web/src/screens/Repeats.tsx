import { Link } from 'react-router';
import type { RepeatFailure, RepeatFailures } from '../api/types';
import { About, NoFigures, Pages, Part, PrintButton } from '../parts/Figures';
import { useAddress } from '../parts/Filters';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { Table } from '../parts/Table';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { howNames } from '../results';
import { useFigures } from '../useFigures';

const pageSize = 50;

export const lastFour = 'Failed more than once in the last 4 audits of a checklist at a site. The newest is on the right.';

export function Repeats() {
  return (
    <NeedsAccess title="Repeat failures" needs={['see_results']}>
      <All />
    </NeedsAccess>
  );
}

function All() {
  const { at, address } = useAddress();
  const { figures, current, problem, old, again } = useFigures<RepeatFailures>(`/api/results/repeats?${new URLSearchParams({ page: at('page') })}`);
  return (
    <WebFrame title="Repeat failures" action={<PrintButton name="Repeat failures" disabled={!figures || !current} />}>
      <LinkButton look="text" className="-mx-2 -my-3 self-start print:hidden" to="/overview">
        <Icon name="back" />
        Overview
      </LinkButton>
      {!old && <NoFigures problem={current ? '' : problem} onAgain={again} />}
      <Notice>{old && 'These figures may be out of date, because they did not load again.'}</Notice>
      {figures && (
        <>
          <About counted={figures.counted} />
          <Part title="All repeat failures">
            <p className="text-small text-secondary">{lastFour}</p>
            <RepeatTable rows={figures.failures} />
            <Pages page={figures.page} pages={figures.pages} all={figures.all} size={pageSize} shown={figures.failures.length} of="question" to={(page) => address({ page: page > 1 ? String(page) : '' })} />
          </Part>
        </>
      )}
    </WebFrame>
  );
}

export function RepeatTable({ rows }: { rows: RepeatFailure[] }) {
  return (
    <Table
      label="Repeat failures"
      inPanel
      columns={[
        {
          name: 'Question',
          width: 37,
          cell: (row) => (
            <Link to={toQuestion(row)} className="block font-semibold text-link">
              {row.text}
            </Link>
          ),
        },
        { name: 'Where', width: 27, cell: (row) => <span className="block min-w-24 whitespace-normal wrap-anywhere text-secondary">{whereOf(row)}</span>, folded: whereOf },
        { name: 'Last 4', width: 26, cell: (row) => <LastFew row={row} />, folded: (row) => <LastFew row={row} /> },
        { name: 'Failed', width: 10, number: true, cell: (row) => `${row.failed} of ${row.last.length}` },
      ]}
      rows={rows}
      rowKey={({ checklistId, siteId, questionId }) => `${checklistId} ${siteId} ${questionId}`}
      empty="No question failed more than once."
    />
  );
}

const whereOf = ({ siteName, checklistName }: RepeatFailure) => `${siteName}, ${checklistName}`;

// How the question went at this site in the days of these audits.
const toQuestion = ({ checklistId, questionId, siteId, last }: RepeatFailure) => ({
  pathname: `/trends/questions/${checklistId}/${questionId}`,
  search: String(new URLSearchParams({ period: 'dates', from: last[0]!.date, to: last.at(-1)!.date, site: siteId })),
});

// The newest is always in the last of the four places.
function LastFew({ row: { last } }: { row: RepeatFailure }) {
  return (
    <ol className="grid max-w-72 min-w-52 grid-cols-4 gap-x-2">
      {last.map(({ auditId, how }, i) => (
        <li key={auditId} style={{ gridColumn: i + 5 - last.length }} className={`text-small whitespace-normal ${how === 'failed' ? 'font-semibold text-fail' : 'text-secondary'}`}>
          {howNames[how]}
        </li>
      ))}
    </ol>
  );
}
