import type { PriorityColour } from '../api/types';

const looks: Record<PriorityColour, string> = { red: 'bg-fail', amber: 'bg-warning', blue: 'bg-blue', green: 'bg-pass', grey: 'bg-na' };

// The colour of a priority. Its name is always beside it.
export function PriorityMark({ colour }: { colour: PriorityColour }) {
  return <span aria-hidden="true" className={`inline-block size-4 shrink-0 rounded-mark ${looks[colour]}`} />;
}
