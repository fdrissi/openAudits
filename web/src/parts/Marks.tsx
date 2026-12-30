import type { Mark } from '../api/types';
import { arrowHead, colourOf, unitOf } from '../marks';

type Props = { marks: Mark[]; width: number; height: number; crop?: boolean };

// What is drawn on a photo, over the whole of it. Everything that shows a photo draws it with this, on the phone,
// in the report and on paper. crop goes with a picture that is cut to fill its frame.
export function Marks({ marks, width, height, crop = false }: Props) {
  if (marks.length === 0 || width === 0) return null;
  const size = { width, height };
  return (
    <svg
      aria-hidden="true"
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio={crop ? 'xMidYMid slice' : 'xMidYMid meet'}
      className="pointer-events-none absolute inset-0 size-full"
    >
      {marks.map((mark, i) => (mark.kind === 'text' ? <Label key={i} mark={mark} size={size} /> : <Line key={i} mark={mark} size={size} />))}
    </svg>
  );
}

type OneMark = { mark: Mark; size: { width: number; height: number } };

function Line({ mark: { kind, colour, points }, size }: OneMark) {
  // Under a finger that has not moved yet.
  if (points.length < 2) return null;
  const head = kind === 'arrow' ? arrowHead(points, size).map((end) => `M${points.at(-1)}L${end}`) : [];
  return (
    <path
      d={`M${points.join('L')}${head.join('')}`}
      fill="none"
      stroke={colourOf(colour).hex}
      strokeWidth={6 * unitOf(size)}
      strokeLinecap="round"
      strokeLinejoin="round"
    />
  );
}

const fontSize = 16;

// A word on a label of its colour, around the point where it was put and never over the edge of the photo.
function Label({ mark: { colour, points, text }, size }: OneMark) {
  const { hex, ink } = colourOf(colour);
  const natural = widthOf(text);
  // Smaller when it is wider than the photo.
  const unit = Math.min(unitOf(size), size.width / (natural + 16));
  const [width, height] = [(natural + 16) * unit, 32 * unit];
  const within = (middle: number, length: number, side: number) => Math.min(Math.max(0, middle - length / 2), Math.max(0, side - length));
  const [x, y] = [within(points[0]![0]!, width, size.width), within(points[0]![1]!, height, size.height)];
  return (
    <>
      <rect x={x} y={y} width={width} height={height} rx={4 * unit} fill={hex} />
      <text
        x={x + 8 * unit}
        y={y + 21.5 * unit}
        // Fits the label with any font.
        textLength={natural * unit}
        lengthAdjust="spacingAndGlyphs"
        fontSize={fontSize * unit}
        fill={ink}
        className="font-sans font-semibold whitespace-pre"
      >
        {text}
      </text>
    </>
  );
}

let pen: CanvasRenderingContext2D | null = null;

function widthOf(text: string): number {
  pen ??= document.createElement('canvas').getContext('2d')!;
  pen.font = `600 ${fontSize}px 'Public Sans', 'Helvetica Neue', Arial, sans-serif`;
  return Math.ceil(pen.measureText(text).width);
}
