import { useRef, useState, type PointerEvent } from 'react';

type Rules<Line> = {
  begin: (e: PointerEvent) => Line | null;
  // Gives the same line back when there is nothing to add.
  add: (line: Line, e: PointerEvent) => Line;
  finish: (line: Line) => void;
  // The browser took the finger away, for a gesture of its own.
  cancel?: (line: Line) => void;
};

// A line under one finger, a pen or the main button of a mouse. Its points come faster than the page is drawn, so the
// line itself is in the ref, and the state only shows it.
export function useLine<Line>({ begin, add, finish, cancel }: Rules<Line>) {
  const now = useRef<{ pointer: number; line: Line } | null>(null);
  const [line, show] = useState<Line | null>(null);

  function set(pointer: number, line: Line) {
    now.current = { pointer, line };
    show(line);
  }

  function follow(e: PointerEvent) {
    if (now.current?.pointer === e.pointerId) set(e.pointerId, add(now.current.line, e));
  }

  function end(e: PointerEvent, then?: (line: Line) => void) {
    if (now.current?.pointer !== e.pointerId) return;
    const { line } = now.current;
    now.current = null;
    show(null);
    then?.(line);
  }

  return {
    line,
    pointer: {
      onPointerDown: (e: PointerEvent) => {
        if (now.current || !e.isPrimary || e.button !== 0) return;
        const line = begin(e);
        if (line === null) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        set(e.pointerId, line);
      },
      onPointerMove: follow,
      onPointerUp: (e: PointerEvent) => {
        follow(e);
        end(e, finish);
      },
      onPointerCancel: (e: PointerEvent) => end(e, cancel),
    },
  };
}
