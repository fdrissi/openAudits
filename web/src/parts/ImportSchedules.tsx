import type { ScheduleImport, ScheduleImportRow } from '../api/types';
import { dayAt, useNow } from '../dates';
import { importClashLines, settingsText, summaryText } from '../scheduleForm';
import { useSession } from '../session';
import { counted } from '../setup';
import { ImportFile, ImportRows, problemColumn, type ImportProps } from './ImportFile';
import type { Column } from './Table';

const schedule: Column<ScheduleImportRow> = {
  name: 'Schedule',
  width: 32,
  cell: ({ row, details }) => (
    <>
      <span className="block font-semibold wrap-anywhere whitespace-normal">{details.title || 'No title'}</span>
      <span className="block text-small text-secondary">{`Row ${row.toLocaleString('en-GB')}`}</span>
    </>
  ),
};

// Adds schedules from a file.
export function ImportSchedules(props: ImportProps) {
  const { me } = useSession();
  const today = dayAt(useNow(), me.timeZone);
  const plans: Column<ScheduleImportRow> = {
    name: 'What it plans',
    width: 68,
    cell: (row) => <Plans row={row} today={today} />,
  };
  return (
    <ImportFile<ScheduleImport>
      {...props}
      what="schedules"
      address="/api/schedules"
      intro={
        <>
          <p>Fill in the template with one schedule on each row, then choose the file. You check the schedules before they are added.</p>
          <p className="text-small text-secondary">
            The Excel template has a second sheet that says what to type in each column. Put semicolons between sites and between people. A schedule that is there already is not added again.
          </p>
        </>
      }
      limits="Excel or CSV, up to 5 MB and 500 schedules."
      counts={(preview) => [
        ['New', preview.new],
        ['There already', preview.unchanged],
      ]}
      notes={({ rows }) => {
        const twice = rows.filter(({ clashCount }) => clashCount > 0).length;
        return twice > 0 && <p>{`${twice === 1 ? '1 new schedule plans' : `${twice} new schedules plan`} the same audit as another one. ${twice === 1 ? 'It is' : 'They are'} added too, and both audits are planned.`}</p>;
      }}
      saveText={({ new: added }) => (added > 0 ? `Add ${counted(added, 'schedule')}` : '')}
      doneText={({ new: added }) => `${counted(added, 'schedule')} added.`}
      rows={({ rows }) => {
        const added = rows.filter(({ kind }) => kind === 'new');
        return (
          <>
            <ImportRows title="To correct" columns={[schedule, problemColumn]} rows={rows.filter(({ kind }) => kind === 'wrong')} />
            <ImportRows title="New, with an audit that is planned twice" columns={[schedule, plans]} rows={added.filter(({ clashCount }) => clashCount > 0)} />
            <ImportRows title="New" columns={[schedule, plans]} rows={added.filter(({ clashCount }) => clashCount === 0)} />
          </>
        );
      }}
    />
  );
}

function Plans({ row, today }: { row: ScheduleImportRow; today: string }) {
  const { details, checklistName, siteNames, peopleNames } = row;
  const settings = settingsText(details);
  return (
    <div className="wrap-anywhere whitespace-normal">
      <p>{summaryText(details, { checklist: checklistName, sites: siteNames }, details.rule.start, today)}.</p>
      <p className="text-small text-secondary">{`For ${peopleNames.join(', ')}.${siteNames.length > 1 ? ` At ${siteNames.join(', ')}.` : ''}`}</p>
      {settings && <p className="text-small text-secondary">{settings}.</p>}
      {row.clashCount > 0 && (
        <ul className="mt-1 text-warning">
          {importClashLines(row, today).map((line, i) => (
            <li key={i}>{line}</li>
          ))}
        </ul>
      )}
    </div>
  );
}
