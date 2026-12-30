import { useId, useState } from 'react';
import { maxText, validDate } from '../validation';
import { Button } from './Button';
import { Notice } from './Notice';
import { Sheet } from './Sheet';
import { TextArea } from './TextArea';
import { TextField } from './TextField';

type Props = {
  title: string;
  label: string;
  button: string;
  // Asks for a day too, another one than not. The text can then stay empty.
  date?: { label: string; min: string; not?: string };
  onSend: (text: string, date: string) => Promise<boolean>;
  onClose: () => void;
};

// Said when a step could not be kept on this device.
export const notKept = 'This was not saved. Check your connection and try again.';

// Asks for the words that a step with an action needs.
export function StepSheet({ title, label, button, date: day, onSend, onClose }: Props) {
  const id = useId();
  const [text, setText] = useState('');
  const [date, setDate] = useState('');
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const missing = day ? !validDate(date) : !text.trim();
  const wrong = !day || missing ? '' : date < day.min ? 'Pick today or a later date' : date === day.not ? 'Pick a different date' : '';

  async function send(close: () => void) {
    setBusy(true);
    setFailed(false);
    if (await onSend(text, date)) return close();
    setBusy(false);
    setFailed(true);
  }

  return (
    <Sheet labelledBy={id} onClose={onClose}>
      {(close) => (
        <>
          <h2 id={id} className="text-section font-semibold">
            {title}
          </h2>
          {day && <TextField label={day.label} type="date" required min={day.min} value={date} onChange={setDate} />}
          <TextArea label={label} required={!day} maxLength={maxText} rows={3} value={text} onChange={setText} />
          <Notice look="problem">{failed && notKept}</Notice>
          <Button disabled={busy || missing || wrong !== ''} onClick={() => send(close)}>
            {wrong || button}
          </Button>
          <Button look="secondary" onClick={close}>
            Cancel
          </Button>
        </>
      )}
    </Sheet>
  );
}

// The same words wherever a fix is sent back.
export const sendBack = { title: 'Send back', label: 'What still needs doing', button: 'Send back' };
