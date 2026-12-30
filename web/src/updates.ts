import { useSyncExternalStore } from 'react';

// The app as it is kept on this phone, and newer versions of it. A newer one never starts by itself: the person
// says when, and only the window where they say so starts again.

let registration: ServiceWorkerRegistration | null = null;
// True once another window went over to the newer version. This one goes on as it was until it starts again.
let old = false;
let asked = false;
let ready = false;
const listeners = new Set<() => void>();

function look(): void {
  const now = old || Boolean(registration?.active && registration.waiting);
  if (now === ready) return;
  ready = now;
  for (const listener of listeners) listener();
}

export async function keepApp(): Promise<void> {
  // The server of vite has nothing to keep.
  if (!import.meta.env.PROD || !('serviceWorker' in navigator)) return;
  let controlled = navigator.serviceWorker.controller !== null;
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    if (asked) return location.reload();
    old = controlled;
    controlled = true;
    look();
  });
  try {
    registration = await navigator.serviceWorker.register('/sw.js', { updateViaCache: 'none' });
  } catch {
    return; // no signal, or a browser that does not allow it. The app works without.
  }
  const { active, installing } = registration;
  active?.postMessage('tidy');
  const follow = (worker: ServiceWorker | null) => worker?.addEventListener('statechange', look);
  follow(installing);
  registration.addEventListener('updatefound', () => follow(registration!.installing));
  look();

  // The app can stay open for weeks.
  const ask = () => {
    if (!document.hidden) registration!.update().catch(() => {});
  };
  document.addEventListener('visibilitychange', ask);
  addEventListener('online', ask);
}

export function update(): void {
  asked = true;
  // It takes over, and then this window starts again.
  if (registration?.waiting) registration.waiting.postMessage('update');
  else location.reload();
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

// True when a newer version is ready to start.
export function useUpdate(): boolean {
  return useSyncExternalStore(subscribe, () => ready);
}
