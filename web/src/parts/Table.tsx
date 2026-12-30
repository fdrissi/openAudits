import type { ReactNode } from 'react';
import { useWide } from '../useWide';

export type Column<Row> = {
  // Where two columns can have the same name.
  id?: string;
  name: string;
  // The share of the width, in percent. A column still grows to fit what is in it.
  width: number;
  cell: (row: Row) => ReactNode;
  // Digits of one width, so that figures line up. Not for dates and other words.
  number?: boolean;
  // Leaves the column out on a phone, and puts this in a line of its own under the first cell, if there is anything.
  folded?: (row: Row) => ReactNode;
};

type Props<Row> = {
  label: string;
  columns: Column<Row>[];
  rows: Row[];
  rowKey: (row: Row) => string;
  // What to say when there are no rows.
  empty: string;
  // The key of the row that is open beside the table.
  open?: string | undefined;
  // A narrow cell in front of each row, for choosing some of them.
  pick?: { name: string; cell: (row: Row) => ReactNode } | undefined;
  // A narrow cell at the end of each row, for what can be done with it.
  more?: ((row: Row) => ReactNode) | undefined;
  // For few columns that also fit on a phone.
  fits?: boolean;
  // Without a border of its own, for one in a panel, where its texts line up with the others.
  inPanel?: boolean;
};

// The first column names the row. On a narrow screen the table scrolls inside its own box, not the page. The box is
// relative so that it also holds the words for screen readers. A table with
// folded columns fits there.
export function Table<Row>({ label, columns, rows, rowKey, empty, open, pick, more, fits: few = false, inPanel = false }: Props<Row>) {
  const wide = useWide();
  const folds = wide ? [] : columns.flatMap(({ name, folded }) => (folded ? [{ name, folded }] : []));
  const shown = columns.filter(({ folded }) => wide || !folded);
  const fits = few || folds.length > 0;
  const picks = pick && rows.length > 0;
  return (
    <div tabIndex={0} role="region" aria-label={label} className={`relative overflow-x-auto ${inPanel ? '[&_:is(th,td):first-child]:pl-0 [&_:is(th,td):last-child]:pr-0' : 'rounded-panel border border-hairline bg-surface'}`}>
      <table aria-label={label} className={`w-full text-left ${fits ? '' : 'min-w-[580px]'}`}>
        <thead>
          <tr className="text-small text-secondary">
            {picks && (
              <th scope="col" className="w-12 py-2">
                <span className="sr-only">{pick.name}</span>
              </th>
            )}
            {shown.map((column) => (
              <th key={column.id ?? column.name} scope="col" style={{ width: `${shown.length === 1 ? 100 : column.width}%` }} className="px-4 py-2 font-medium print:px-2">
                {column.name}
              </th>
            ))}
            {more && rows.length > 0 && (
              <th scope="col" className="w-12 py-2">
                <span className="sr-only">More</span>
              </th>
            )}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={rowKey(row)} className={`border-t border-hairline align-baseline ${rowKey(row) === open ? 'bg-tint' : ''}`}>
              {pick && <td className="pl-2 align-top">{pick.cell(row)}</td>}
              {shown.map((column, i) =>
                i === 0 ? (
                  <th key={column.id ?? column.name} scope="row" className="px-4 py-3 font-normal print:px-2">
                    <div className={`wrap-anywhere ${fits ? 'min-w-24' : 'min-w-48'}`}>
                      {column.cell(row)}
                      {folds.length > 0 && (
                        <div className="pt-1 text-small text-secondary empty:hidden">
                          {folds.map(({ name, folded }) => {
                            const line = folded(row);
                            return line ? <div key={name}>{line}</div> : null;
                          })}
                        </div>
                      )}
                    </div>
                  </th>
                ) : (
                  <td key={column.id ?? column.name} className={`px-4 py-3 whitespace-nowrap print:px-2 ${column.number ? 'tabular-nums' : ''}`}>
                    {column.cell(row)}
                  </td>
                ),
              )}
              {more && <td className="pr-2 align-top">{more(row)}</td>}
            </tr>
          ))}
        </tbody>
      </table>
      <div role="status">{rows.length === 0 && <p className="border-t border-hairline px-4 py-3 text-secondary">{empty}</p>}</div>
    </div>
  );
}
