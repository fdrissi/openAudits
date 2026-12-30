import { useEffect, useState, type ComponentType, type ReactNode } from 'react';
import { eventText, eventTime, isOpen, isWork, noDraft, siteDay, stepOf, type Draft } from '../actions';
import { useConnection } from '../connection';
import { dayAt, useNow } from '../dates';
import { useSession } from '../session';
import { addFixPhotos, dropRefused, fetchAction, openAction, removeFixPhoto, saveDraft, takeStep, workAgain, type OpenAction, type Step } from '../store/given';
import { useLive } from '../store/live';
import { ActionProblem, History, LastWord } from './ActionParts';
import { Button } from './Button';
import { EmptyState } from './EmptyState';
import { FixerField, fixerIds, fixerName, fixerProblem, type Fixer } from './FixerField';
import { FixForm, MoreTime, SendFix, Sent, type NewPhoto } from './FixForm';
import { Notice } from './Notice';
import { StoredPhoto, StoredShot } from './Photo';
import { Sheet } from './Sheet';
import { Shots } from './Shots';
import { notKept, sendBack, StepSheet } from './StepSheet';
import { SignedOut } from './Unsent';
import { WithConnection } from './WithConnection';

export type FrameProps = { title: string; detail?: string; footer?: ReactNode; children: ReactNode };

// leave is the way back to where the action was opened.
type Props = { id: string; Frame: ComponentType<FrameProps>; leave: ReactNode };

// One action: what is wrong, what the person did about it, and for who may approve, what comes next. Frame is what
// it stands in: a screen of its own, or the space beside the list. It needs a key, so that nothing stays from the
// action before.
export function OpenedAction({ id, Frame, leave }: Props) {
  const { offline } = useConnection();
  const [came, setCame] = useState<Awaited<ReturnType<typeof fetchAction>> | null>(null);
  const opened = useLive(`action ${id}`, () => openAction(id));
  useEffect(() => {
    let left = false;
    void fetchAction(id).then((answer) => !left && setCame(answer));
    return () => {
      left = true;
    };
  }, [id, offline]);

  if (opened) return <Shown opened={opened} gone={came === 'gone'} Frame={Frame} leave={leave} />;
  if (opened === undefined || came === null || came === 'there') return null;
  return (
    <Frame title="Action">
      <EmptyState title={came === 'gone' ? 'This action is not here' : 'This action is not on this device'} action={leave}>
        {came === 'gone' ? 'Somebody else may have it now, or it was taken away.' : 'It opens when there is a connection.'}
      </EmptyState>
    </Frame>
  );
}

type Asking = 'send_back' | 'open_again' | 'other' | 'no' | 'change_date' | 'fixer' | 'reminder' | null;

type ShownProps = Omit<Props, 'id'> & { opened: OpenAction; gone: boolean };

function Shown({ opened: { action, waiting, refused, draft: kept, photos }, gone, Frame, leave }: ShownProps) {
  const { me } = useSession();
  const { offline } = useConnection();
  const now = useNow();
  // What is typed shows at once, and is kept beside that. Null when what is kept is newer.
  const [typed, setTyped] = useState<Draft | null>(null);
  const [asking, setAsking] = useState<Asking>(null);
  const [unfolded, setUnfolded] = useState(false);
  const [sent, setSent] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const { may, status, timeZone, request } = action;
  const draft = typed ?? kept;
  const started = draft.text !== '' || draft.status !== '' || photos.length > 0;
  const mayWork = may.fix && isOpen(action) && !gone;
  // Somebody who only approves sees the form when they ask for it.
  const working = mayWork && (action.fixerUserId === me.id || !may.approve || unfolded || started);
  const today = dayAt(now, timeZone);
  const shownPhotos: NewPhoto[] = photos.map((file, i) => ({
    id: file.id,
    problem: file.problem,
    picture: <StoredPhoto file={file} copy="thumb" crop label={`New photo ${i + 1}`} className="size-18 shrink-0 rounded-mark" />,
  }));

  function write(next: Draft) {
    setTyped(next);
    setSent(false);
    void saveDraft(action.id, next);
  }

  async function take(step: Step): Promise<boolean> {
    setBusy(true);
    setProblem('');
    const saved = await takeStep(action, step);
    setBusy(false);
    if (!saved) setProblem(notKept);
    return saved;
  }

  async function send() {
    const step = stepOf(draft, action);
    if (!(await take({ step, text: draft.text.trim(), date: step === 'fixed' ? draft.date : '', photos: photos.map(({ id }) => id) }))) return;
    setTyped(null);
    setSent(true);
  }

  const remove = (id: string) => void removeFixPhoto(photos.find((photo) => photo.id === id)!);
  const unsent = waiting ? (offline ? 'Saved on this device. It is sent when there is a connection.' : 'Saved on this device, and on its way.') : '';

  let footer: ReactNode = null;
  if (status === 'waiting' && may.approve && !gone) {
    footer = (
      <div className="grid grid-cols-2 gap-2">
        <Button look="secondary" disabled={busy} onClick={() => setAsking('send_back')}>
          Send back
        </Button>
        <Button disabled={busy} onClick={() => take({ step: 'approve' })}>
          Approve
        </Button>
      </div>
    );
  } else if (sent && !started) footer = <Sent action={action} unsent={unsent} where={leave} />;
  else if (working) footer = <SendFix action={action} now={now} draft={draft} photos={shownPhotos} busy={busy} onSend={send} />;

  return (
    <Frame
      title={status === 'closed' ? 'Action' : 'Fix action'}
      detail={action.siteName}
      footer={
        (footer || problem) && (
          <>
            <Notice look="problem">{problem}</Notice>
            {footer}
          </>
        )
      }
    >
      <SignedOut />
      {gone && <p className="border-b border-hairline bg-tint px-4 py-3 text-small">You cannot change this action any more. Somebody else may have it now, or it was taken away.</p>}
      {refused.length > 0 && <NotSent action={action} refused={refused} again={mayWork} onAgain={() => setTyped(null)} />}
      {waiting && !sent && <p className="border-b border-hairline bg-tint px-4 py-3 text-small">{unsent}</p>}
      {may.approve && action.emailProblem && <p className="border-b border-hairline bg-fail-tint px-4 py-3 text-small break-words text-fail">{`The last email to ${action.fixerName} was not sent. ${action.emailProblem}`}</p>}
      <ActionProblem action={action} now={now} Shot={StoredShot} />
      <LastWord action={action} now={now} />
      <MoreTime action={action} now={now} mayAsk={mayWork && !may.approve} onAsk={(date, text) => take({ step: 'ask_time', date, text: text.trim() })} />
      {request && may.approve && !gone && (
        <div className="flex flex-col gap-2 border-b border-hairline bg-surface p-4">
          <Button disabled={busy} onClick={() => take({ step: 'answer_time', answer: 'yes' })}>
            {`Give until ${siteDay(request.date, timeZone, now)}`}
          </Button>
          <div className="grid grid-cols-2 gap-2">
            <Button look="secondary" disabled={busy} onClick={() => setAsking('other')}>
              Another date
            </Button>
            <Button look="secondary" disabled={busy} onClick={() => setAsking('no')}>
              No more time
            </Button>
          </div>
        </div>
      )}
      {working ? (
        <FixForm
          action={action}
          now={now}
          draft={draft}
          onDraft={write}
          photos={shownPhotos}
          onAdd={(chosen) => {
            setSent(false);
            return addFixPhotos(action.id, action.fix.length + photos.length, chosen);
          }}
          onRemove={remove}
        />
      ) : (
        started && (
          <section aria-label="Not sent" className="flex flex-col gap-3 border-b border-hairline bg-surface p-4">
            <p className="font-semibold">You wrote this and did not send it</p>
            {draft.text && <p className="break-words whitespace-pre-line">{draft.text}</p>}
            {shownPhotos.length > 0 && <div className="flex flex-wrap gap-2">{shownPhotos.map(({ id, picture }) => <span key={id}>{picture}</span>)}</div>}
            <Button
              look="secondary"
              onClick={() => {
                write(noDraft);
                for (const { id } of photos) remove(id);
              }}
            >
              Remove it
            </Button>
          </section>
        )
      )}
      {may.approve && !gone && (
        <div className="flex flex-col gap-2 bg-surface px-4 pt-2 pb-4 empty:hidden">
          {mayWork && !working && (
            <Button look="secondary" onClick={() => setUnfolded(true)}>
              Write about the fix
            </Button>
          )}
          {isOpen(action) && (
            <Button look="secondary" onClick={() => setAsking('reminder')}>
              Send reminder
            </Button>
          )}
          {action.remindedAt && <p className="text-small text-secondary">{`Last reminder ${eventTime({ at: action.remindedAt, phoneAt: '' }, timeZone, now)}`}</p>}
          {isOpen(action) && !request && (
            <Button look="secondary" disabled={busy} onClick={() => setAsking('change_date')}>
              Change date
            </Button>
          )}
          {isOpen(action) && (
            <Button look="secondary" disabled={busy} onClick={() => setAsking('fixer')}>
              Give it to somebody else
            </Button>
          )}
          {status !== 'closed' && action.byLink && (
            <Button look="secondary" disabled={busy} onClick={() => take({ step: 'new_link' })}>
              Send a new link
            </Button>
          )}
          {status === 'closed' && (
            <Button look="secondary" disabled={busy} onClick={() => setAsking('open_again')}>
              Open again
            </Button>
          )}
        </div>
      )}
      <History action={action} now={now} Shot={StoredShot} />
      {asking === 'send_back' && <StepSheet {...sendBack} onSend={(text) => take({ step: 'send_back', text: text.trim() })} onClose={() => setAsking(null)} />}
      {asking === 'open_again' && (
        <StepSheet title="Open again" label="Why it is open again" button="Open again" onSend={(text) => take({ step: 'open_again', text: text.trim() })} onClose={() => setAsking(null)} />
      )}
      {asking === 'other' && (
        <StepSheet
          title="Another date"
          label="Comment"
          button="Give this date"
          date={{ label: 'New due date', min: today }}
          onSend={(text, date) => take({ step: 'answer_time', answer: 'other', date, text: text.trim() })}
          onClose={() => setAsking(null)}
        />
      )}
      {asking === 'no' && (
        <StepSheet title="No more time" label="Why not" button="Send answer" onSend={(text) => take({ step: 'answer_time', answer: 'no', text: text.trim() })} onClose={() => setAsking(null)} />
      )}
      {asking === 'change_date' && (
        <StepSheet
          title="Change date"
          label="Comment"
          button="Change date"
          date={{ label: 'New due date', min: today, not: action.dueDate }}
          onSend={(text, date) => take({ step: 'change_date', date, text: text.trim() })}
          onClose={() => setAsking(null)}
        />
      )}
      {asking === 'reminder' && (
        <WithConnection load={() => import('./ReminderSheet')} onClose={() => setAsking(null)}>
          {({ ReminderSheet }) => <ReminderSheet actions={[action.id]} onSent={() => void fetchAction(action.id)} onClose={() => setAsking(null)} />}
        </WithConnection>
      )}
      {asking === 'fixer' && <FixerSheet action={action} onSend={take} onClose={() => setAsking(null)} />}
    </Frame>
  );
}

type FixerProps = { action: OpenAction['action']; onSend: (step: Step) => Promise<boolean>; onClose: () => void };

function FixerSheet({ action, onSend, onClose }: FixerProps) {
  const session = useSession();
  const [fixer, setFixer] = useState<Fixer>({ outside: action.fixerEmail !== '', userId: action.fixerUserId, email: action.fixerEmail });
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const { fixerUserId, fixerEmail } = fixerIds(fixer);
  const same = fixerUserId === action.fixerUserId && fixerEmail === action.fixerEmail;
  const missing = fixerProblem(fixer, session.people);

  async function send(close: () => void) {
    setBusy(true);
    if (await onSend({ step: 'fixer', fixerUserId, fixerEmail, text: fixerName(fixer, session) || fixerEmail })) return close();
    setBusy(false);
    setFailed(true);
  }

  return (
    <Sheet labelledBy="new-fixer" onClose={onClose}>
      {(close) => (
        <>
          <h2 id="new-fixer" className="text-section font-semibold">
            Give it to somebody else
          </h2>
          <FixerField value={fixer} onChange={setFixer} />
          <p className="text-small break-words text-secondary">{`${action.fixerName} cannot change it after that.`}</p>
          <Notice look="problem">{failed && notKept}</Notice>
          <Button disabled={busy || same || missing !== ''} onClick={() => send(close)}>
            {missing || 'Give it to them'}
          </Button>
          <Button look="secondary" onClick={close}>
            Cancel
          </Button>
        </>
      )}
    </Sheet>
  );
}

type NotSentProps = Pick<OpenAction, 'action' | 'refused'> & { again: boolean; onAgain: () => void };

// What the server did not take, with the reason and everything that was in it.
function NotSent({ action, refused, again, onAgain }: NotSentProps) {
  const [removing, setRemoving] = useState(false);
  const now = useNow();
  return (
    <section aria-label="Could not be sent" className="flex flex-col gap-3 border-b border-hairline bg-surface p-4">
      <div>
        <p className="font-semibold text-fail">Could not be sent</p>
        <p className="break-words">{refused[0]!.problem}</p>
      </div>
      {refused.map(({ change: { id, step, text, date, answer, photos } }) => (
        <div key={id} className="flex flex-col gap-2 border-l-2 border-control pl-3">
          <p className="font-medium break-words">{eventText({ what: step, text, date: date || action.askedDate || action.dueDate, ...(answer && { answer }) }, action.timeZone, now)}</p>
          {text && step !== 'fixer' && <p className="break-words whitespace-pre-line">{text}</p>}
          <Shots photos={photos.map((id) => ({ id, width: 0, height: 0, marks: [], eventId: '' }))} label="Photo not sent" Shot={StoredShot} />
        </div>
      ))}
      <p className="text-small text-secondary">It is still on this device.</p>
      <div className="flex flex-wrap gap-2">
        {again && refused.some(({ change }) => isWork(change.step)) && (
          <Button
            look="secondary"
            onClick={async () => {
              await workAgain(action.id);
              onAgain();
            }}
          >
            Use it again
          </Button>
        )}
        <Button look="secondary" onClick={() => setRemoving(true)}>
          Remove
        </Button>
      </div>
      {removing && (
        <Sheet labelledBy="remove-unsent" onClose={() => setRemoving(false)}>
          {(close) => (
            <>
              <h2 id="remove-unsent" className="text-section font-semibold">
                Remove what was not sent?
              </h2>
              <p>The text and the photos will be gone from this device. This cannot be undone.</p>
              <Button onClick={close}>Keep it</Button>
              <Button look="secondary" onClick={() => dropRefused(action.id)}>
                Remove
              </Button>
            </>
          )}
        </Sheet>
      )}
    </section>
  );
}
