import { useEffect, useState } from 'react';
import { ApiError, request } from './api/client';
import { useConnection } from './connection';

// What the server says to an address. The figures of before stay until the next ones are there, or until the address
// did not work. Nothing is asked with an empty address.
export function useFigures<T>(path: string) {
  const { offline } = useConnection();
  const [loaded, setLoaded] = useState<{ path: string; figures: T } | null>(null);
  const [failed, setFailed] = useState<{ path: string; problem: string } | null>(null);
  const [tries, setTries] = useState(0);
  const again = () => setTries((n) => n + 1);

  useEffect(() => {
    if (!path) return;
    let over = false;
    request<T>('GET', path).then(
      (figures) => {
        if (over) return;
        setFailed(null);
        setLoaded({ path, figures });
      },
      (error: unknown) => {
        if (!(error instanceof ApiError)) throw error;
        if (!over) setFailed({ path, problem: error.message });
      },
    );
    return () => {
      over = true;
    };
  }, [path, tries]);
  // The connection is back.
  useEffect(() => {
    if (!offline && failed) again();
  }, [offline]);

  const problem = failed?.path === path ? failed.problem : '';
  const current = loaded?.path === path;
  return {
    figures: problem && !current ? null : (loaded?.figures ?? null),
    current,
    problem,
    // The figures are there, and asking for them once more did not work.
    old: current && problem !== '',
    again,
  };
}
