import { useState, type PointerEvent } from 'react';
import { Navigate, useNavigate, useParams } from 'react-router';
import type { Mark, MarkColour, MarkKind } from '../api/types';
import { useLine } from '../drawing';
import { colours, longer, maxMarkText, pointIn, withMark } from '../marks';
import { useOpenAudit, useWork } from '../openAudit';
import { Button } from '../parts/Button';
import { controlLook } from '../parts/Field';
import { Icon } from '../parts/Icon';
import { StoredPhoto } from '../parts/Photo';
import { Screen } from '../parts/Screen';
import type { LocalFile } from '../store/db';
import { saveMarks } from '../store/files';
import { numbered } from '../wording';

const tools: { kind: MarkKind; name: string }[] = [
  { kind: 'pen', name: 'Pen' },
  { kind: 'arrow', name: 'Arrow' },
  { kind: 'text', name: 'Text' },
];

export function Annotate() {
  const audit = useOpenAudit();
  const { fileId } = useParams();
  const work = useWork(audit);
  if (!work) return null;
  const file = [...work.files.values()].flat().find(({ id }) => id === fileId);
  const number = numbered(audit.content).find(({ question }) => question.id === file?.questionId)?.number;
  // A photo that this phone cannot show cannot be drawn on.
  if (!file || !number || file.width === 0) return <Navigate to={`/audits/${audit.id}`} replace />;
  return <Drawing file={file} number={number} />;
}

function Drawing({ file, number }: { file: LocalFile; number: number }) {
  const navigate = useNavigate();
  const back = `/audits/${file.auditId}?question=${file.questionId}`;
  const [marks, setMarks] = useState(file.marks);
  const [tool, setTool] = useState<MarkKind>('pen');
  const [colour, setColour] = useState<MarkColour>('red');
  const [text, setText] = useState('');
  const { width, height } = file;

  function pointOf(e: PointerEvent): number[] {
    return pointIn(e.currentTarget.getBoundingClientRect(), file, e.clientX, e.clientY);
  }

  function place(point: number[]) {
    const next = withMark(marks, { kind: 'text', colour, points: [point], text: text.trim() });
    if (next === marks) return;
    setMarks(next);
    setText('');
  }

  const { line, pointer } = useLine<Mark>({
    begin: (e) => {
      if (tool !== 'text') return { kind: tool, colour, points: [pointOf(e)], text: '' };
      place(pointOf(e));
      return null;
    },
    add: (line, e) => ({ ...line, points: line.kind === 'arrow' ? [line.points[0]!, pointOf(e)] : longer(line.points, pointOf(e), file) }),
    finish: (line) => setMarks((marks) => withMark(marks, line)),
  });

  async function save() {
    if (marks === file.marks || (await saveMarks(file.id, marks))) await navigate(back, { replace: true });
  }

  return (
    <Screen
      title="Mark up photo"
      back={{ to: back, label: 'Discard and go back', icon: 'fail' }}
      aside={
        <button
          type="button"
          aria-label="Undo"
          disabled={marks.length === 0}
          onClick={() => setMarks(marks.slice(0, -1))}
          className="-mr-3 grid size-12 shrink-0 place-items-center rounded-control disabled:text-control"
        >
          <Icon name="undo" />
        </button>
      }
      className="[container-type:size] grid place-items-center overflow-hidden bg-photo"
      footer={
        <>
          <div role="group" aria-label="Tool" className="grid grid-cols-3 gap-2 max-[18rem]:grid-cols-2">
            {tools.map(({ kind, name }) => (
              <button
                key={kind}
                type="button"
                aria-pressed={tool === kind}
                onClick={() => setTool(kind)}
                className="flex min-h-12 items-center justify-center gap-2 rounded-control border border-control bg-surface px-2 font-medium aria-pressed:border-link aria-pressed:bg-tint aria-pressed:text-link"
              >
                <Icon name={kind} />
                {name}
              </button>
            ))}
          </div>
          {tool === 'text' && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                // Without a finger it goes in the middle.
                place([Math.round(width / 2), Math.round(height / 2)]);
              }}
            >
              <input
                aria-label="Text to place"
                placeholder="Type, then tap the photo"
                autoComplete="off"
                enterKeyHint="done"
                maxLength={maxMarkText}
                value={text}
                onChange={(e) => setText(e.target.value)}
                className={`${controlLook} px-3`}
              />
            </form>
          )}
          <div role="group" aria-label="Colour" className="flex gap-2">
            {colours.map(({ value, name, hex }) => (
              <button
                key={value}
                type="button"
                aria-label={name}
                aria-pressed={colour === value}
                onClick={() => setColour(value)}
                className="grid size-12 place-items-center rounded-control border-2 border-transparent aria-pressed:border-link"
              >
                <span className="size-8 rounded-mark border border-control" style={{ background: hex }} />
              </button>
            ))}
          </div>
          <Button onClick={save}>{`Attach to question ${number}`}</Button>
        </>
      }
    >
      <div
        data-photo
        {...pointer}
        // The browser would start to drag the picture itself, or offer to save it.
        className="cursor-crosshair touch-none select-none [&_img]:pointer-events-none"
        style={{ width: `min(100cqw, 100cqh * ${width / height})` }}
      >
        <StoredPhoto file={{ ...file, marks: line ? [...marks, line] : marks }} copy="full" label={`Photo of question ${number}`} />
      </div>
    </Screen>
  );
}
