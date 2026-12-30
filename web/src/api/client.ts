import { setConnection } from '../connection';
import type { ErrorDetail, ErrorResponse } from './types';

// A request that did not work, with a message the person can read. Status 0 means the server was not reached.
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly detail: ErrorDetail,
  ) {
    super(detail.message);
  }
}

// On a bad line a request can hang for ever. After this long it counts as not reached.
const longest = 30_000;

let person = '';

// Whose data this window shows. The server answers for nobody else, also when another person signed in to this
// browser in the meantime.
export function setPerson(id: string): void {
  person = id;
}

export const currentPerson = () => person;

// body goes as JSON, bytes as they are. time is how long it can take, when that is not the usual.
type Options = { body?: unknown; bytes?: ArrayBuffer; headers?: Record<string, string>; time?: number };

// For a file: enough for a line of 20 KB a second, and never more than the server gives it.
export const longestFile = 600_000;
const timeFor = (size: number) => Math.min(longest + Math.ceil(size / 20), longestFile);

// The answer to a request that worked, still to be read.
export async function ask(method: 'GET' | 'POST' | 'PUT' | 'DELETE', path: string, { body, bytes, headers, time }: Options = {}): Promise<Response> {
  const sent = bytes ?? (body === undefined ? undefined : JSON.stringify(body));
  const size = typeof sent === 'string' ? sent.length : (sent?.byteLength ?? 0);
  let response: Response;
  try {
    response = await fetch(path, {
      method,
      headers: { ...headers, ...(person && { 'X-Person': person }), ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
      ...(sent !== undefined && { body: sent }),
      signal: AbortSignal.timeout(time ?? timeFor(size)),
    });
  } catch {
    setConnection({ offline: true });
    throw new ApiError(0, unreachable);
  }
  setConnection({ offline: false });
  if (response.ok) return response;
  const answer = (await response.json().catch(() => null)) as ErrorResponse | null;
  const detail = answer?.error ?? unexpected;
  // Whoever has to choose a new password first counts as signed out until then.
  throw new ApiError(detail.code === 'new_password' ? 401 : response.status, detail);
}

export async function request<T>(method: 'GET' | 'POST' | 'PUT' | 'DELETE', path: string, body?: unknown): Promise<T> {
  return read<T>(await ask(method, path, { body }));
}

export async function read<T>(response: Response): Promise<T> {
  if (response.status === 204) return undefined as T;
  const answer: unknown = await response.json().catch(() => null);
  if (answer === null) throw new ApiError(response.status, unexpected);
  return answer as T;
}

export const unreachable: ErrorDetail = { code: 'offline', message: 'The server cannot be reached. Check your connection and try again.', fields: {} };

const unexpected: ErrorDetail = { code: 'unexpected', message: 'Something went wrong. Try again.', fields: {} };
