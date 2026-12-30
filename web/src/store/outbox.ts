import { ApiError } from '../api/client';
import type { ActionDetail, Missing } from '../api/types';

// One thing that waits to be sent. It only points at the thing: what is sent is read at the moment of sending,
// so ten changes to one answer are one item.
export type Item = {
  key: string;
  // file is what is known about a photo or an attachment, content is its bytes, and unfile takes it away. send
  // is an email with the report. action is a new one of an audit, and change is a step with one that was given. seen
  // is a message that was read.
  kind: 'settings' | 'site' | 'audit' | 'answer' | 'action' | 'file' | 'content' | 'unfile' | 'change' | 'finish' | 'send' | 'remove' | 'seen';
  // The audit it belongs to, or the action for a change and for photos of a fix. Empty for a site, a message and the
  // settings of the person.
  auditId: string;
  id: string;
  rev: number;
  // The key of something else that has to go first, or empty.
  after: string;
  // When it was last changed.
  at: number;
  // Why the server refused it, or null.
  problem: string | null;
};

// A removal goes before new audits, since it can give back the planned one that a new audit is for.
const order: Item['kind'][] = ['settings', 'remove', 'site', 'audit', 'answer', 'action', 'unfile', 'file', 'content', 'change', 'finish', 'send', 'seen'];

// Something to send: a body as JSON, or the bytes of a file as they are.
export type Request = { method: 'PUT' | 'DELETE'; path: string; body?: unknown; bytes?: ArrayBuffer; sha256?: string };

// Where the items are, and what they point at.
export type Outbox = {
  items(): Promise<Item[]>;
  // The item as it is now and what to send for it. Null when it is no longer there.
  load(key: string): Promise<{ item: Item; request: Request } | null>;
  // Takes the item away, unless it changed since it was loaded.
  sent(item: Item, answer: unknown): Promise<void>;
  // now is what an action is like, when it changed since.
  refused(item: Item, problem: string, now?: ActionDetail): Promise<void>;
  // Puts back what the server says it does not have.
  sendAgain(auditId: string, missing: Missing): Promise<void>;
};

type Options = {
  outbox: Outbox;
  send: (request: Request) => Promise<unknown>;
  onSignedOut: () => void;
  // The name of the lock that keeps two tabs from sending at the same time.
  lock: string;
  locks?: Pick<LockManager, 'request'>;
  now?: () => number;
  random?: () => number;
};

// How long an item rests after a change, so that quick changes go as one.
export const rest = 500;

const firstWait = 2_000;
const longestWait = 300_000;

// How long to wait after a number of failures in a row: 2 seconds to 5 minutes, with chance, so that phones that
// lost the server together do not all come back together.
export function waitAfter(failures: number, random: number): number {
  return Math.min(longestWait / 1.5, firstWait * 2 ** (failures - 1)) * (1 + random / 2);
}

// Sends what waits in the outbox, one thing at a time and in order.
export class Sender {
  private readonly options: Required<Options>;
  private readonly tries = new Map<string, { failures: number; at: number }>();
  // For the server as a whole, when it cannot be reached.
  private pause = { failures: 0, at: 0 };
  private timer: { id: ReturnType<typeof setTimeout>; at: number } | null = null;
  private running = false;
  private again = false;
  private stopped = false;

  constructor(options: Options) {
    this.options = { locks: navigator.locks, now: Date.now, random: Math.random, ...options };
  }

  // Something changed: send it soon.
  kick(): void {
    this.plan(rest);
  }

  // A good moment, such as coming online: forget the waiting and try everything now.
  wake(): void {
    this.tries.clear();
    this.pause = { failures: 0, at: 0 };
    this.plan(0);
  }

  stop(): void {
    this.stopped = true;
    if (this.timer) clearTimeout(this.timer.id);
  }

  private plan(delay: number): void {
    const at = this.options.now() + delay;
    if (this.stopped || (this.timer && this.timer.at <= at)) return;
    if (this.timer) clearTimeout(this.timer.id);
    this.timer = { at, id: setTimeout(() => void this.start(), delay) };
  }

  private async start(): Promise<void> {
    this.timer = null;
    if (this.running) {
      this.again = true;
      return;
    }
    this.running = true;
    let next: number | null = null;
    try {
      do {
        this.again = false;
        next = await this.run();
      } while (this.again && !this.stopped);
    } catch (error) {
      // The store closes under a sender that is stopped half way.
      if (!this.stopped) {
        console.error(error);
        next = this.waitForAll();
      }
    } finally {
      this.running = false;
    }
    if (next !== null) this.plan(next);
  }

  // Sends all that can go now. Returns how long until there is more to try, or null when only a new event helps.
  run(): Promise<number | null> {
    return this.options.locks.request(this.options.lock, async () => {
      while (!this.stopped) {
        const now = this.options.now();
        if (this.pause.at > now) return this.pause.at - now;
        const open = unblocked(await this.options.outbox.items());
        const next = open.find((item) => this.due(item, now) <= now);
        if (!next) return open.length > 0 ? Math.min(...open.map((item) => this.due(item, now))) - now : null;
        if (!(await this.sendOne(next.key))) return null;
      }
      return null;
    });
  }

  private due(item: Item, now: number): number {
    // A change "in the future" means that the clock was set back since.
    const rested = item.at > now ? now : item.at + rest;
    return Math.max(rested, this.tries.get(item.key)?.at ?? 0);
  }

  // After a failure that has to do with everything. Returns how long until the next try.
  private waitForAll(): number {
    const failures = this.pause.failures + 1;
    const wait = waitAfter(failures, this.options.random());
    this.pause = { failures, at: this.options.now() + wait };
    return wait;
  }

  // Returns false when nothing can go until the person signs in again.
  private async sendOne(key: string): Promise<boolean> {
    const { outbox, send, now, random, onSignedOut } = this.options;
    const loaded = await outbox.load(key);
    if (!loaded || this.stopped) return true;
    const { item, request } = loaded;
    try {
      await outbox.sent(item, await send(request));
      this.tries.delete(key);
      this.pause.failures = 0;
      return true;
    } catch (error) {
      if (!(error instanceof ApiError)) throw error;
      const { status, detail } = error;
      if (status === 401) {
        onSignedOut();
        return false;
      }
      if (status === 0 || status === 429 || (status >= 502 && status <= 504)) {
        this.waitForAll();
        return true;
      }
      // It never got there, or is gone already.
      if (status === 404 && (item.kind === 'remove' || item.kind === 'unfile' || item.kind === 'seen')) {
        await outbox.sent(item, null);
        return true;
      }
      const missing = status === 409 ? detail.missing : undefined;
      // A file that did not arrive whole is not wrong in itself.
      if (status === 408 || status >= 500 || missing || detail.code === 'mismatch') {
        const failures = (this.tries.get(key)?.failures ?? 0) + 1;
        this.tries.set(key, { failures, at: now() + waitAfter(failures, random()) });
        if (missing) await outbox.sendAgain(item.auditId, missing);
        return true;
      }
      await outbox.refused(item, detail.message, detail.action);
      return true;
    }
  }
}

// The items that nothing holds up, in the order to send them. A refused item holds up what comes after it.
function unblocked(items: Item[]): Item[] {
  return items
    .filter((item) => !item.problem && !items.some((other) => holdsUp(other, item)))
    .sort((a, b) => place(a) - place(b) || (a.id < b.id ? -1 : 1));
}

function holdsUp(other: Item, item: Item): boolean {
  if (other.key === item.after) return true;
  if (!item.auditId || other.auditId !== item.auditId || place(other) >= place(item)) return false;
  // One file never waits for another one, but new ones wait for a removal: a question has room for only so many.
  return !(isFile(other) && isFile(item)) || other.id === item.id || (other.kind === 'unfile' && !other.problem);
}

const place = (item: Item) => order.indexOf(item.kind);
const isFile = ({ kind }: Item) => kind === 'file' || kind === 'content' || kind === 'unfile';
