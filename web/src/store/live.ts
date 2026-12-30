import { liveQuery } from 'dexie';
import { useEffect, useState } from 'react';

// What a question to the phone's store gives, asked again whenever that changes. Undefined until the first
// answer. key names the question: another key is another question.
export function useLive<T>(key: string, query: () => Promise<T>): T | undefined {
  const [state, setState] = useState<{ key: string; value?: T; error?: unknown }>({ key });
  useEffect(() => {
    const subscription = liveQuery(query).subscribe({
      next: (value) => setState({ key, value }),
      error: (error: unknown) => setState({ key, error }),
    });
    return () => subscription.unsubscribe();
    // query is a new function at every render, and key says when it asks something else.
  }, [key]);
  if (state.key !== key) return undefined;
  if (state.error !== undefined) throw state.error;
  return state.value;
}
