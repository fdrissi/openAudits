import { useState } from 'react';
import type { FixerRow } from '../api/types';
import { FixerEditor } from '../parts/FixerEditor';
import { AddButton, RowButton, SetUpPage, useOpened, useSetUp } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { NeedsAccess } from '../parts/WebFrame';
import { departmentName, openText } from '../setup';

export function Fixers() {
  return (
    <NeedsAccess title="Fixers" needs={['set_up']}>
      <List />
    </NeedsAccess>
  );
}

function List() {
  const { setUp, problem, setSetUp } = useSetUp();
  const [archived, setArchived] = useState(false);
  const opener = useOpened<FixerRow>();
  const { opened, note, open } = opener;
  const rows = setUp?.fixers.filter((row) => row.archived === archived) ?? [];

  const columns: Column<FixerRow>[] = [
    {
      name: 'Fixer',
      width: 50,
      cell: (row) => <RowButton id={row.id} name={row.shownName} detail={row.shownEmail} open={row.id === opened?.id} onOpen={() => open(row)} />,
    },
    {
      name: 'Department',
      width: 30,
      cell: (row) => (
        <>
          <span className="block">{departmentName(setUp!.departments, row.departmentId)}</span>
          {row.isDefault && <span className="block text-small text-secondary">Default fixer</span>}
        </>
      ),
    },
    { name: 'Actions', width: 20, number: true, cell: openText },
  ];

  return (
    <SetUpPage
      title="Fixers"
      problem={problem}
      ready={setUp !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add fixer</AddButton>}
      filters={<ShowField what="fixers" archived={archived} onChange={setArchived} />}
      panel={setUp && opened && <FixerEditor key={opened.id} opened={opened} opener={opener} setUp={setUp} onSaved={setSetUp} />}
    >
      <Table label="Fixers" columns={columns} rows={rows} rowKey={(row) => row.id} open={opened?.id} empty={archived ? 'Nothing is archived.' : 'No fixers yet.'} fits />
    </SetUpPage>
  );
}
