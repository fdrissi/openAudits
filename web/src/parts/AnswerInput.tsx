import { useId, useState } from 'react';
import type { Answer, AuditAnswer, Question } from '../api/types';
import { judge } from '../scoring';
import { maxText, readStrokes, validStrokes } from '../validation';
import { limitsText } from '../wording';
import { Button } from './Button';
import { controlLook } from './Field';
import { Icon, type IconName } from './Icon';
import { SignaturePad, useStrokes } from './SignaturePad';

type Value = AuditAnswer['value'];
type Props = { question: Question; value: Value; labelledBy: string; onAnswer: (value: Value) => void };

export type Kind = 'passed' | 'failed' | 'notApplicable';

export const kindIcon: Record<Kind, IconName> = { passed: 'pass', failed: 'fail', notApplicable: 'notApplicable' };

export function kindOf(question: Question, answer: Answer): Kind {
  return judge(question, answer.id).how as Kind;
}

const chosenLook: Record<Kind, string> = {
  passed: 'aria-pressed:border-pass aria-pressed:bg-pass-tint aria-pressed:text-pass',
  failed: 'aria-pressed:border-fail aria-pressed:bg-fail-tint aria-pressed:text-fail',
  notApplicable: 'aria-pressed:border-na aria-pressed:bg-na-tint aria-pressed:text-na',
};

// The controls for one answer, by the type of its question.
export function AnswerInput(props: Props) {
  switch (props.question.type) {
    case 'buttons':
      return <Buttons {...props} />;
    case 'list':
      return <List {...props} />;
    case 'radio':
    case 'checkbox':
      return <Marks {...props} />;
    case 'number':
    case 'temperature':
      return <NumberInput {...props} />;
    case 'date':
    case 'datetime':
      return <DateInput {...props} />;
    case 'signature':
      return <SignatureInput {...props} />;
    case 'text':
      return <TextInput {...props} />;
    default:
      return null;
  }
}

// Choosing the chosen answer again takes it away.
const flip = (value: Value, id: string) => (value === id ? null : id);

function Buttons({ question, value, labelledBy, onAnswer }: Props) {
  const { answers } = question;
  return (
    <div role="group" aria-labelledby={labelledBy} className={`grid gap-2 ${answers.length % 3 === 0 ? 'grid-cols-3' : 'grid-cols-2'}`}>
      {answers.map((answer) => {
        const kind = kindOf(question, answer);
        return (
          <button
            key={answer.id}
            type="button"
            aria-pressed={value === answer.id}
            onClick={() => onAnswer(flip(value, answer.id))}
            className={`flex min-h-12 min-w-0 items-center justify-center gap-2 rounded-control border border-hairline bg-surface px-2 font-medium aria-pressed:font-semibold ${chosenLook[kind]}`}
          >
            <Icon name={kindIcon[kind]} />
            <span className="min-w-0 break-words">{answer.name}</span>
          </button>
        );
      })}
    </div>
  );
}

function List({ question, value, labelledBy, onAnswer }: Props) {
  return (
    <div className="relative">
      <select
        aria-labelledby={labelledBy}
        value={value ?? ''}
        onChange={(e) => onAnswer(e.target.value || null)}
        className={`${controlLook} appearance-none pr-9 pl-3 text-ellipsis`}
      >
        <option value="">Choose an answer</option>
        {question.answers.map((answer) => (
          <option key={answer.id} value={answer.id}>
            {answer.name}
          </option>
        ))}
      </select>
      <Icon name="chevron" className="pointer-events-none absolute top-3.5 right-3 text-secondary" />
    </div>
  );
}

function Marks({ question, value, labelledBy, onAnswer }: Props) {
  return (
    <div role={question.type === 'radio' ? 'radiogroup' : 'group'} aria-labelledby={labelledBy} className="rounded-control border border-hairline">
      {question.answers.map((answer) => (
        <label key={answer.id} className="flex min-h-12 items-center gap-3 border-t border-hairline px-3 py-2 first:border-t-0">
          <input
            type={question.type}
            name={question.id}
            checked={value === answer.id}
            // A radio button says nothing when it is chosen again, so the click is what counts.
            onClick={() => onAnswer(flip(value, answer.id))}
            onChange={() => {}}
            className="size-5 shrink-0 accent-link"
          />
          <span className="min-w-0 break-words">{answer.name}</span>
        </label>
      ))}
    </div>
  );
}

function TextInput({ value, labelledBy, onAnswer }: Props) {
  const [text, setText] = useState(String(value ?? ''));
  return (
    <textarea
      rows={2}
      aria-labelledby={labelledBy}
      maxLength={maxText}
      value={text}
      onChange={(e) => {
        setText(e.target.value);
        onAnswer(e.target.value || null);
      }}
      className="w-full rounded-control border border-control bg-surface px-3 py-2"
    />
  );
}

function NumberInput({ question, value, labelledBy, onAnswer }: Props) {
  const [text, setText] = useState(String(value ?? ''));
  const [left, setLeft] = useState(false);
  const hint = useId();
  const wrong = left && text.trim() !== '' && readNumber(text) === null;
  const limits = limitsText(question);
  const outside = judge(question, value).how === 'failed';
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-3">
        <input
          type="text"
          // The number keys of an iPhone have no minus sign.
          inputMode={question.min !== null && question.min >= 0 ? 'decimal' : 'text'}
          autoComplete="off"
          aria-labelledby={labelledBy}
          aria-describedby={hint}
          aria-invalid={wrong || undefined}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setLeft(false);
            onAnswer(readNumber(e.target.value));
          }}
          onBlur={() => setLeft(true)}
          className={`${controlLook} max-w-40 px-3`}
        />
        {question.unit && <span className="text-secondary">{question.unit}</span>}
      </div>
      <p id={hint} aria-live="polite" className={`text-small ${wrong || outside ? 'font-semibold text-fail' : 'text-secondary'}`}>
        {wrong ? 'Enter a number, such as 4.5' : outside ? `Outside the limits. ${limits}` : limits}
      </p>
    </div>
  );
}

// Takes a comma or a point. Null when it is not a number.
export function readNumber(text: string): number | null {
  const plain = text.trim().replace(',', '.');
  return /^-?\d{1,15}(\.\d{1,10})?$/.test(plain) ? Number(plain) : null;
}

function DateInput({ question, value, labelledBy, onAnswer }: Props) {
  return (
    <input
      type={question.type === 'date' ? 'date' : 'datetime-local'}
      aria-labelledby={labelledBy}
      defaultValue={String(value ?? '')}
      onChange={(e) => onAnswer(e.target.value || null)}
      className={`${controlLook} max-w-64 px-3`}
    />
  );
}

function SignatureInput({ value, onAnswer }: Props) {
  const saved = typeof value === 'string' ? readStrokes(value) : null;
  const { strokes, add, clear } = useStrokes(validStrokes(saved) ? saved : [], (next) => {
    if (next.length > 0) onAnswer(JSON.stringify(next));
    else if (value !== null) onAnswer(null);
  });
  return (
    <div className="flex flex-col items-start">
      <SignaturePad label="Signature box" strokes={strokes} onStroke={add} />
      <Button look="text" className="-ml-2" disabled={strokes.length === 0} onClick={clear}>
        Clear
      </Button>
    </div>
  );
}
