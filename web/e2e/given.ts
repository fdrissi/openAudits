import { createHash } from 'node:crypto';
import type { Page } from '@playwright/test';
import type { ActionChange, ActionDetail, ActionDetails, ActionList, ActionTab, AuditDetails, Bootstrap, FieldValue, FileDetails, Finish, FixerDetails, Mark, Me, MessageDetail, MessageDetails, MessagePlace, SaveMessage } from '../src/api/types';
import { newId } from '../src/ids';
import { expect } from './app';
import { addChecklist, ask, contentOf } from './checklists';
import { mailFiles, type Mail } from './mail';

// Actions of finished audits, made by the server's own addresses, for tests that are about what happens after that.

export const day = 86_400_000;
export const dayFromNow = (days: number, now = new Date()) => new Date(now.getTime() + days * day).toLocaleDateString('en-CA', { timeZone: 'Europe/London' });

export async function get<T>(page: Page, path: string): Promise<T> {
  const response = await page.request.get(path);
  expect(response.ok(), `${path}: ${response.status()}`).toBe(true);
  return (await response.json()) as T;
}

export async function put(page: Page, path: string, data: unknown, headers = {}): Promise<void> {
  const response = await page.request.put(path, { data, headers: { Origin: new URL(page.url()).origin, ...headers } });
  expect(response.ok(), `${path}: ${response.status()} ${await response.text()}`).toBe(true);
}

export type Give = { question: string; text?: string; to?: string; due?: number; priority?: ActionDetails['priority']; photo?: Buffer };

// One audit in which every question failed, with an action for each. to is an email address, or nothing for the
// person who is signed in. due is in days from today, the day of the server. Gives the ids of the actions.
export async function giveActions(page: Page, gives: Give[], site = 'Harbour Street', { today = new Date(), checklist = `Checks ${newId()}` } = {}): Promise<string[]> {
  await addChecklist(page, checklist, contentOf(['Kitchen', ...gives.map(({ question }) => ask(question))]));
  const [{ checklists, sites }, me] = [await get<Bootstrap>(page, '/api/bootstrap'), await get<Me>(page, '/api/me')];
  const { versionId, content } = checklists.find(({ content }) => content.sections[0]!.groups[0]!.questions[0]!.text === gives[0]!.question)!;
  const questions = content.sections[0]!.groups[0]!.questions;
  const [auditId, now] = [newId(), today.toISOString()];
  await put(page, `/api/audits/${auditId}`, {
    checklistVersionId: versionId,
    siteId: sites.find(({ name }) => name === site)!.id,
    auditorId: me.id,
    date: dayFromNow(Math.min(0, ...gives.map(({ due = 7 }) => due)) - 1, today),
    startedAt: now,
    rev: 1,
  } satisfies AuditDetails);
  const [actions, files]: [Finish['actions'], Finish['files']] = [{}, {}];
  for (const [i, { text = 'Put it right.', to = '', due = 7, priority = 'medium', photo }] of gives.entries()) {
    const { id: questionId, answers } = questions[i]!;
    await put(page, `/api/audits/${auditId}/answers/${questionId}`, { value: answers.find(({ name }) => name === 'Fail')!.id, comment: '', rev: 1 });
    const id = newId();
    await put(page, `/api/actions/${id}`, { auditId, questionId, text, fixerUserId: to ? '' : me.id, fixerEmail: to, priority, dueDate: dayFromNow(due, today), rev: 1 } satisfies ActionDetails);
    actions[id] = 1;
    if (!photo) continue;
    const { id: fileId, sha256 } = await putPhoto(page, photo, { auditId, questionId });
    files[fileId] = { rev: 1, sha256 };
  }
  await put(page, `/api/audits/${auditId}/finish`, {
    answers: Object.fromEntries(questions.map(({ id }) => [id, 1])),
    actions,
    files,
    summary: '',
    signature: { strokes: [], name: 'Amara Osei', signedAt: now },
    finishedAt: now,
    score: 0,
    result: 'failed',
  } satisfies Finish);
  return Object.keys(actions);
}

async function putPhoto(page: Page, photo: Buffer, of: Pick<FileDetails, 'auditId' | 'questionId'> | Pick<FileDetails, 'actionId'>, marks: Mark[] = []) {
  const [id, sha256] = [newId(), createHash('sha256').update(photo).digest('hex')];
  await put(page, `/api/files/${id}`, { ...of, kind: 'photo', name: 'Photo.jpg', size: photo.length, sha256, width: 800, height: 600, marks, takenAt: new Date().toISOString(), rev: 1 });
  await put(page, `/api/files/${id}/content`, photo, { 'Content-Type': 'application/octet-stream', 'X-Content-Sha256': sha256 });
  return { id, sha256 };
}

export const actionOf = (page: Page, id: string) => get<ActionDetail>(page, `/api/actions/${id}`);
export const actionsIn = (page: Page, tab: ActionTab, mine = false) => get<ActionList>(page, `/api/actions?tab=${tab}&mine=${mine ? 1 : 0}`);

// Takes a step as the person who is signed in, as another window would.
export async function step(page: Page, id: string, change: Pick<ActionChange, 'step'> & Partial<ActionChange>): Promise<void> {
  const { rev } = await actionOf(page, id);
  await put(page, `/api/actions/${id}/changes/${newId()}`, { text: '', date: '', photos: [], rev, at: new Date().toISOString(), ...change } satisfies ActionChange);
}

// Says that an action is fixed today, with one photo.
export async function fix(page: Page, id: string, text: string, photo: Buffer): Promise<void> {
  const { id: photoId } = await putPhoto(page, photo, { actionId: id });
  await step(page, id, { step: 'fixed', text, date: dayFromNow(0), photos: [photoId] });
}

export const addFixer = (page: Page, name: string, email: string, approvalRequired = false) =>
  put(page, `/api/setup/fixers/${newId()}`, { userId: '', name, email, cc: [], departmentId: '', approvalRequired, isDefault: false } satisfies FixerDetails);

// A subject with a sign such as ° in it is written in another way.
export const subjectOf = ({ head }: Mail) =>
  /^Subject: (.*)$/m
    .exec(head)![1]!
    .trim()
    .replace(/=\?UTF-8\?q\?(.*?)\?=\s*/gi, (_, words: string) => decodeURIComponent(words.replaceAll('_', ' ').replaceAll('%', '%25').replace(/=([0-9A-F]{2})/g, '%$1')));

// The emails to one address that a server without a mail server kept as files.
export const mailsTo = (folder: string, address: string) => mailFiles(folder).filter(({ head }) => new RegExp(`^To: .*${address.replaceAll('.', '\\.')}`, 'm').test(head));

// The address of the link in an email, from its text.
export const linkIn = ({ text }: Mail) => /https?:\/\/\S+\/fix#[\w-]+/.exec(text)![0];

export type Report = { checklist: string; site?: string; auditor?: string; days?: number; on?: string; failed?: number[]; skipped?: number[]; comment?: string; photo?: Buffer; photos?: { of: number; photo: Buffer; marks?: Mark[] }[]; fields?: FieldValue[] };

// A finished audit of a checklist whose questions are all Pass or Fail. failed has the numbers of the ones that did
// not pass, with the comment and the photo at the first of them, and skipped those with N/A. photos are more of them,
// with the number of their question. days is how long ago it was, and on is its day where the test has a clock of its own. Gives its id.
export async function giveReport(page: Page, { checklist, site = 'Harbour Street', auditor = 'Amara Osei', days = 0, on, failed = [], skipped = [], comment = '', photo, photos = [], fields }: Report): Promise<string> {
  const { checklists, sites, people } = await get<Bootstrap>(page, '/api/bootstrap');
  const { versionId, content } = checklists.find(({ name }) => name === checklist)!;
  const questions = content.sections.flatMap(({ groups }) => groups.flatMap(({ questions }) => questions));
  const [id, now] = [newId(), (on ? new Date(`${on}T08:00:00Z`) : new Date()).toISOString()];
  await put(page, `/api/audits/${id}`, {
    checklistVersionId: versionId,
    siteId: sites.find(({ name }) => name === site)!.id,
    auditorId: people.find(({ name }) => name === auditor)!.id,
    date: on ?? dayFromNow(-days),
    startedAt: now,
    rev: 1,
    ...(fields && { fields }),
  } satisfies AuditDetails);
  const files: Finish['files'] = {};
  for (const [i, { id: questionId, answers }] of questions.entries()) {
    const given = failed.includes(i + 1) ? 'Fail' : skipped.includes(i + 1) ? 'N/A' : 'Pass';
    const first = i + 1 === failed[0];
    await put(page, `/api/audits/${id}/answers/${questionId}`, { value: answers.find(({ name }) => name === given)!.id, comment: first ? comment : '', rev: 1 });
    for (const one of [...(first && photo ? [{ of: i + 1, photo, marks: [] }] : []), ...photos.filter(({ of }) => of === i + 1)]) {
      const { id: fileId, sha256 } = await putPhoto(page, one.photo, { auditId: id, questionId }, one.marks);
      files[fileId] = { rev: 1, sha256 };
    }
  }
  await put(page, `/api/audits/${id}/finish`, {
    answers: Object.fromEntries(questions.map(({ id }) => [id, 1])),
    actions: {},
    files,
    summary: '',
    signature: { strokes: [], name: auditor, signedAt: now },
    finishedAt: now,
    score: Math.round((1 - failed.length / (questions.length - skipped.length)) * 100),
    result: failed.some((number) => questions[number - 1]!.critical) ? 'failed' : 'passed',
  } satisfies Finish);
  return id;
}

export const ben = 'ben@northside.example';

type Told = Partial<Omit<MessageDetails, 'chosen'>> & { to: string[] };

// Publishes a message to the people with these names, or to whoever runs the sites with these names. It starts at 09:00
// on the day of the server and lasts for a week. Gives its id.
export async function tell(page: Page, { to, ...details }: Told, today = dayFromNow(0)): Promise<string> {
  const [place, id] = [details.place ?? 'all', newId()];
  const there = await get<MessagePlace>(page, `/api/messages/places/${place}`);
  const sendTo = details.sendTo ?? 'people';
  const chosen = to.map((name) => there[sendTo].find((one) => one.name === name)!.id);
  const body: SaveMessage = { place, sendTo, chosen, title: 'Fridge doors', text: 'Please keep the fridge doors shut.', frequency: 'once', startOn: today, endOn: dayFromNow(7, new Date(`${today}T12:00:00Z`)), startTime: '09:00', mustConfirm: false, ...details, rev: 1 };
  await put(page, `/api/messages/${id}/published`, body);
  return id;
}

export const messageOf = (page: Page, id: string, day = '') => get<MessageDetail>(page, `/api/messages/${id}${day && `?day=${day}`}`);
