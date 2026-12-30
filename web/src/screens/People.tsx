import { useState } from 'react';
import type { PeopleList, PersonRow } from '../api/types';
import { accessIn, partsText, sitesText } from '../access';
import { peoplePages, usePeopleSetUp } from '../parts/PeopleSetUp';
import { PersonEditor, PersonShown } from '../parts/PersonEditor';
import { Button } from '../parts/Button';
import { SearchField } from '../parts/SearchField';
import { SelectField } from '../parts/SelectField';
import { AddButton, RowButton, SetUpPage, useOpened } from '../parts/SetUp';
import { Table, type Column } from '../parts/Table';
import { NeedsAccess } from '../parts/WebFrame';
import { useRows } from '../useRows';

export function People() {
  return (
    <NeedsAccess title="People" needs={['manage_people']}>
      <List />
    </NeedsAccess>
  );
}

function List() {
  const { known, problem, reload: reloadSetUp } = usePeopleSetUp();
  const [filter, setFilter] = useState({ search: '', disabled: false });
  const { rows, current, problem: listProblem, reload, more } = useRows('/api/people', { search: filter.search, disabled: String(filter.disabled) }, ({ people }: PeopleList) => people);
  const opener = useOpened<PersonRow>();
  const { opened, note, open } = opener;

  // The server says who somebody may do less than, and tells only then what they may do.
  const access = (row: PersonRow) => row.details && accessIn(known!, row.details, row.owner);
  const sites = (row: PersonRow) => {
    const found = access(row);
    return found ? sitesText(found.places, known!) : 'Not shown';
  };
  const uses = (row: PersonRow) => (row.owner ? 'Everything' : row.details ? partsText(access(row)!.may) : 'Not shown');
  const role = (row: PersonRow) => (row.owner ? 'Owner' : row.role);

  const columns: Column<PersonRow>[] = [
    {
      name: 'Name',
      width: 34,
      cell: (row) => <RowButton id={row.id} name={row.name} detail={row.jobTitle || row.details?.email} open={row.id === opened?.id} onOpen={() => open(row)} />,
    },
    { name: 'Sites', width: 28, cell: (row) => <span className="line-clamp-2 min-w-22 whitespace-normal">{sites(row)}</span>, folded: (row) => `Sites: ${sites(row)}` },
    { name: 'Role', width: 18, cell: (row) => <span className="block min-w-20 break-words whitespace-normal">{role(row)}</span>, folded: role },
    { name: 'Can use', width: 20, cell: (row) => <span className="block min-w-20 whitespace-normal">{uses(row)}</span>, folded: (row) => `Can use: ${uses(row)}` },
  ];

  // Roles and rules count the people who have them.
  function reloadAll() {
    reload();
    reloadSetUp();
  }

  return (
    <SetUpPage
      title="People"
      pages={peoplePages}
      problem={problem || (rows ? '' : listProblem)}
      ready={known !== null && rows !== null}
      note={note}
      action={<AddButton onClick={() => open(null)}>Add person</AddButton>}
      filters={
        <>
          <div className="min-w-0 flex-[1_1_260px]">
            <SearchField label="Search name, email or job" value={filter.search} onChange={(search) => setFilter({ ...filter, search })} />
          </div>
          <div className="w-full md:w-50">
            <SelectField
              label="Which people"
              labelHidden
              options={[
                { value: 'active', label: 'Can sign in' },
                { value: 'disabled', label: 'Disabled' },
              ]}
              value={filter.disabled ? 'disabled' : 'active'}
              onChange={(value) => setFilter({ ...filter, disabled: value === 'disabled' })}
            />
          </div>
        </>
      }
      panel={
        known &&
        opened &&
        (opened.row && !opened.row.yours ? (
          <PersonShown key={opened.id} row={opened.row} onClose={() => opener.close()} />
        ) : (
          <PersonEditor key={opened.id} opened={opened} opener={opener} known={known} onChanged={reloadAll} />
        ))
      }
    >
      <Table
        label="People"
        columns={columns}
        rows={rows ?? []}
        rowKey={(row) => row.id}
        open={opened?.id}
        empty={!current ? 'Loading' : filter.search.trim() ? 'Nobody matches.' : filter.disabled ? 'Nobody is disabled.' : 'Nobody yet.'}
      />
      {more && current && (
        <Button look="secondary" className="min-w-50 self-center" onClick={more}>
          Show more
        </Button>
      )}
    </SetUpPage>
  );
}
