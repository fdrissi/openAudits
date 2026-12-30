import { useMemo, useSyncExternalStore } from 'react';
import { redirect, type LoaderFunctionArgs } from 'react-router';
import { ApiError, ask, read, request, setPerson } from './api/client';
import type { Bootstrap, Company, May, Me, Settings, Site } from './api/types';
import { firstPriorities } from './companies';
import { isOffline, setConnection } from './connection';
import { concerns, followAll, settled } from './store/approval';
import { cleanUp, dropOnes, letGo, sentOnes } from './store/audits';
import { change, openStore, store, type Session } from './store/db';
import { keepPictures } from './store/files';
import { cleanGiven, keepMine } from './store/keepGiven';
import { useLive } from './store/live';
import { item, sendSoon, settingsKey, startSending, stopSending } from './store/sending';
import { applyBrand } from './theme';

let session: Session | null = null;
// Goes up when somebody signs in, so that an answer for the person before comes too late.
let turn = 0;
const listeners = new Set<() => void>();

// Runs before every screen behind sign-in. It shows what the phone has of the person who was last signed in, and
// what is new arrives while the screen is open. Only when the phone has nobody does it wait for the server.
export async function loadSession({ request: { url } }: LoaderFunctionArgs): Promise<null> {
  if (!session) {
    const stored = await lastSession();
    if (stored) use(stored);
  }
  if (session) {
    refreshSoon();
    return null;
  }
  try {
    await refresh();
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) throw redirect(error.detail.code === 'new_password' ? '/new-password' : signInAddress(new URL(url)));
    throw error;
  }
  return null;
}

export function refreshSoon(): void {
  refresh().catch((error: unknown) => {
    if (!(error instanceof ApiError)) throw error;
    if (error.status === 401) setConnection({ signedOut: true });
  });
}

// For as long as the server cannot be reached this looks whether it can again, also when nothing waits to be sent.
export function lookForServer(): void {
  const look = () => {
    if (session && isOffline() && !document.hidden) refreshSoon();
  };
  addEventListener('online', look);
  addEventListener('focus', look);
  document.addEventListener('visibilitychange', look);
  setInterval(look, 30_000);
}

// Another window of this browser signed out, or somebody else signed in there. This one starts again.
export function followOtherWindows(): void {
  window.addEventListener('storage', ({ key, newValue }) => {
    if (key === userKey && session && newValue !== session.me.id) location.reload();
  });
}

export async function refresh(): Promise<void> {
  const before = session?.me;
  const mine = turn;
  // Right after signing in the server has to say first who it is, and so whose phone store to look at.
  const own = before ?? (await request<Me>('GET', '/api/me'));
  if (turn !== mine) return;
  const here = openStore(own.id);
  const [unsent, sites, seen, audits] = await Promise.all([here.outbox.get(settingsKey), sentOnes('site'), sentOnes('seen'), settled(here)]);
  const [me, bootstrap] = await Promise.all([before ? request<Me>('GET', '/api/me') : own, bootstrapOf(own)]);
  if (turn !== mine) return;
  const db = openStore(me.id);
  const fresh: Session = { ...bootstrap, me, fetchedAt: new Date().toISOString() };
  await db.transaction('rw', db.bootstrap, db.outbox, async () => {
    // What the person set here and the server did not have yet is newer.
    const last = await db.bootstrap.get('last');
    if (last && (unsent || (before && session?.me !== before) || (await db.outbox.get(settingsKey)))) fresh.me = { ...me, ...settingsOf(last.me) };
    await db.bootstrap.put({ id: 'last', ...fresh });
  });
  await letGo(db, bootstrap.away);
  if (!me.may.includes('see_results')) await db.insights.clear();
  if (own.id === me.id && (await concerns(db, bootstrap.approvals, audits))) {
    // Only an async function keeps a transaction of Dexie open through work as long as this.
    await db.transaction('rw', [db.audits, db.answers, db.actions, db.files, db.blobs, db.thumbs, db.places, db.outbox], async () => await followAll(db, bootstrap.approvals, audits));
  }
  if (turn !== mine) return;
  void keepPictures(db, bootstrap);
  void keepMine(db);
  remember(companyKey, JSON.stringify({ name: fresh.company.name, brandColour: fresh.company.brandColour }));
  remember(userKey, me.id);
  use(fresh);
  await dropOnes('site', sites);
  await dropOnes('seen', seen);
}

// Only for that person, also while nobody is signed in here yet: another window can sign in somebody else meanwhile.
const bootstrapOf = async ({ id }: Me) => read<Bootstrap>(await ask('GET', '/api/bootstrap', { headers: { 'X-Person': id } }));

export function settingsOf({ firstName, lastName, timeZone, signature, photoQuality }: Me): Settings {
  return { firstName, lastName, timeZone, signature, photoQuality };
}

// What the person set for themselves, kept here at once and sent like everything else.
export async function saveSettings(settings: Settings): Promise<boolean> {
  const db = store();
  const saved = await change([db.bootstrap, db.outbox], async () => {
    const last = (await db.bootstrap.get('last'))!;
    await db.bootstrap.put({ ...last, me: { ...last.me, ...settings } });
    await db.outbox.put(item('settings', '', '', ((await db.outbox.get(settingsKey))?.rev ?? 0) + 1));
  });
  if (saved) use({ ...session!, me: { ...session!.me, ...settings } });
  sendSoon();
  return saved;
}

// Takes the first steps out of the menu of this person, or puts them back.
export async function putStartAway(away: boolean): Promise<void> {
  await request('PUT', '/api/setup/start', { away });
  await refresh();
}

async function lastSession(): Promise<Session | undefined> {
  const userId = recall(userKey);
  const last = userId ? await openStore(userId).bootstrap.get('last') : undefined;
  // What an earlier version of the app kept has none of these.
  return (
    last && {
      ...last,
      me: { ...last.me, may: last.me.may ?? beforeRoles(last.me) },
      departments: last.departments ?? [],
      fixers: last.fixers ?? [],
      priorities: last.priorities ?? firstPriorities,
      occurrences: last.occurrences ?? [],
      approvals: last.approvals ?? [],
      designs: last.designs ?? [],
      away: last.away ?? [],
      extraFields: last.extraFields ?? [],
      messages: last.messages ?? [],
    }
  );
}

// What somebody could do before there were roles, until the server has said what it is now.
const beforeRoles = ({ isOwner }: Me): May[] => [
  ...(isOwner ? (['set_up', 'manage_people', 'see_all_actions', 'approve_actions', 'approve_audits'] as const) : []),
  ...(['do_audits', 'remove_audits', 'see_results', 'everywhere', 'add_sites', 'add_checklists'] as const),
];

function use(next: Session): void {
  const first = session?.me.id !== next.me.id;
  session = next;
  setPerson(next.me.id);
  setConnection({ signedOut: false });
  applyBrand(next.company.brandColour);
  if (first) {
    startSending(next.me.id, openStore(next.me.id));
    // Not at once: the first screen reads the same store. What goes wrong is tried again the next time.
    setTimeout(() => Promise.all([cleanUp(), cleanGiven()]).catch(() => {}), 10_000);
  }
  for (const listener of listeners) listener();
}

// Someone signed in, perhaps someone else. The next screen opens what is theirs, and nothing of the person before.
export function endSession(userId: string): void {
  if (recall(userKey) !== userId) forgetUser();
  session = null;
  turn++;
  setPerson('');
  stopSending();
}

// The person whose sign-in ran out while the app was open, to sign in as again.
export const lapsedEmail = () => session?.me.email ?? '';

// After signing out. The phone keeps the work, and nothing opens it until the person signs in again.
export function forgetUser(): void {
  forget(userKey);
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useSession(): Session {
  const now = useSyncExternalStore(subscribe, () => session);
  if (!now) throw new Error('This screen is outside the signed-in part of the app.');
  return now;
}

// The sites of the company with those made on this phone that the server does not have yet.
export function useSites(): Site[] {
  const { sites } = useSession();
  const own = useLive('sites', () => store().sites.toArray()) ?? none;
  return useMemo(() => {
    if (own.length === 0) return sites;
    const known = new Set(sites.map(({ id }) => id));
    return [...sites, ...own.filter(({ id }) => !known.has(id))].sort(byName);
  }, [sites, own]);
}

// Much faster than localeCompare for thousands of names.
const { compare } = new Intl.Collator('en-GB');
const byName = (a: Site, b: Site) => compare(a.name, b.name);
const none: Site[] = [];

export function signInAddress({ pathname, search }: { pathname: string; search: string }): string {
  const back = pathname + search;
  return back === '/' ? '/sign-in' : `/sign-in?back=${encodeURIComponent(back)}`;
}

// What another screen hands to the one for signing in. The email never stands in an address.
export type AtSignIn = { email: string; note?: string };

// Where to go after sign-in: only ever a screen of this app.
export function safeBack(back: string | null, origin: string): string {
  if (!back) return '/';
  const url = URL.parse(back, origin);
  if (!url || url.origin !== origin || url.pathname.startsWith('//') || url.pathname === '/sign-in') return '/';
  return url.pathname + url.search;
}

// What this browser remembers between visits. The company is for the sign-in screen: it is no secret and says
// nothing about a person. The id of the last person says whose data to open when there is no signal.
const companyKey = 'company';
const userKey = 'user';

// Storage can be switched off. The app then forgets.
function remember(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {}
}

function recall(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function forget(key: string): void {
  try {
    localStorage.removeItem(key);
  } catch {}
}

export function knownCompany(): Pick<Company, 'name' | 'brandColour'> | null {
  try {
    return JSON.parse(recall(companyKey) ?? 'null') as Pick<Company, 'name' | 'brandColour'> | null;
  } catch {
    return null;
  }
}
