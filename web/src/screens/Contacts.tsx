import { useState } from 'react';
import type { FixerRow } from '../api/types';
import { FixerEditor } from '../parts/FixerEditor';
import { peoplePages } from '../parts/PeopleSetUp';
import { AddButton, RowButton, SetUpPage, useOpened, useSetUp } from '../parts/SetUp';
import { ShowField } from '../parts/ShowField';
import { Table, type Column } from '../parts/Table';
import { NeedsAccess } from '../parts/WebFrame';
import { departmentName, openText } from '../setup';

// The fixers without a login. Sites, Fixers has them too, with the same form.
export function Contacts() {
  return (
    <NeedsAccess title="Outside contacts" needs={['set_up']}>
      <List />
    </NeedsAccess>
  );
}

function List() {
  const { setUp, problem, setSetUp } = useSetUp();
  const [archived, setArchived] = useState(false);
  const opener = useOpened<FixerRow>();
  const { opened, note, open } = opener;
  const rows = setUp?.fixers.filter((row) => row.userId === '' && row.archived === archived) ?? [];

  const department = (row: FixerRow) => departmentName(setUp!.departments, row.departmentId);

  const columns: Column<FixerRow>[] = [
    {
      name: 'Contact',
      width: 50,
      cell: (row) => <RowButton id={row.id} name={row.shownName} detail={row.shownEmail} open={row.id === opened?.id} onOpen={() => open(row)} />,
    },
    { name: 'Department', width: 30, cell: department, folded: department },
    { name: 'Actions', width: 20, number: true, cell: openText, folded: (row) => `Actions: ${openText(row)}` },
  ];

  return (
    <SetUpPage
      title="Outside contacts"
      pages={peoplePages}
      problem={problem}
      ready={setUp !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add contact</AddButton>}
      filters={<ShowField what="contacts" archived={archived} onChange={setArchived} />}
      panel={setUp && opened && <FixerEditor key={opened.id} opened={opened} opener={opener} setUp={setUp} contact onSaved={setSetUp} />}
    >
      <p className="text-small text-secondary">They get actions by email and answer from the link in it. They need no sign-in.</p>
      <Table label="Outside contacts" columns={columns} rows={rows} rowKey={(row) => row.id} open={opened?.id} empty={archived ? 'Nothing is archived.' : 'No outside contacts yet.'} />
    </SetUpPage>
  );
}
