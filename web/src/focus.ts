import { useRef } from 'react';

// Moves the person on once the page is drawn, by the id of an element. In a field the text is selected, so that the
// name that a new section comes with is typed over.
export function useFocus(): [(id: string) => void, () => void] {
  const next = useRef('');
  return [
    (id) => {
      next.current = id;
    },
    () => {
      const element = document.getElementById(next.current);
      element?.focus();
      if (element instanceof HTMLInputElement) element.select();
      next.current = '';
    },
  ];
}
