import { useSyncExternalStore } from 'react';

// What the last real attempts to reach the server and to save on this phone showed, for the lines that say so on
// screen.
type Connection = { offline: boolean; signedOut: boolean; full: boolean };

let state: Connection = { offline: false, signedOut: false, full: false };
const listeners = new Set<() => void>();

export function setConnection(change: Partial<Connection>): void {
  const next = { ...state, ...change };
  if (next.offline === state.offline && next.signedOut === state.signedOut && next.full === state.full) return;
  state = next;
  for (const listener of listeners) listener();
}

export const isOffline = () => state.offline;
export const isSignedOut = () => state.signedOut;

export function onConnection(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useConnection(): Connection {
  return useSyncExternalStore(onConnection, () => state);
}
