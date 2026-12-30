/// <reference lib="webworker" />

// Keeps the built app on the phone, so that it opens with no signal. It has only files of the build. What people
// enter is in the phone's store, and nothing under /api, /print/, /fix or /approve comes through here.

export type {}; // a module, so that self can have its own type
declare const self: ServiceWorkerGlobalScope & { __WB_MANIFEST: { url: string; revision: string | null }[] };

const cacheName = 'app';

// Every file of this version, with the key it is kept under. Two versions of one address have two keys. The files
// in assets have a hash in their name already.
const files = new Map(self.__WB_MANIFEST.map(({ url, revision }) => [`/${url}`, `/${url}${revision ? `?${revision}` : ''}`]));
const page = '/index.html';

self.addEventListener('install', (event) => event.waitUntil(alone(keepAll)));

// A new version waits until every window of the old one is closed, or the person asks for it.
self.addEventListener('message', (event) => {
  if (event.data === 'update') event.waitUntil(self.skipWaiting());
  if (event.data === 'tidy') event.waitUntil(alone(tidy));
});

// Also the window that the app was first opened in.
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

self.addEventListener('fetch', (event) => {
  const { request } = event;
  const { origin, pathname } = new URL(request.url);
  if (request.method !== 'GET' || origin !== self.location.origin || /^\/(api|print|fix|approve)(\/|$)/.test(pathname)) return;
  // An address with an ending is a file, as it is for the server. A window of an older version asks for the files
  // of that version, and they are still here.
  const isPage = request.mode === 'navigate' && !/\.[^/]*$/.test(pathname);
  const key = isPage ? files.get(page) : (files.get(pathname) ?? (pathname.startsWith('/assets/') ? pathname : undefined));
  if (key) event.respondWith(kept(key).then((response) => response ?? fetch(request)));
});

async function kept(key: string): Promise<Response | undefined> {
  try {
    return await (await caches.open(cacheName)).match(key);
  } catch {
    return undefined; // the browser cannot open its store: the server has the file
  }
}

// All of this version or nothing: when one file does not come, the browser tries again another time.
async function keepAll(): Promise<void> {
  const cache = await caches.open(cacheName);
  const there = await keysOf(cache);
  await Promise.all(
    [...files].map(async ([path, key]) => {
      if (there.includes(key)) return;
      const response = await fetch(path);
      if (!response.ok) throw new Error(`${path} is ${response.status}`);
      // The server can have changed to yet another version since this one was read.
      if (path === page && !(await isOurs(response.clone()))) throw new Error('The page is of another version.');
      await cache.put(key, response);
    }),
  );
}

async function isOurs(response: Response): Promise<boolean> {
  const wanted = [...(await response.text()).matchAll(/"(\/assets\/[^"]+)"/g)].map(([, path]) => path!);
  return wanted.length > 0 && wanted.every((path) => files.has(path));
}

// Takes away what is left of older versions, when only the window that asks is open and no other version is on its way.
async function tidy(): Promise<void> {
  const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true });
  if (windows.length > 1 || self.registration.installing || self.registration.waiting) return;
  const cache = await caches.open(cacheName);
  const ours = new Set(files.values());
  for (const key of await keysOf(cache)) {
    if (!ours.has(key)) await cache.delete(key);
  }
}

async function keysOf(cache: Cache): Promise<string[]> {
  return (await cache.keys()).map(({ url }) => url.slice(self.location.origin.length));
}

// Storing one version and taking away another never happen at the same time.
function alone(work: () => Promise<void>): Promise<void> {
  return navigator.locks.request('app-files', work);
}
