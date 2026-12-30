import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import { useNavigate } from 'react-router';
import { ApiError, request } from '../api/client';
import type { Draft, NewChecklist as Body, Starter } from '../api/types';
import { newId } from '../ids';
import { counted } from '../setup';
import { Choice } from './Choice';
import { FileRows, FromFile, type Looked } from './FromFile';
import { NameForm } from './NameForm';
import { Notice } from './Notice';
import { Panel } from './Panel';

const ways = [
  { value: 'starter', label: 'From a starter' },
  { value: 'blank', label: 'Blank' },
  { value: 'file', label: 'From a file' },
] as const;

// Makes a checklist in one of a few ways and opens it in the builder.
export function NewChecklist() {
  const navigate = useNavigate();
  const [way, setWay] = useState<(typeof ways)[number]['value']>('starter');
  // Kept while the person looks at another way.
  const [looked, setLooked] = useState<Looked | null>(null);
  // The id that belongs to each thing to make one from, the same when it is sent again, so that it is made once.
  const ids = useRef(new Map<string, string>());

  async function make(from: string, body: Body) {
    if (!ids.current.has(from)) ids.current.set(from, newId());
    const id = ids.current.get(from)!;
    await request<Draft>('PUT', `/api/setup/checklists/${id}`, body);
    await navigate(`/checklists/${id}`);
  }

  return (
    <div className="flex flex-col gap-4">
      <Panel aria-labelledby="new-checklist" className="flex max-w-[860px] flex-col gap-5 p-4">
        <h2 id="new-checklist" className="text-section font-semibold">
          New checklist
        </h2>
        <Choices label="How to start">
          {ways.map(({ value, label }) => (
            <Choice key={value} chosen={way === value} onChoose={() => setWay(value)}>
              {label}
            </Choice>
          ))}
        </Choices>
        {way === 'starter' && <Starters onUse={(starter, name) => make(starter, { name, starter })} />}
        {way === 'blank' && <NameForm name="" autoFocus submit="Create draft" onSubmit={(name) => make('', { name })} />}
        {way === 'file' && <FromFile looked={looked} onLooked={setLooked} onUse={make} />}
      </Panel>
      {way === 'file' && looked && <FileRows key={looked.file.sha256} preview={looked.preview} />}
    </div>
  );
}

function Choices({ label, children }: { label: string; children: ReactNode }) {
  const id = useId();
  return (
    <div className="flex flex-col gap-2">
      <span id={id} className="text-small font-medium text-secondary">
        {label}
      </span>
      <div role="group" aria-labelledby={id} className="flex flex-wrap gap-2">
        {children}
      </div>
    </div>
  );
}

function Starters({ onUse }: { onUse: (id: string, name: string) => Promise<void> }) {
  const [starters, setStarters] = useState<Starter[]>([]);
  const [chosen, setChosen] = useState(0);
  const [problem, setProblem] = useState('');

  useEffect(() => {
    request<Starter[]>('GET', '/api/setup/starters').then(setStarters, (error: unknown) => {
      if (!(error instanceof ApiError)) throw error;
      setProblem(error.message);
    });
  }, []);

  const starter = starters[chosen];
  if (!starter) return <Notice look="problem">{problem}</Notice>;
  return (
    <>
      <Choices label="Starter">
        {starters.map(({ id, name }, i) => (
          <Choice key={id} chosen={i === chosen} onChoose={() => setChosen(i)}>
            {name}
          </Choice>
        ))}
      </Choices>
      <p>
        {starter.about} {counted(starter.questions, 'question')}, and you can change all of them.
      </p>
      <NameForm key={starter.id} name={starter.newName} submit="Use this starter" onSubmit={(name) => onUse(starter.id, name)}>
        <p className="text-small text-secondary">This is a place to start, not advice on the law. Check the questions against the rules that apply to you before you publish.</p>
      </NameForm>
      <div className="flex flex-col gap-4 border-t border-hairline pt-4">
        <h3 className="font-semibold">What it asks</h3>
        {starter.sections.map(({ name, questions }) => (
          <section key={name} aria-label={name} className="flex flex-col gap-1">
            <h4 className="text-small font-semibold text-secondary">{name}</h4>
            <ul className="flex list-disc flex-col gap-1 pl-5">
              {questions.map((text) => (
                <li key={text}>{text}</li>
              ))}
            </ul>
          </section>
        ))}
      </div>
    </>
  );
}
