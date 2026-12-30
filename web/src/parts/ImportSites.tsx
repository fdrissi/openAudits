import type { ImportDone, ImportPreview, ImportRow } from '../api/types';
import { counted } from '../setup';
import { list } from '../wording';
import { ImportFile, ImportRows, problemColumn, type ImportProps } from './ImportFile';
import type { Column } from './Table';

// Adds and changes sites from a file.
export function ImportSites(props: ImportProps) {
  return (
    <ImportFile<ImportPreview>
      {...props}
      what="sites"
      address="/api/setup/sites"
      intro={
        <>
          <p>Fill in the template with one site on each row, then choose the file. You check the sites before they are added.</p>
          <p className="text-small text-secondary">
            Only the name is required. A row with the code of a site you have changes that site, and an empty cell leaves what is there. Put commas between tags and between emails.
          </p>
        </>
      }
      limits="Excel or CSV, up to 5 MB and 5,000 sites."
      counts={(preview) => [
        ['New', preview.new],
        ['Changed', preview.changed],
        ['Unchanged', preview.unchanged],
      ]}
      notes={(preview) => <Made preview={preview} />}
      saveText={saveText}
      doneText={doneText}
      rows={(preview) => (
        <>
          <Rows preview={preview} kind="wrong" />
          <Rows preview={preview} kind="changed" />
          <Rows preview={preview} kind="new" />
        </>
      )}
    />
  );
}

function doneText({ new: added, changed }: ImportDone): string {
  return `${list([...(added > 0 ? [`${counted(added, 'site')} added`] : []), ...(changed > 0 ? [`${counted(changed, 'site')} changed`] : [])])}.`;
}

function saveText({ new: added, changed }: ImportPreview): string {
  if (added === 0) return changed === 0 ? '' : `Change ${counted(changed, 'site')}`;
  return changed === 0 ? `Add ${counted(added, 'site')}` : `Add ${counted(added, 'site')} and change ${changed.toLocaleString('en-GB')}`;
}

// Departments and tags that nothing has yet. A typing mistake shows here.
function Made({ preview: { newDepartments, newTags, tagCategory } }: { preview: ImportPreview }) {
  if (newDepartments.length + newTags.length === 0) return null;
  return (
    <div className="flex flex-col gap-1">
      {newDepartments.length > 0 && <p>{`Also makes ${counted(newDepartments.length, 'department')}: ${newDepartments.join(', ')}.`}</p>}
      {newTags.length > 0 && <p>{`Also makes ${counted(newTags.length, 'tag')} under ${tagCategory}: ${newTags.join(', ')}.`}</p>}
    </div>
  );
}

const site: Column<ImportRow> = {
  name: 'Site',
  width: 40,
  cell: ({ name, code, row }) => (
    <>
      <span className="block font-semibold">{name || 'No name'}</span>
      <span className="block text-small text-secondary">{[`Row ${row.toLocaleString('en-GB')}`, code].filter(Boolean).join(', ')}</span>
    </>
  ),
};

const kinds: Record<'wrong' | 'changed' | 'new', { title: string; columns: Column<ImportRow>[] }> = {
  wrong: { title: 'To correct', columns: [site, problemColumn] },
  changed: {
    title: 'Changed',
    columns: [
      site,
      {
        name: 'Changes',
        width: 60,
        cell: ({ changes }) => (
          <ul className="wrap-anywhere whitespace-normal">
            {changes.map(({ column, before, after }) => (
              <li key={column}>
                <span className="font-medium">{column}</span>: {after}
                <span className="text-secondary">{before ? `, was ${before}` : ', was empty'}</span>
              </li>
            ))}
          </ul>
        ),
      },
    ],
  },
  new: { title: 'New', columns: [site] },
};

function Rows({ preview, kind }: { preview: ImportPreview; kind: keyof typeof kinds }) {
  return <ImportRows {...kinds[kind]} rows={preview.rows.filter((row) => row.kind === kind)} total={preview[kind]} />;
}
