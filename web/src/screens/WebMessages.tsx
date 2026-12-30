import { useState } from 'react';
import type { MessageChoices, MessageDetails, MessageList, MessageRow } from '../api/types';
import { dayAt, useNow } from '../dates';
import { copyOfMessage, confirmedText, everyDay, newMessage, readText, startsText, stateNames, stateText } from '../messages';
import { Button } from '../parts/Button';
import { Switch } from '../parts/Figures';
import { FailedEmails } from '../parts/FailedEmails';
import { Search, useAddress } from '../parts/Filters';
import { MessageForm, OpenedDraft } from '../parts/MessageForm';
import { OpenedMessage } from '../parts/OpenedMessage';
import { AddButton, RowButton, SetUpPage, useOpened } from '../parts/SetUp';
import { Table, type Column } from '../parts/Table';
import { NeedsAccess } from '../parts/WebFrame';
import { useSession } from '../session';
import { counted } from '../setup';
import { useFigures } from '../useFigures';
import { useRows } from '../useRows';

export function WebMessages() {
  return (
    <NeedsAccess title="Messages" needs={['manage_people']}>
      <List />
    </NeedsAccess>
  );
}

const states = [
  { id: '', name: 'All' },
  { id: 'published', name: 'Published' },
  { id: 'drafts', name: 'Drafts' },
];

function List() {
  const { me } = useSession();
  const now = useNow();
  const { at, choose } = useAddress();
  const [search, state] = [at('search'), at('state')];
  const { rows, total, current, problem, reload, more } = useRows<MessageRow, MessageList>('/api/messages', { search, state }, ({ messages }) => messages);
  const { figures: choices, problem: noChoices } = useFigures<MessageChoices>('/api/messages/places');
  const opener = useOpened<MessageRow>();
  const { opened, note, open, close } = opener;
  // What a new message begins with, when it is a copy.
  const [copied, setCopied] = useState<MessageDetails | null>(null);
  const today = dayAt(now, me.timeZone);

  function write(copy: MessageDetails | null) {
    setCopied(copy);
    open(null);
  }

  function done(text: string) {
    reload();
    close(text);
  }

  const columns: Column<MessageRow>[] = [
    {
      name: 'Message',
      width: 46,
      cell: (row) => <RowButton id={row.id} name={row.title} detail={row.author + everyDay(row)} open={row.id === opened?.id} onOpen={() => open(row)} />,
    },
    {
      name: 'Starts',
      width: 22,
      cell: (row) =>
        row.state === 'draft' ? (
          <span className="font-semibold text-warning">{stateNames.draft}</span>
        ) : (
          <>
            <span className="block">{startsText(row, today)}</span>
            <span className="block text-small text-secondary">{stateNames[row.state]}</span>
          </>
        ),
      folded: (row) => stateText(row, today),
    },
    { name: 'Read', width: 16, number: true, cell: readText, folded: (row) => row.state !== 'draft' && readText(row) !== 'Not sent' && `Read by ${readText(row)}` },
    { name: 'Confirmed', width: 16, number: true, cell: confirmedText, folded: (row) => row.mustConfirm && row.confirmed > 0 && `Confirmed by ${confirmedText(row)}` },
  ];

  const row = opened?.row;
  const form = { opener, onDone: done, places: choices?.places ?? [] };
  return (
    <SetUpPage
      title="Messages"
      pages={[]}
      problem={noChoices || (rows ? '' : problem)}
      ready={rows !== null && choices !== null}
      note={note}
      action={<AddButton onClick={() => write(null)}>New message</AddButton>}
      filters={
        <>
          <div className="min-w-56 flex-1">
            <Search label="Search messages" value={search} onChange={(search) => choose({ search })} />
          </div>
          <Switch label="Which messages" options={states} value={state} onChange={(state) => choose({ state })} />
        </>
      }
      panel={
        opened &&
        (!row ? (
          <MessageForm
            key={opened.id}
            id={opened.id}
            draft={null}
            first={copied ? copyOfMessage(copied, now, me.timeZone) : newMessage(now, me.timeZone, form.places.length === 1 ? form.places[0]!.id : '')}
            {...form}
          />
        ) : row.state === 'draft' ? (
          <OpenedDraft key={opened.id} id={opened.id} {...form} />
        ) : (
          <OpenedMessage key={opened.id} row={row} onClose={() => close()} onChanged={reload} onCopy={write} />
        ))
      }
    >
      <p className="text-small text-secondary">A message shows in the app. An email goes out only when you remind people.</p>
      <FailedEmails kind="message" />
      {rows && (
        <p aria-live="polite" className="text-small text-secondary">
          {problem || (current ? counted(total, 'message') : 'Loading')}
        </p>
      )}
      <Table label="Messages" columns={columns} rows={rows ?? []} rowKey={({ id }) => id} open={opened?.id} empty={search || state ? 'No messages match.' : 'No messages yet.'} />
      {more && current && (
        <Button look="secondary" className="min-w-50 self-center" onClick={more}>
          Show more
        </Button>
      )}
    </SetUpPage>
  );
}
