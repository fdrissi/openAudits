import { useEffect, useState, useSyncExternalStore } from 'react';
import { ApiError, currentPerson, request } from './api/client';
import type { Content, Draft, Fault, Published, PublishedVersion, SavedDraft } from './api/types';
import { isOffline, isSignedOut, onConnection, setConnection } from './connection';
import { faults } from './faults';
import { watch } from './unsaved';

// Keeps what a person changes in a checklist until the server has it. It lives outside the page: the page can close
// and the person can sign in again, and it goes on where it was. One request at a time, a second after the last change.

const pause = 1000;
const again = 5000;

type Status = 'loading' | 'saved' | 'unsaved' | 'saving' | 'stuck' | 'conflict';

export type DraftState = {
  name: string;
  // Null until it is loaded.
  content: Content | null;
  rev: number;
  published: PublishedVersion | null;
  status: Status;
  // Why it did not load or is not saved.
  problem: string;
  // What the server has when somebody else changed it too.
  other: Draft | null;
};

// With faults comes the content they were found in.
export type PublishResult = { said: string } | { faults: Fault[]; content: Content };

export class DraftKeeper {
  #state: DraftState = { name: '', content: null, rev: 0, published: null, status: 'loading', problem: '', other: null };
  #listeners = new Set<() => void>();
  #timer: ReturnType<typeof setTimeout> | undefined;
  #running: Promise<boolean> | null = null;
  #saved: Content | null = null;
  // Sent, and perhaps on the server: the answer never came. It goes again before anything newer. The server knows the
  // same content and answers with the state it has.
  #lost: Content | null = null;
  // Goes up with every load and with everything that makes the answer to an earlier one old.
  #turn = 0;

  constructor(
    readonly person: string,
    readonly id: string,
  ) {}

  get = () => this.#state;

  subscribe = (listener: () => void) => {
    this.#listeners.add(listener);
    return () => {
      this.#listeners.delete(listener);
    };
  };

  get unsaved(): boolean {
    return this.#state.content !== this.#saved;
  }

  #set(change: Partial<DraftState>): void {
    this.#state = { ...this.#state, ...change };
    for (const listener of this.#listeners) listener();
  }

  // Loads what the server has, or goes on with what is not saved yet.
  async open(): Promise<void> {
    if (this.unsaved) return void this.save();
    const turn = ++this.#turn;
    try {
      const draft = await this.#load();
      if (turn === this.#turn) this.#take(draft);
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      if (error.status === 401) setConnection({ signedOut: true });
      if (turn !== this.#turn) return;
      // It is not shown any more, also not as it was before somebody archived it.
      if (error.detail.code === 'archived') this.#saved = null;
      this.#set({ problem: error.message, ...(error.detail.code === 'archived' && { content: null }) });
    }
  }

  #load(): Promise<Draft> {
    return request<Draft>('GET', this.#path());
  }

  #path(rest = ''): string {
    return `/api/setup/checklists/${this.id}${rest}`;
  }

  #take({ name, content, rev, published }: Draft): void {
    this.#turn++;
    this.#saved = content;
    this.#lost = null;
    this.#set({ name, content, rev, published, status: 'saved', problem: '', other: null });
  }

  // The name goes to the server by itself, without the content.
  renamed(name: string): void {
    this.#set({ name });
  }

  edit(change: (content: Content) => Content): void {
    const { content, status } = this.#state;
    if (!content) return;
    const next = change(content);
    if (next === content) return;
    this.#set({ content: next, ...(status === 'saved' && { status: 'unsaved' }) });
    // While the person chooses between two versions, the other one is still to come.
    if (status === 'conflict') return;
    this.#turn++;
    this.#later(pause);
  }

  #later(time: number): void {
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => void this.save(), time);
  }

  // Sends what is not saved, now. False when the server does not have everything afterwards.
  async save(): Promise<boolean> {
    clearTimeout(this.#timer);
    while (this.unsaved) {
      if (this.#state.status === 'conflict') return false;
      this.#running ??= this.#send().finally(() => (this.#running = null));
      if (!(await this.#running)) return false;
    }
    return true;
  }

  async #send(): Promise<boolean> {
    // Somebody else may be signed in by now. This waits for the person whose work it is.
    if (currentPerson() !== this.person) {
      this.#set({ status: 'stuck', problem: signIn });
      return false;
    }
    const content = this.#lost ?? this.#state.content!;
    this.#set({ status: 'saving' });
    try {
      const { rev } = await request<SavedDraft>('PUT', this.#path('/draft'), { content, rev: this.#state.rev });
      this.#turn++;
      this.#lost = null;
      this.#saved = content;
      this.#set({ rev, problem: '', status: this.unsaved ? 'unsaved' : 'saved' });
      return true;
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      this.#fail(error, content);
      return false;
    }
  }

  #fail(error: ApiError, content: Content): void {
    const { status } = error;
    if (status === 409) return void this.#clash();
    if (status === 401) {
      this.#set({ status: 'stuck', problem: signIn });
      setConnection({ signedOut: true });
      return;
    }
    const unsure = status === 0 || status >= 500 || status === 429;
    if (unsure) {
      this.#lost = content;
      this.#later(again);
    }
    this.#set({ status: 'stuck', problem: problemOf(error) });
  }

  async #clash(): Promise<void> {
    const turn = ++this.#turn;
    this.#lost = null;
    this.#set({ status: 'conflict', problem: '', other: null });
    try {
      const other = await this.#load();
      if (turn === this.#turn) this.#set({ other });
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      if (turn === this.#turn) this.#set({ problem: error.message });
    }
  }

  // The two ways out when somebody else changed the checklist too.
  async useOther(): Promise<void> {
    if (!this.#state.other) return this.#clash();
    this.#take(this.#state.other);
  }

  async keepMine(): Promise<void> {
    const { other } = this.#state;
    if (!other) return this.#clash();
    this.#turn++;
    this.#saved = other.content;
    this.#set({ rev: other.rev, published: other.published, status: 'unsaved', other: null });
    await this.save();
  }

  // Null when it could not be tried. The page then says why the changes are not saved.
  async publish(): Promise<PublishResult | null> {
    if (!(await this.save())) return null;
    const { content, rev } = this.#state;
    const found = faults(content!);
    if (found.length > 0) return { faults: found, content: content! };
    try {
      const { new: fresh, ...published } = await request<Published>('POST', this.#path('/publish'), { rev });
      this.#turn++;
      this.#set({ published });
      return { said: fresh ? `Published as version ${published.number}. Phones update by themselves.` : `Phones already use this as version ${published.number}. Nothing has changed since.` };
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      if (error.status === 409) {
        void this.#clash();
        return null;
      }
      if (error.status === 401) setConnection({ signedOut: true });
      if (error.status === 0 || error.status >= 500) return { said: 'The server gave no clear answer, so this may already be published. It is safe to publish again.' };
      return error.detail.faults?.length ? { faults: error.detail.faults, content: content! } : { said: `Not published. ${error.message}` };
    }
  }
}

function problemOf({ status, detail, message }: ApiError): string {
  if (status === 0) return 'No connection. Your changes are kept in this window and saved when the connection is back.';
  return detail.code === 'archived' ? `${message} Your changes are kept in this window until you close it.` : message;
}

const signIn = 'Sign in again to save. Your changes are kept in this window.';

const keepers = new Map<string, DraftKeeper>();

const waiting = () => [...keepers.values()].filter((keeper) => keeper.unsaved);

function keeperOf(person: string, id: string): DraftKeeper {
  const key = `${person} ${id}`;
  let keeper = keepers.get(key);
  if (!keeper) {
    keepers.set(key, (keeper = new DraftKeeper(person, id)));
    watch(keeper);
  }
  return keeper;
}

// Once the server answers again, or the person signed in again, what waited goes at once.
onConnection(() => {
  if (isOffline() || isSignedOut()) return;
  for (const keeper of waiting()) if (keeper.get().status === 'stuck') void keeper.save();
});

export function useDraft(person: string, id: string): [DraftState, DraftKeeper] {
  const [keeper] = useState(() => keeperOf(person, id));
  useEffect(() => {
    void keeper.open();
    // What is not saved yet goes at once, and the keeper stays only for that.
    return () => {
      void keeper.save();
    };
  }, [keeper]);
  return [useSyncExternalStore(keeper.subscribe, keeper.get), keeper];
}
