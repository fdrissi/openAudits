import { useState } from 'react';
import { useParams } from 'react-router';
import type { QuestionFigures, Wording } from '../api/types';
import { rangeText } from '../dates';
import { ComparedChart } from '../parts/Charts';
import { About, isPeriod, NoFigures, Part, PeriodFields, PrintButton, ShowMore, Switch, useRowCounts, views, type View } from '../parts/Figures';
import { useAddress } from '../parts/Filters';
import { Icon } from '../parts/Icon';
import { LinkButton } from '../parts/LinkButton';
import { Notice } from '../parts/Notice';
import { Table } from '../parts/Table';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { queryOf } from '../reports';
import { askedOf, filterWords, moreText, percentText, periodNames, pointsText } from '../results';
import { counted } from '../setup';
import { useFigures } from '../useFigures';
import { auditColumns, useResultChoices } from './Trends';

const few = { sites: 10, failures: 10 };

export function QuestionTrends() {
  return (
    <NeedsAccess title="Question" needs={['see_results']}>
      <OfQuestion />
    </NeedsAccess>
  );
}

// How one question was answered, over all versions of its checklist. It has the days and the filters of the page of
// trends that it was opened from.
function OfQuestion() {
  const { checklistId, questionId } = useParams();
  const { search, choose } = useAddress();
  const { period, from, to, narrow } = askedOf(search);
  const choices = useResultChoices();
  const asked = queryOf({ ...narrow, period, from, to });
  const { rows, show } = useRowCounts(asked, few);
  const ready = isPeriod({ period, from, to });
  const { figures, current, problem, old, again } = useFigures<QuestionFigures>(ready ? `/api/results/questions/${checklistId}/${questionId}?${asked}&sites=${rows.sites}&failures=${rows.failures}` : '');
  const [sitesAs, setSitesAs] = useState<View>('chart');
  const filters = choices ? filterWords(narrow, choices) : [];
  const names = periodNames[figures?.periods.kind ?? period];

  return (
    <WebFrame title="Question" action={<PrintButton name={figures ? `Question, ${rangeText(figures.periods.this.from, figures.periods.this.to)}` : 'Question'} disabled={!figures || !current} />}>
      <LinkButton look="text" className="-mx-2 -my-3 self-start print:hidden" to={{ pathname: '/trends', search: asked }}>
        <Icon name="back" />
        Trends
      </LinkButton>
      <PeriodFields period={period} from={from} to={to} shown={figures?.periods} choose={choose} />
      {!ready && <p role="status">Pick the first and the last day.</p>}
      {ready && !old && <NoFigures problem={current ? '' : problem} onAgain={again} />}
      <Notice>{old && 'These figures may be out of date, because they did not load again.'}</Notice>
      {ready && figures && (
        <>
          <div className="flex flex-col gap-3">
            <div>
              <h2 className="text-title font-semibold wrap-anywhere">{figures.this.text}</h2>
              <p className="text-secondary">{`${figures.this.sectionName}, ${figures.this.checklistName}`}</p>
            </div>
            <About periods={figures.periods} counted={figures.counted}>
              {filters.length > 0 && <p className="text-small text-secondary">{`Filters: ${filters.join('. ')}.`}</p>}
            </About>
          </div>
          <Part title="Answers">
            <Table
              label="Answers"
              inPanel
              fits
              columns={[
                { name: 'Measure', width: 34, cell: ({ name }) => <span className="font-semibold">{name}</span> },
                { name: names.this, width: 20, number: true, cell: (row) => <span className="font-semibold">{row.now}</span> },
                { name: names.before, width: 20, number: true, cell: (row) => row.before },
                { name: 'Change', width: 26, cell: (row) => row.change, folded: (row) => row.change },
              ]}
              rows={answerRows(figures)}
              rowKey={({ name }) => name}
              empty=""
            />
          </Part>
          <Part title="By site" aside={figures.sites.length > 0 && <Switch label="Show the sites as" options={views} value={sitesAs} onChange={setSitesAs} />}>
            <p className="text-small text-secondary">Share of answers that passed, lowest first. N/A is left out.</p>
            {figures.sites.length === 0 ? (
              <p className="text-secondary">It was not answered in these days.</p>
            ) : sitesAs === 'chart' ? (
              <ComparedChart label="By site" rows={figures.sites} names={names} of={(n) => counted(n, 'answer')} />
            ) : (
              <Table
                label="By site"
                inPanel
                fits
                columns={[
                  { name: 'Site', width: 34, cell: ({ name }) => <span className="font-semibold">{name}</span> },
                  { name: 'Answers', width: 14, number: true, cell: ({ of }) => of.toLocaleString('en-GB'), folded: ({ of }) => counted(of, 'answer') },
                  { name: names.this, width: 16, number: true, cell: (row) => <span className="font-semibold">{percentText(row.this)}</span> },
                  { name: names.before, width: 16, number: true, cell: (row) => percentText(row.before) },
                  { name: 'Change', width: 20, cell: (row) => pointsText(row.change), folded: (row) => pointsText(row.change) },
                ]}
                rows={figures.sites}
                rowKey={({ id }) => id}
                empty=""
              />
            )}
            <ShowMore shown={figures.sites.length} all={figures.sitesAll} onMore={show('sites')} />
          </Part>
          <Part title="Audits in which it failed">
            <Table label="Audits in which it failed" inPanel columns={auditColumns} rows={figures.failures} rowKey={({ id }) => id} empty="It did not fail in this period." />
            <ShowMore shown={figures.failures.length} all={figures.failuresAll} by={10} onMore={show('failures')} />
          </Part>
          {figures.wordings.length > 1 && (
            <Part title="How it was worded" whole>
              <p className="text-small text-secondary">All of these are the same question, and count together.</p>
              <ul>
                {figures.wordings.map((wording) => (
                  <li key={wording.firstVersion} className="border-t border-hairline py-3">
                    <span className="block wrap-anywhere">{wording.text}</span>
                    <span className="block text-small text-secondary">{versionsText(wording)}</span>
                  </li>
                ))}
              </ul>
            </Part>
          )}
        </>
      )}
    </WebFrame>
  );
}

const versionsText = ({ sectionName, firstVersion, lastVersion }: Wording) => `${firstVersion === lastVersion ? `Version ${firstVersion}` : `Versions ${firstVersion} to ${lastVersion}`}, ${sectionName}`;

function answerRows({ this: now, before }: QuestionFigures) {
  const row = (name: string, a: number, b: number) => ({ name, now: a.toLocaleString('en-GB'), before: b.toLocaleString('en-GB'), change: moreText(a, b) });
  const change = now.shareFailed === null || before.shareFailed === null ? null : now.shareFailed - before.shareFailed;
  return [
    { name: 'Share failed', now: percentText(now.shareFailed), before: percentText(before.shareFailed), change: pointsText(change) },
    row('Passed', now.passed, before.passed),
    row('Failed', now.failed, before.failed),
    row('N/A', now.notApplicable, before.notApplicable),
  ];
}
