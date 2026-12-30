import { memo, useEffect, useReducer, useRef, type PointerEvent } from 'react';
import { useLine } from '../drawing';
import { validStrokes } from '../validation';

type Strokes = number[][][];

const width = 356;
const height = 132;
// The server takes no more points than this.
const maxPoints = 10_000;

// What is in a box to sign in: what was saved, or what was drawn since, until that is saved too. onChange gets a
// signature, or nothing when it is cleared. Dots only stay in the box, until a line makes them a signature.
export function useStrokes(saved: Strokes, onChange: (strokes: Strokes) => void) {
  const drawn = useRef<Strokes | null>(null);
  const [, redraw] = useReducer((times: number) => times + 1, 0);
  useEffect(() => {
    if (drawn.current && JSON.stringify(drawn.current) === JSON.stringify(saved)) drawn.current = null;
  });

  function set(strokes: Strokes) {
    drawn.current = strokes;
    redraw();
    if (strokes.length === 0 || validStrokes(strokes)) onChange(strokes);
  }

  return {
    strokes: drawn.current ?? saved,
    add: (stroke: number[][]) => {
      const strokes = [...(drawn.current ?? saved), stroke];
      if (strokes.flat().length <= maxPoints) set(strokes);
    },
    clear: () => set([]),
  };
}

type Props = { label: string; strokes: Strokes; onStroke: (stroke: number[][]) => void };

// A box to sign in with a finger, a pen or a mouse.
export function SignaturePad({ label, strokes, onStroke }: Props) {
  const { line, pointer } = useLine<number[][]>({
    begin: (e) => [pointOf(e)],
    add: (line, e) => {
      const point = pointOf(e);
      return String(point) === String(line.at(-1)) ? line : [...line, point];
    },
    finish: onStroke,
    cancel: onStroke,
  });

  return (
    <div className="w-full">
      <div className="relative max-w-[420px] overflow-hidden rounded-control border border-control bg-surface">
        <svg role="img" aria-label={label} viewBox={`0 0 ${width} ${height}`} className="block w-full cursor-crosshair touch-none" {...pointer}>
          <path d="M20 102h316" className="stroke-hairline" />
          <Ink strokes={strokes} />
          {line && <Ink strokes={[line]} />}
        </svg>
        {strokes.length === 0 && !line && <span className="pointer-events-none absolute top-[56%] left-5 text-secondary">Sign here</span>}
      </div>
      <div aria-live="polite">
        {strokes.length > 0 && !validStrokes(strokes) && <p className="mt-2 text-small text-secondary">Draw your signature, a dot is not enough.</p>}
      </div>
    </div>
  );
}

function pointOf(e: PointerEvent): number[] {
  const box = e.currentTarget.getBoundingClientRect();
  const round = (n: number) => Math.round(n * 10) / 10;
  return [round(((e.clientX - box.left) / box.width) * width), round(((e.clientY - box.top) / box.height) * height)];
}

export function SignaturePicture({ label, strokes }: { label: string; strokes: Strokes }) {
  return (
    <svg role="img" aria-label={label} viewBox={`0 0 ${width} ${height}`} className="block w-full max-w-60 print:max-w-44">
      <Ink strokes={strokes} />
    </svg>
  );
}

// What is there already is not worked out again while a line is drawn.
const Ink = memo(function Ink({ strokes }: { strokes: Strokes }) {
  // The first point is there twice, so that a dot shows.
  const line = strokes.map((stroke) => `M${stroke[0]}L${[stroke[0], ...stroke].join(' ')}`).join('');
  return <path d={line} fill="none" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" className="stroke-ink" />;
});
