import { useId, useState, type ReactNode } from 'react';
import { ApiError } from '../api/client';
import { Button } from './Button';
import { Panel } from './Panel';
import { TextField } from './TextField';

type Props = {
  name: string;
  // What is wrong before anything was typed.
  problem?: string;
  submit: string;
  autoFocus?: boolean;
  // What it throws is said beside the field.
  onSubmit: (name: string) => Promise<void>;
  onClose?: () => void;
  // What to know before the button is used.
  children?: ReactNode;
};

// Asks for the name of a checklist.
export function NameForm({ name: before, problem: first = '', submit, autoFocus = false, onSubmit, onClose, children }: Props) {
  const [name, setName] = useState(before);
  const [problem, setProblem] = useState(first);
  const [busy, setBusy] = useState(false);

  async function send() {
    if (busy) return;
    if (name.trim() === '') return setProblem('Give the checklist a name.');
    setBusy(true);
    try {
      await onSubmit(name);
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.detail.fields.name ?? error.message);
      setBusy(false);
    }
  }

  return (
    <form
      noValidate
      className="flex max-w-[588px] flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault();
        void send();
      }}
    >
      <TextField
        label="Name"
        required
        autoFocus={autoFocus}
        autoComplete="off"
        value={name}
        error={problem}
        onChange={(value) => {
          setName(value);
          setProblem('');
        }}
      />
      {children}
      <div className="flex flex-wrap gap-3">
        <Button type="submit" aria-disabled={busy}>
          {submit}
        </Button>
        {onClose && (
          <Button look="secondary" onClick={onClose}>
            Cancel
          </Button>
        )}
      </div>
    </form>
  );
}

export function NamePanel({ title, ...rest }: Props & { title: string }) {
  const id = useId();
  return (
    <Panel aria-labelledby={id} className="flex max-w-[620px] flex-col gap-4 p-4">
      <h2 id={id} className="text-section font-semibold">
        {title}
      </h2>
      <NameForm autoFocus {...rest} />
    </Panel>
  );
}
