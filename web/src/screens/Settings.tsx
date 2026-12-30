import { useState, type ReactNode } from 'react';
import { useNavigate } from 'react-router';
import { ApiError } from '../api/client';
import type { PhotoQuality, Settings as OwnSettings } from '../api/types';
import { may } from '../companies';
import { useConnection } from '../connection';
import { dayInWords, timeAt } from '../dates';
import { AuditRows } from '../parts/AuditRows';
import { Button } from '../parts/Button';
import { ChangePassword } from '../parts/ChangePassword';
import { Notice } from '../parts/Notice';
import { Panel } from '../parts/Panel';
import { PhoneFrame } from '../parts/PhoneFrame';
import { SaveCopy } from '../parts/SaveCopy';
import { SelectField } from '../parts/SelectField';
import { SignaturePad, useStrokes } from '../parts/SignaturePad';
import { SignOut } from '../parts/SignOut';
import { TextField } from '../parts/TextField';
import { Unsent } from '../parts/Unsent';
import { WebFrame } from '../parts/WebFrame';
import { ZonePicker } from '../parts/ZonePicker';
import { putStartAway, refresh, saveSettings, settingsOf, useSession } from '../session';
import { useLive } from '../store/live';
import { waiting } from '../store/waiting';
import { auditsHere, newestFirst } from '../useAudits';
import { useWide } from '../useWide';
import { waitingText } from '../wording';

const qualities: { value: PhotoQuality; label: string }[] = [
  { value: 'small', label: 'Small, sends fast' },
  { value: 'standard', label: 'Standard' },
  { value: 'full', label: 'Full size, uses more data' },
];

export function Settings() {
  const { me } = useSession();
  const wide = useWide();
  // Only what was changed here, so that the rest stays what the server says.
  const [changes, setChanges] = useState<Partial<OwnSettings>>({});
  const [saved, setSaved] = useState(false);
  const before = settingsOf(me);
  const now = { ...before, ...changes };
  const changed = JSON.stringify(now) !== JSON.stringify(before);
  const problem = now.firstName.trim() ? undefined : 'Enter your first name';
  const device = wide ? 'computer' : 'phone';
  const drawn = useStrokes(now.signature, (signature) => change({ signature }));

  function change(part: Partial<OwnSettings>) {
    setSaved(false);
    setChanges({ ...changes, ...part });
  }

  async function save() {
    const settings = { ...now, firstName: now.firstName.trim(), lastName: now.lastName.trim() };
    if (!(await saveSettings(settings))) return;
    setChanges({});
    setSaved(true);
  }

  const button = changed && (
    <Button disabled={Boolean(problem)} onClick={save}>
      {problem ?? 'Save changes'}
    </Button>
  );
  const note = <Notice>{saved && !changed && `Changes saved on this ${device}. They are sent by themselves.`}</Notice>;
  const sections = (
    <>
      <Unsent />
      <Section title="Your name and signature">
        <TextField label="First name" required autoComplete="given-name" maxLength={100} value={now.firstName} error={problem} onChange={(firstName) => change({ firstName })} />
        <TextField label="Last name" autoComplete="family-name" maxLength={100} value={now.lastName} onChange={(lastName) => change({ lastName })} />
        <div className="flex flex-col gap-2">
          <div className="flex max-w-[420px] items-center justify-between">
            <h3 className="font-medium">Saved signature</h3>
            <Button look="text" className="-my-3 -mr-2" disabled={drawn.strokes.length === 0} onClick={drawn.clear}>
              Clear
            </Button>
          </div>
          <SignaturePad label="Saved signature" strokes={drawn.strokes} onStroke={drawn.add} />
          <p className="text-small text-secondary">Filled in for you when you sign off. You can still sign again each time.</p>
        </div>
      </Section>
      <Section title="Photos and time">
        <SelectField label="Photo quality" options={qualities} value={now.photoQuality} onChange={(value) => change({ photoQuality: value as PhotoQuality })} />
        <div role="group" aria-label="Time zone" className="flex flex-col gap-2">
          <p className="font-medium">Time zone</p>
          <ZonePicker chosen={now.timeZone} onChoose={(timeZone) => change({ timeZone })} />
        </div>
      </Section>
      <Section title="Password">
        <ChangePassword />
      </Section>
      {may(me, 'set_up', 'everywhere') && me.startPutAway && <FirstSteps />}
      <WaitingToSend />
      <Checklists device={device} />
      {!wide && (
        <Section title="Sign out">
          <p className="text-small text-secondary">Audits waiting to send stay on this phone.</p>
          <SignOut />
        </Section>
      )}
    </>
  );

  if (wide) {
    return (
      <WebFrame title="Settings" action={button}>
        {note}
        <div className="flex max-w-[620px] flex-col gap-6">{sections}</div>
      </WebFrame>
    );
  }
  return (
    <PhoneFrame title="Settings" back={{ to: '/', label: 'Back to today' }} footer={button}>
      <div className="flex flex-col gap-4 p-4 *:empty:-mb-4">
        {note}
        {sections}
      </div>
    </PhoneFrame>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Panel aria-label={title} className="flex flex-col gap-4 p-4">
      <h2 className="text-section font-semibold">{title}</h2>
      {children}
    </Panel>
  );
}

function FirstSteps() {
  const navigate = useNavigate();
  const [problem, setProblem] = useState('');

  async function show() {
    setProblem('');
    try {
      await putStartAway(false);
      await navigate('/get-started');
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    }
  }

  return (
    <Section title="Get started">
      <p className="text-small text-secondary">You put away the first steps of setting up the company.</p>
      <Button look="secondary" onClick={show}>
        Show them again
      </Button>
      <Notice look="problem">{problem}</Notice>
    </Section>
  );
}

function WaitingToSend() {
  const { me } = useSession();
  const { offline } = useConnection();
  const rows = useLive('here', auditsHere)
    ?.filter((row) => row.sending)
    .sort(newestFirst);
  const unsent = useLive('waiting', waiting);
  if (!rows || !unsent) return null;
  const what = waitingText(unsent);
  return (
    <Section title="Waiting to send">
      {rows.length > 0 && (
        <div className="-mx-4 border-y border-hairline">
          <AuditRows rows={rows} />
        </div>
      )}
      <p className="text-small text-secondary">
        {what ? `${what.charAt(0).toUpperCase()}${what.slice(1)}. ` : 'Everything has been sent. '}
        {what && (offline ? 'Offline. It sends itself when you reconnect.' : 'It sends itself.')}
      </p>
      {what && <SaveCopy me={me} />}
    </Section>
  );
}

function Checklists({ device }: { device: string }) {
  const { checklists, fetchedAt, me } = useSession();
  const [note, setNote] = useState('');
  const [busy, setBusy] = useState(false);

  async function update() {
    setNote('');
    setBusy(true);
    try {
      await refresh();
      setNote('Up to date.');
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setNote(error.message);
    } finally {
      setBusy(false);
    }
  }

  const when = new Date(fetchedAt);
  return (
    <Section title={`Checklists on this ${device}`}>
      <ul className="-mx-4 border-t border-hairline">
        {checklists.map(({ id, name }) => (
          <li key={id} className="border-b border-hairline px-4 py-3 break-words">
            {name}
          </li>
        ))}
      </ul>
      <p className="text-small text-secondary">{`Last updated ${dayInWords(when, me.timeZone)}, ${timeAt(when, me.timeZone)}`}</p>
      <Button look="secondary" disabled={busy} onClick={update}>
        {busy ? 'Updating' : 'Update now'}
      </Button>
      <Notice>{note}</Notice>
    </Section>
  );
}
