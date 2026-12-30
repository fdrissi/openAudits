import { useSyncExternalStore } from 'react';

function widthOf(query: string) {
  const subscribe = (onChange: () => void) => {
    const list = matchMedia(query);
    list.addEventListener('change', onChange);
    return () => list.removeEventListener('change', onChange);
  };
  return () => useSyncExternalStore(subscribe, () => matchMedia(query).matches);
}

// True from the width where the web frame takes over from the phone frame.
export const useWide = widthOf('(min-width: 48rem)');

// True where what a row opens has room beside a table with many columns.
export const useBeside = widthOf('(min-width: 75rem)');

// True while the page is laid out for a printer.
export const useOnPaper = widthOf('print');
