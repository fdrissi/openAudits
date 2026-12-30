import { useState } from 'react';
import { Link } from 'react-router';
import type { AuditorRow, QuestionRow, ResultChoices, ResultRow, Trends as Figures } from '../api/types';
import { dayText, rangeText } from '../dates';
import { Button } from '../parts/Button';
import { AnsweredChart, ComparedChart } from '../parts/Charts';
import { About, isPeriod, NoFigures, Part, PeriodFields, PrintButton, ShowMore, Switch, useRowCounts, views, type View } from '../parts/Figures';
import { FieldFilters, Filter, Search, useAddress } from '../parts/Filters';
import { Icon } from '../parts/Icon';
import { Notice } from '../parts/Notice';
import { Table, type Column } from '../parts/Table';
import { NeedsAccess, WebFrame } from '../parts/WebFrame';
import { nameOf, queryOf } from '../reports';
import { answersText, askedOf, averageText, byAnswers, comparedBy, comparedName, filterWords, percentText, periodNames, pointsText, scoredText, summaryRows, tagsFor } from '../results';
import { counted } from '../setup';
import { download } from '../share';
import { useFigures } from '../useFigures';
import { scoreText } from '../wording';

const results = [
  { id: 'failed', name: 'Failed audits only' },
  { id: 'not_failed', name: 'No failed audits' },
];
const few = { compared: 10, questions: 10, auditors: 10, audits: 10 };

export function Trends() {
  return (
    <NeedsAccess title="Trends" needs={['see_results']}>
      <OfPeriod />
    </NeedsAccess>
  );
}

// How the audits of a period went, against the one before. The period and the filters are in the address.
function OfPeriod() {
  const { search, at, choose } = useAddress();
  const { period, from, to, narrow } = askedOf(search);
  const choices = useResultChoices();
  const groups = comparedBy(choices?.fields ?? [], narrow.checklist);
  // An extra field that the audits do not have cannot be compared by, such as after another checklist was chosen.
  const by = groups.some(({ id }) => id === at('by')) || (at('by') && !choices) ? at('by') : 'site';
  const tag = at('tag');
  const words = at('words');
  const asked = queryOf({ ...narrow, period, from, to, by, tag, words });
  const { rows, show } = useRowCounts(asked, few);
  const query = `${asked}&${new URLSearchParams(Object.entries(rows).map(([name, count]) => [name, String(count)]))}`;
  const ready = isPeriod({ period, from, to });
  const { figures, current, problem, old, again } = useFigures<Figures>(ready ? `/api/results/trends?${query}` : '');
  const [compareAs, setCompareAs] = useState<View>('chart');
  const [answersAs, setAnswersAs] = useState<View>('chart');
  const [each, setEach] = useState<'auditors' | 'audits'>('auditors');

  const filtered = Object.values(narrow).some(Boolean);
  const names = periodNames[figures?.periods.kind ?? period];
  const tags = tagsFor(choices?.tags ?? [], narrow.checklist);
  const filters = choices ? filterWords(narrow, choices) : [];
  // The page about a question is of the same days and filters.
  const toQuestion = (row: { checklistId?: string; id: string }) => ({ pathname: `/trends/questions/${row.checklistId}/${row.id}`, search: queryOf({ ...narrow, checklist: '', period, from, to }) });
  const toAnswers = (row: QuestionRow) => toQuestion({ checklistId: row.checklistId, id: row.questionId });

  return (
    <WebFrame
      title="Trends"
      action={
        <div className="flex flex-wrap gap-3">
          <PrintButton name={figures ? `Trends, ${rangeText(figures.periods.this.from, figures.periods.this.to)}` : 'Trends'} disabled={!figures || !current} />
          <Button look="secondary" disabled={!figures || !current || old} onClick={() => download(`/api/results/trends/export?${query}`)}>
            <Icon name="download" />
            Export
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-3 print:hidden">
        <PeriodFields period={period} from={from} to={to} shown={figures?.periods} choose={choose} />
        {choices ? (
          <div role="group" aria-label="Filters" className="flex flex-wrap items-end gap-2">
            {choices.departments.length > 0 && <Filter label="Department" all="All departments" options={choices.departments} value={narrow.department} onChange={(department) => choose({ department })} />}
            <Filter label="Site" all="All sites" options={choices.sites} value={narrow.site} onChange={(site) => choose({ site })} />
            <Filter label="Checklist" all="All checklists" options={choices.checklists} value={narrow.checklist} onChange={(checklist) => choose({ checklist, tag: tagsFor(choices.tags, checklist).some(({ id }) => id === tag) ? tag : '' })} />
            <Filter label="Auditor" all="All auditors" options={choices.auditors} value={narrow.auditor} onChange={(auditor) => choose({ auditor })} />
            <Filter label="Result" all="Any result" options={results} value={narrow.result} onChange={(result) => choose({ result })} />
            <FieldFilters fields={choices.fields} value={(id) => narrow[nameOf(id)] ?? ''} onChange={(id, value) => choose({ [nameOf(id)]: value })} />
            {filtered && (
              <Button look="text" onClick={() => choose(Object.fromEntries(Object.keys(narrow).map((name) => [name, ''])))}>
                Clear filters
              </Button>
            )}
          </div>
        ) : (
          <div className="min-h-12" />
        )}
      </div>
      {!ready && <p role="status">Pick the first and the last day.</p>}
      {ready && !old && <NoFigures problem={current ? '' : problem} onAgain={again} />}
      <Notice>{old && 'These figures may be out of date, because they did not load again.'}</Notice>
      {ready && figures && (
        <>
          <About periods={figures.periods} counted={figures.counted} filters={filters} />
          {figures.summary.this.audits === 0 && figures.summary.before.audits === 0 ? (
            <p role="status" className="rounded-panel border border-hairline bg-surface p-4 text-secondary">
              {filtered ? 'No audits match. Clear the filters or pick a longer period.' : 'No audits were finished in these days or in the ones before. Pick a longer period.'}
            </p>
          ) : (
            <>
              <Part title="Summary">
                <Table
                  label="Summary"
                  inPanel
                  fits
                  columns={[
                    {
                      name: 'Measure',
                      width: 34,
                      cell: ({ name, detail }) => (
                        <>
                          <span className="block font-semibold">{name}</span>
                          {detail && <span className="block text-small text-secondary">{detail}</span>}
                        </>
                      ),
                    },
                    { name: names.this, width: 20, number: true, cell: (row) => <span className="font-semibold">{row.now}</span> },
                    { name: names.before, width: 20, number: true, cell: (row) => row.before },
                    { name: 'Change', width: 26, cell: (row) => row.change, folded: (row) => row.change },
                  ]}
                  rows={summaryRows(figures.summary)}
                  rowKey={({ name }) => name}
                  empty=""
                />
              </Part>
              <Part title="This period and the one before" aside={<Switch label="Show the comparison as" options={views} value={compareAs} onChange={setCompareAs} />}>
                <Switch label="Compare by" options={groups} value={by} onChange={(by) => choose({ by: by === 'site' ? '' : by })} />
                <p className="text-small text-secondary">
                  {byAnswers(figures.by) ? 'Share of answers that passed, lowest first. N/A is left out.' : 'Average score, lowest first.'}
                  {byAnswers(figures.by) && tag && ` Only questions with the tag ${tag}.`}
                </p>
                {figures.compared.length === 0 ? (
                  <p className="text-secondary">Nothing to compare.</p>
                ) : compareAs === 'chart' ? (
                  <ComparedChart
                    label="This period and the one before"
                    rows={figures.compared}
                    names={names}
                    of={(n) => counted(n, byAnswers(figures.by) ? 'answer' : 'audit')}
                    link={(row) => (figures.by === 'question' ? toQuestion(row) : null)}
                  />
                ) : (
                  <Table
                    label="This period and the one before"
                    inPanel
                    fits
                    columns={[
                      {
                        name: groups.find(({ id }) => id === figures.by)?.name ?? 'Name',
                        width: 34,
                        cell: (row) => (
                          <>
                            <span className="block font-semibold">{comparedName(row)}</span>
                            {row.checklistName && <span className="block text-small text-secondary">{row.checklistName}</span>}
                          </>
                        ),
                      },
                      { name: byAnswers(figures.by) ? 'Answers' : 'Audits', width: 14, number: true, cell: ({ of }) => of.toLocaleString('en-GB'), folded: ({ of }) => counted(of, byAnswers(figures.by) ? 'answer' : 'audit') },
                      { name: names.this, width: 16, number: true, cell: (row) => <span className="font-semibold">{percentText(row.this)}</span> },
                      { name: names.before, width: 16, number: true, cell: (row) => percentText(row.before) },
                      { name: 'Change', width: 20, cell: (row) => pointsText(row.change), folded: (row) => pointsText(row.change) },
                    ]}
                    rows={figures.compared}
                    rowKey={({ checklistId, id }) => `${checklistId ?? ''} ${id}`}
                    empty=""
                  />
                )}
                <ShowMore shown={figures.compared.length} all={figures.comparedAll} onMore={show('compared')} />
              </Part>
              <Part title="Answers to each question" aside={<Switch label="Show the answers as" options={views} value={answersAs} onChange={setAnswersAs} />}>
                <div className="flex flex-wrap items-end gap-2 print:hidden">
                  <div className="min-w-56 flex-1">
                    <Search label="Search by section or question" value={words} onChange={(words) => choose({ words })} />
                  </div>
                  {(tags.length > 0 || tag) && <Filter label="Report tag" all="Every report tag" options={tags} value={tag} onChange={(tag) => choose({ tag })} />}
                </div>
                {(words || tag) && <p className="hidden text-small print:block">{[words && `Search: ${words}`, tag && `Report tag: ${tag}`].filter(Boolean).join('. ')}</p>}
                {figures.questions.length === 0 ? (
                  <p role="status" className="text-secondary">
                    {words || tag ? 'No section or question matches.' : 'No question was answered in this period.'}
                  </p>
                ) : answersAs === 'chart' ? (
                  <AnsweredChart label="Answers to each question" rows={figures.questions} link={toAnswers} />
                ) : (
                  <Table
                    label="Answers to each question"
                    inPanel
                    columns={[
                      {
                        name: 'Question',
                        width: 40,
                        cell: (row) => (
                          <Link to={toAnswers(row)} className="block font-semibold text-link">
                            {row.text}
                          </Link>
                        ),
                      },
                      { name: 'Section', width: 24, cell: (row) => <span className={wraps}>{row.sectionName}</span>, folded: (row) => `${row.sectionName}, ${row.checklistName}` },
                      { name: 'Passed', width: 9, number: true, cell: ({ passed }) => passed.toLocaleString('en-GB'), folded: answersText },
                      { name: 'Failed', width: 9, number: true, cell: ({ failed }) => failed.toLocaleString('en-GB'), folded: () => null },
                      { name: 'N/A', width: 8, number: true, cell: ({ notApplicable }) => notApplicable.toLocaleString('en-GB'), folded: () => null },
                      { name: 'Share failed', width: 10, number: true, cell: ({ shareFailed }) => <span className="font-semibold">{percentText(shareFailed)}</span> },
                    ]}
                    rows={figures.questions}
                    rowKey={({ checklistId, questionId }) => `${checklistId} ${questionId}`}
                    empty=""
                  />
                )}
                <ShowMore shown={figures.questions.length} all={figures.questionsAll} onMore={show('questions')} />
              </Part>
              <Part
                title={each === 'auditors' ? 'Each auditor' : 'Each audit'}
                aside={
                  <Switch
                    label="List"
                    options={[
                      { id: 'auditors', name: 'Auditors' },
                      { id: 'audits', name: 'Audits' },
                    ]}
                    value={each}
                    onChange={setEach}
                  />
                }
              >
                {each === 'auditors' ? (
                  <>
                    <Table label="Each auditor" inPanel columns={auditorColumns(names.before)} rows={figures.auditors} rowKey={({ id }) => id} empty="No audits in this period." />
                    <ShowMore shown={figures.auditors.length} all={figures.auditorsAll} onMore={show('auditors')} />
                  </>
                ) : (
                  <>
                    <Table label="Each audit" inPanel columns={auditColumns} rows={figures.audits} rowKey={({ id }) => id} empty="No audits in this period." />
                    <ShowMore shown={figures.audits.length} all={figures.summary.this.audits} by={10} onMore={show('audits')} />
                  </>
                )}
              </Part>
            </>
          )}
        </>
      )}
    </WebFrame>
  );
}

const wraps = 'block min-w-24 whitespace-normal wrap-anywhere';

const auditorColumns = (before: string): Column<AuditorRow>[] => [
  { name: 'Auditor', width: 28, cell: ({ name }) => <span className="font-semibold">{name}</span> },
  { name: 'Audits', width: 12, number: true, cell: (row) => row.this.audits.toLocaleString('en-GB'), folded: (row) => scoredText(row.this).replace(/^of /, '') },
  { name: 'Average score', width: 16, number: true, cell: (row) => <span className="font-semibold">{averageText(row.this)}</span> },
  { name: before, width: 16, number: true, cell: (row) => averageText(row.before), folded: (row) => `${before}: ${averageText(row.before).toLowerCase()}` },
  { name: 'Failed questions', width: 14, number: true, cell: (row) => row.this.failed.toLocaleString('en-GB'), folded: (row) => row.this.failed > 0 && counted(row.this.failed, 'failed question') },
  { name: 'Critical failures', width: 14, number: true, cell: (row) => row.this.critical.toLocaleString('en-GB'), folded: (row) => row.this.critical > 0 && counted(row.this.critical, 'critical failure') },
];

export const auditColumns: Column<ResultRow>[] = [
  {
    name: 'Audit',
    width: 32,
    cell: (row) => (
      <Link to={`/audits/${row.id}/report`} className="block">
        <span className="block font-semibold text-link">{row.checklistName}</span>
        <span className="block text-small text-secondary">{row.siteName}</span>
      </Link>
    ),
  },
  { name: 'Date', width: 20, cell: ({ date }) => dayText(date, true), folded: ({ date }) => dayText(date, true) },
  { name: 'Auditor', width: 20, cell: ({ auditorName }) => <span className={wraps}>{auditorName}</span>, folded: ({ auditorName }) => auditorName },
  { name: 'Score', width: 8, number: true, cell: (row) => <span className="font-semibold">{scoreText(row)}</span> },
  { name: 'Failed', width: 10, number: true, cell: ({ failed }) => failed.toLocaleString('en-GB'), folded: ({ failed }) => failed > 0 && counted(failed, 'failed question') },
  { name: 'Critical', width: 10, number: true, cell: ({ critical }) => critical.toLocaleString('en-GB'), folded: ({ critical }) => critical > 0 && counted(critical, 'critical failure') },
];

// What the figures can be filtered by. The filters stay away until it is there.
export function useResultChoices(): ResultChoices | null {
  const { figures } = useFigures<ResultChoices>('/api/results/choices');
  return figures;
}
