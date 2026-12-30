import { useEffect, useState } from 'react';
import { ApiError, request } from '../api/client';
import type { MessageAsk, MessageDetail, MessageDetails, MessageGoesTo, MessagePlace, MessageRow, NameChoice, SaveMessage } from '../api/types';
import { dayAt, dayText } from '../dates';
import { publishedText } from '../messages';
import { useSession } from '../session';
import { counted } from '../setup';
import { useFigures } from '../useFigures';
import { Button } from './Button';
import { CheckRow } from './CheckRow';
import { Icon } from './Icon';
import { Switch } from './Figures';
import { NotLoaded } from './OpenedMessage';
import { Picker } from './Picker';
import { SelectField } from './SelectField';
import { Editor, useSaving, type Opener } from './SetUp';
import { Sheet } from './Sheet';
import { TextArea } from './TextArea';
import { TextField } from './TextField';

const shown = ['place', 'sendTo', 'chosen', 'title', 'text', 'frequency', 'startOn', 'endOn', 'startTime'];
const maxTitle = 80;
const maxText = 5000;

type Shared = { id: string; places: NameChoice[]; opener: Opener<MessageRow>; onDone: (note: string) => void };

export function OpenedDraft(props: Shared) {
  const { figures, problem, again } = useFigures<MessageDetail>(`/api/messages/${props.id}`);
  if (!figures) return <NotLoaded title="Edit draft" problem={problem} onAgain={again} onClose={() => props.opener.close()} />;
  return <MessageForm key={figures.rev} {...props} draft={figures} first={figures.details} />;
}

type Props = Shared & { draft: MessageDetail | null; first: MessageDetails };

// first is what the form begins with. draft is the one that it changes, if it does not make a new one.
export function MessageForm({ id, places, opener, onDone, draft, first }: Props) {
  const [before] = useState<MessageDetails>(() => (places.some((place) => place.id === first.place) ? first : { ...first, place: '', chosen: [] }));
  const [details, setDetails] = useState(before);
  const [showing, setShowing] = useState(false);
  const saving = useSaving(shown);
  const { problems } = saving;
  const { place, sendTo, title, text, frequency, startOn, endOn, startTime, mustConfirm } = details;
  const { figures: there, problem: noPlace, current, again } = useFigures<MessagePlace>(place && `/api/messages/places/${place}`);
  const options = place && current ? there?.[sendTo] : undefined;
  // A copy can name somebody who is not there any more.
  const chosen = options ? details.chosen.filter((one) => options.some(({ id }) => id === one)) : details.chosen;

  function change(part: Partial<MessageDetails>) {
    setDetails({ ...details, ...part });
    saving.forget(...Object.keys(part));
  }

  const save = (publish: boolean) =>
    saving.run(async () => {
      const body: SaveMessage = { ...details, chosen, rev: (draft?.rev ?? 0) + 1 };
      const saved = await request<MessageDetail>('PUT', `/api/messages/${id}${publish ? '/published' : ''}`, body);
      onDone(publish ? publishedText(saved) : 'Draft saved.');
    });

  async function remove() {
    await saving.run(async () => {
      try {
        await request('DELETE', `/api/messages/${id}`);
      } catch (error) {
        // The answer of an earlier press got lost.
        if (!(error instanceof ApiError && error.status === 404)) throw error;
      }
      onDone('Draft deleted.');
    });
  }

  return (
    <Editor
      title={draft ? 'Edit draft' : 'New message'}
      saving={saving}
      changed={JSON.stringify(details) !== JSON.stringify(before)}
      unsaved={opener.unsaved}
      hold={opener.hold}
      save="Publish"
      more={
        <Button look="secondary" aria-disabled={saving.busy} onClick={() => save(false)}>
          Save as draft
        </Button>
      }
      onSave={() => void save(true)}
      onCancel={() => opener.close()}
      foot={draft && <DeleteDraft title={draft.title} busy={saving.busy} onDelete={() => void remove()} />}
    >
      <SelectField
        label="Company or department"
        required
        options={[{ value: '', label: 'Choose a company' }, ...places.map(({ id, name }) => ({ value: id, label: name }))]}
        value={place}
        error={problems.place}
        onChange={(place) => change({ place, chosen: [] })}
      />
      <div className="flex flex-col gap-2">
        <p className="font-medium">Send to</p>
        <Switch
          label="Send to"
          options={[
            { id: 'people', name: 'People' },
            { id: 'sites', name: 'Sites' },
          ]}
          value={sendTo}
          onChange={(next) => next !== sendTo && change({ sendTo: next, chosen: [] })}
        />
        {sendTo === 'sites' && <p className="text-small text-secondary">Goes to whoever runs each site: its usual auditor, and the people whose access names the site.</p>}
      </div>
      {noPlace ? (
        <div className="flex flex-col items-start gap-2">
          <p className="text-small text-fail">{noPlace}</p>
          <Button look="secondary" onClick={again}>
            Try again
          </Button>
        </div>
      ) : (
        (options || !place) && (
          <Picker
            key={place + sendTo}
            label={sendTo === 'people' ? 'People' : 'Sites'}
            many={sendTo}
            required
            options={(options ?? []).map(({ id, name }) => ({ id, name, words: '' }))}
            chosen={chosen}
            error={problems.chosen}
            empty={!place ? 'Choose a company first.' : sendTo === 'people' ? 'There is nobody here yet.' : 'There are no sites here yet.'}
            onChange={(chosen) => change({ chosen })}
          />
        )
      )}
      <GoesTo ask={{ place, sendTo, chosen }} />
      <TextField label="Title" required maxLength={maxTitle} autoComplete="off" value={title} error={problems.title} onChange={(title) => change({ title })} />
      <TextArea label="Message" required rows={5} maxLength={maxText} value={text} error={problems.text} onChange={(text) => change({ text })} />
      <div className="flex flex-col gap-2">
        <p className="font-medium">How often</p>
        <Switch
          label="How often"
          options={[
            { id: 'once', name: 'Once' },
            { id: 'daily', name: 'Every day' },
          ]}
          value={frequency}
          onChange={(frequency) => change({ frequency })}
        />
        <p className="text-small text-secondary">
          {frequency === 'daily' ? 'People get it anew each day from the start time, until the end date. A day they missed does not come again.' : 'People get it once. It leaves their phone after the end date.'}
        </p>
      </div>
      <div className="side-by-side gap-4">
        <TextField label="Start date" type="date" required value={startOn} error={problems.startOn} onChange={(startOn) => change({ startOn })} />
        <TextField label="End date" type="date" required min={startOn || undefined} value={endOn} error={problems.endOn} onChange={(endOn) => change({ endOn })} />
        <TextField label="Start time" type="time" required value={startTime} error={problems.startTime} onChange={(startTime) => change({ startTime })} />
      </div>
      <p className="-mt-2 text-small text-secondary">In the time zone of the person who reads it.</p>
      <div className="-mx-4 border-t border-hairline">
        <CheckRow name="Must confirm" detail={'People tap "I have read this"'} checked={mustConfirm} onChange={(mustConfirm) => change({ mustConfirm })} />
      </div>
      <Button look="secondary" className="self-start" aria-expanded={showing} onClick={() => setShowing(!showing)}>
        {showing ? 'Hide preview' : 'Preview'}
      </Button>
      {showing && <Preview details={details} />}
      <p className="text-small text-secondary">Nobody can change a message after it is published. You can stop it, or copy it to a new one.</p>
    </Editor>
  );
}

const some = 12;

// Who would get the message as it is now.
function GoesTo({ ask }: { ask: MessageAsk }) {
  const [all, setAll] = useState(false);
  const [answer, setAnswer] = useState<{ key: string; to: MessageGoesTo | null; problem: string } | null>(null);
  const key = ask.place && ask.chosen.length > 0 ? JSON.stringify(ask) : '';
  useEffect(() => {
    if (!key) return;
    let over = false;
    request<MessageGoesTo>('POST', '/api/messages/recipients', ask).then(
      (to) => over || setAnswer({ key, to, problem: '' }),
      (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        if (!over) setAnswer({ key, to: null, problem: error.message });
      },
    );
    return () => {
      over = true;
    };
  }, [key]);
  const { people = [], nobody = [] } = answer?.to ?? {};
  const names = all ? people : people.slice(0, some);
  return (
    <div className="flex flex-col items-start gap-1 rounded-control bg-ground px-4 py-3 text-small">
      <div aria-live="polite">
        {!key ? (
          <p className="text-secondary">Who gets it shows here once you have picked somebody.</p>
        ) : answer?.key !== key ? (
          <p className="text-secondary">Looking up who gets it</p>
        ) : answer.problem ? (
          <p className="text-fail">{answer.problem}</p>
        ) : (
          <>
            <p className="font-semibold">{people.length > 0 ? `Goes to ${counted(people.length, 'person', 'people')}` : 'Goes to nobody'}</p>
            <p className="wrap-anywhere">{names.map(({ name }) => name).join(', ')}</p>
            {nobody.length > 0 && <p className="text-warning">{`Nobody runs ${nobody.map(({ name }) => name).join(', ')} yet.`}</p>}
          </>
        )}
      </div>
      {people.length > some && (
        <Button look="text" className="-ml-2" onClick={() => setAll(!all)}>
          {all ? 'Show fewer' : `Show all ${people.length}`}
        </Button>
      )}
      <p className="text-secondary">
        {ask.sendTo === 'sites' ? 'Somebody who starts to run one of these sites while the message is running gets it too.' : 'Somebody you add to the team later does not get it.'}
      </p>
    </div>
  );
}

function Preview({ details: { title, text, startOn, startTime, mustConfirm } }: { details: MessageDetails }) {
  const { me } = useSession();
  const day = !startOn || startOn === dayAt(new Date(), me.timeZone) ? 'today' : dayText(startOn);
  return (
    <div role="region" aria-label="Preview" className="flex w-full max-w-[340px] flex-col gap-3 self-center rounded-panel border border-control bg-ground p-4">
      <p className="text-small text-secondary">On the phone</p>
      <div className="flex flex-col gap-3 rounded-control bg-surface p-4">
        <div>
          <h3 className="font-semibold break-words">{title.trim() || 'No title yet'}</h3>
          <p className="text-small text-secondary">{`${me.firstName} ${me.lastName}, ${day} ${startTime}`}</p>
        </div>
        <p className="break-words whitespace-pre-line">{text.trim() || 'No message yet'}</p>
        {mustConfirm && (
          // Only a picture of the button: there is nothing to press here.
          <p className="flex min-h-12 items-center justify-center gap-2 rounded-control bg-brand px-6 font-semibold text-on-brand">
            <Icon name="pass" />I have read this
          </p>
        )}
      </div>
    </div>
  );
}

function DeleteDraft({ title, busy, onDelete }: { title: string; busy: boolean; onDelete: () => void }) {
  const [asking, setAsking] = useState(false);
  return (
    <>
      <Button look="text" className="-ml-2" aria-disabled={busy} onClick={() => setAsking(true)}>
        Delete this draft
      </Button>
      {asking && (
        <Sheet labelledBy="delete-draft" onClose={() => setAsking(false)}>
          {(close) => (
            <>
              <h2 id="delete-draft" className="text-section font-semibold break-words">
                {`Delete "${title}"?`}
              </h2>
              <p>It was never sent to anybody. It cannot be brought back.</p>
              <Button autoFocus onClick={close}>
                Keep it
              </Button>
              <Button
                look="secondary"
                onClick={() => {
                  close();
                  onDelete();
                }}
              >
                Delete draft
              </Button>
            </>
          )}
        </Sheet>
      )}
    </>
  );
}
