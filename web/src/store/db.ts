import Dexie, { type Table } from 'dexie';
import type { Change, Draft } from '../actions';
import type {
  ActionDetail,
  AnswerChange,
  Approval,
  AuditAction,
  AuditAnswer,
  AuditDetails,
  AuditField,
  AuditFile,
  AuditPlan,
  AuditReport,
  AuditRow,
  AuditStatus,
  Bootstrap,
  Content,
  Insights,
  Me,
  Person,
  Send,
  Signature,
  Site,
} from '../api/types';
import { setConnection } from '../connection';
import type { Item } from './outbox';

// fetchedAt is when the server gave this.
export type Session = Bootstrap & { me: Me; fetchedAt: string };

// An audit made on this phone, with its own copy of everything it needs to be done and shown with no signal.
export type LocalField = AuditField & { inList?: boolean };

export type LocalAudit = Omit<AuditDetails, 'siteId' | 'auditorId' | 'fields'> & {
  id: string;
  checklistId: string;
  checklistName: string;
  content: Content;
  site: Site;
  auditor: Person;
  status: AuditStatus;
  summary: string;
  signature: Signature | null;
  finishedAt: string | null;
  // The extra fields as they were when it started. inList is whether the list of audits shows one.
  fields?: LocalField[];
  // True once the server has the finished audit.
  sent: boolean;
  // What the server said about the planned audit it was started from.
  plan?: AuditPlan;
  // Whether it had to be approved, once it was finished. Its round counts how often that was.
  approval?: Approval;
  // When something from another phone took the place of what was here. It has to be looked at and signed again.
  changedAt?: string;
  // True once the saved signature was filled in, so that it is not put back after it was cleared.
  signatureOffered?: boolean;
};

// A photo or an attachment of an audit on this phone.
export type LocalFile = AuditFile & {
  // False until the photo is made smaller, or turned out to be one that this browser cannot open.
  ready: boolean;
};

// An action of a finished audit, as the server last gave it. own is one that this person has to fix, and seenAt is
// when it came.
export type GivenAction = ActionDetail & { own: boolean; seenAt: number };

// A step with an action that the server does not have yet.
export type LocalChange = Change & { actionId: string };

// A message that was read on this phone. Its id is that of the message and the day, with a slash between.
export type LocalSeen = { id: string; readAt: string; confirmedAt: string | null };

// The figures of a period, week, month or quarter, as they were at some time.
export type KeptInsights = { period: string; loadedAt: Date; figures: Insights };

// Bytes and not a Blob: Safari cannot keep a Blob in a private window.
type Bytes = { id: string; auditId: string; bytes: ArrayBuffer };

export type LocalAnswer = AuditAnswer & { auditId: string };

// Where the person was in an audit, to come back to it.
type Place = { auditId: string; section: number; top: number };

export type Store = Dexie & {
  bootstrap: Table<Session & { id: string }, string>;
  // Sites made on this phone.
  sites: Table<Site, string>;
  audits: Table<LocalAudit, string>;
  answers: Table<LocalAnswer, [string, string]>;
  actions: Table<AuditAction, string>;
  places: Table<Place, string>;
  files: Table<LocalFile, string>;
  // What is sent of each file. Apart from the files, so that a list never reads it.
  blobs: Table<Bytes, string>;
  // The small copy of each photo that this browser could open.
  thumbs: Table<Bytes, string>;
  // The small copies of the example pictures in the checklists.
  pictures: Table<Omit<Bytes, 'auditId'>, string>;
  outbox: Table<Item, string>;
  // What the server last said, to show at once and with no signal.
  rows: Table<AuditRow, string>;
  // Audits taken away on this phone. A list that the server made before that still has them.
  removed: Table<{ id: string }, string>;
  reports: Table<AuditReport, string>;
  // The emails with a report: those made here, and what the server last said of each.
  sends: Table<Send, string>;
  given: Table<GivenAction, string>;
  // Photos of a fix are with the other files. Their auditId is the id of the action.
  changes: Table<LocalChange, string>;
  // What is in the form of an action and not sent, by the id of the action. Its photos are the ones that no change has.
  drafts: Table<Draft & { id: string }, string>;
  insights: Table<KeptInsights, string>;
  seen: Table<LocalSeen, string>;
};

let current: { userId: string; store: Store } | null = null;

const nameOf = (userId: string) => `audit-${userId}`;
export const hasStore = (userId: string) => Dexie.exists(nameOf(userId));

// Opens the database of one person. Each has their own, so nobody ever sends or sees the work of someone else.
export function openStore(userId: string): Store {
  if (current?.userId === userId) return current.store;
  current?.store.close();
  const store = new Dexie(nameOf(userId)) as Store;
  store.version(1).stores({
    bootstrap: 'id',
    sites: 'id',
    audits: 'id, status',
    answers: '[auditId+questionId], auditId',
    actions: 'id, auditId',
    places: 'auditId',
    outbox: 'key, auditId',
    rows: 'id',
    removed: 'id',
    reports: 'id',
  });
  store.version(2).stores({
    files: 'id, auditId',
    blobs: 'id, auditId',
    thumbs: 'id, auditId',
    pictures: 'id',
  });
  store.version(3).stores({ sends: 'id, auditId' });
  store.version(4).stores({ given: 'id', changes: 'id, actionId', drafts: 'id' });
  store.version(5).stores({ insights: 'period' });
  store.version(6).stores({ seen: 'id' });
  current = { userId, store };
  return store;
}

export function store(): Store {
  if (!current) throw new Error('Nobody is signed in.');
  return current.store;
}

// Changes what is on the phone, all of it or nothing. Returns false when there is no room for it. The screen
// says so then, and everything from before is still there.
export async function change(tables: Table[], work: () => Promise<void>): Promise<boolean> {
  try {
    await store().transaction('rw', tables, work);
    setConnection({ full: false });
    return true;
  } catch (error) {
    if (!isFull(error)) throw error;
    setConnection({ full: true });
    return false;
  }
}

export function isFull(error: unknown): boolean {
  const { name, inner } = error as { name?: string; inner?: unknown };
  return name === 'QuotaExceededError' || (inner ? isFull(inner) : false);
}

// Takes the files of an audit or of an action off the phone, as part of a larger change, which holds files, blobs and thumbs.
export async function dropFiles(db: Store, auditId: string): Promise<void> {
  await db.files.where({ auditId }).delete();
  await db.blobs.where({ auditId }).delete();
  await db.thumbs.where({ auditId }).delete();
}

// Everything of one audit, in the same way.
export async function dropAudit(db: Store, auditId: string): Promise<void> {
  await db.audits.delete(auditId);
  await db.answers.where({ auditId }).delete();
  await db.actions.where({ auditId }).delete();
  await dropFiles(db, auditId);
  await db.places.delete(auditId);
}

export const noAnswer: AnswerChange = { value: null, comment: '', rev: 0 };
