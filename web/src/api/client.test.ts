import { afterEach, expect, it, vi } from 'vitest';
import { request } from './client';

afterEach(() => vi.unstubAllGlobals());

const answer = (response: () => Response) => vi.stubGlobal('fetch', async () => response());

it('passes on the message and the fields of the server', async () => {
  const error = { code: 'invalid_fields', message: 'Check the fields.', fields: { email: 'Enter your email address' } };
  answer(() => Response.json({ error }, { status: 422 }));
  await expect(request('POST', '/api/session', {})).rejects.toMatchObject({ status: 422, message: error.message, detail: error });
});

it('has words for a server that cannot be reached or gives nonsense', async () => {
  answer(() => {
    throw new TypeError('Failed to fetch');
  });
  await expect(request('GET', '/api/me')).rejects.toMatchObject({ status: 0, message: /cannot be reached/ });
  answer(() => new Response('<html>', { status: 502 }));
  await expect(request('GET', '/api/me')).rejects.toMatchObject({ status: 502, message: 'Something went wrong. Try again.' });
});

it('takes an answer with nothing in it', async () => {
  answer(() => new Response(null, { status: 204 }));
  await expect(request('DELETE', '/api/session')).resolves.toBeUndefined();
});
