import { createHash, createHmac } from 'node:crypto';
import { once } from 'node:events';
import { createServer, type IncomingMessage, type ServerResponse } from 'node:http';
import type { AddressInfo } from 'node:net';
import type { SaveStorage } from '../src/api/types';

const sha256 = (data: string | Buffer) => createHash('sha256').update(data).digest('hex');
const hmac = (key: string | Buffer, text: string) => createHmac('sha256', key).update(text).digest();

// A storage on this computer for one test, with one bucket and made-up keys. It checks every signature.
export class BucketServer {
  readonly files = new Map<string, Buffer>();
  readonly region = 'us-east-1';
  // Asked before each request. A status answers with that error.
  before: (method: string, key: string) => Promise<number | void> | number | void = () => {};
  private readonly server = createServer((req, res) => void this.answer(req, res));

  async start(): Promise<void> {
    this.server.listen(0, '127.0.0.1');
    await once(this.server, 'listening');
  }

  async stop(): Promise<void> {
    this.server.closeAllConnections();
    this.server.close();
    await once(this.server, 'close');
  }

  get settings(): SaveStorage {
    const { port } = this.server.address() as AddressInfo;
    return { provider: 'minio', name: 'Northside photos', endpoint: `http://127.0.0.1:${port}`, region: this.region, bucket: 'audit-photos', folder: '', pathStyle: true, keyId: 'TEST-KEY-ID-NOT-REAL', secret: 'test-secret-key-that-is-not-real' };
  }

  private async answer(req: IncomingMessage, res: ServerResponse): Promise<void> {
    const chunks: Buffer[] = [];
    for await (const chunk of req) chunks.push(chunk as Buffer);
    const body = Buffer.concat(chunks);
    const refuse = (status: number, code: string) => res.writeHead(status, { 'Content-Type': 'application/xml' }).end(`<Error><Code>${code}</Code></Error>`);
    const [, bucket, key = ''] = /^\/([^/]*)\/?([^?]*)/.exec(req.url!)!;
    const wrong = this.unsigned(req, body);
    if (wrong) return void refuse(403, wrong);
    if (bucket !== this.settings.bucket) return void refuse(404, 'NoSuchBucket');
    const status = await this.before(req.method!, key);
    if (status) return void refuse(status, status === 403 ? 'AccessDenied' : 'InternalError');
    if (req.method === 'PUT') {
      this.files.set(key, body);
      res.end();
    } else if (req.method === 'DELETE') {
      this.files.delete(key);
      res.writeHead(204).end();
    } else {
      const file = this.files.get(key);
      if (!file) return void refuse(404, 'NoSuchKey');
      res.writeHead(200, { 'Content-Length': file.length }).end(file);
    }
  }

  // What is wrong with the signature, as version 4 of it is described, or nothing.
  private unsigned({ method, url, headers }: IncomingMessage, body: Buffer): string {
    const { keyId, secret } = this.settings;
    const [, credential, names, signature] = /^AWS4-HMAC-SHA256 Credential=([^,]+), ?SignedHeaders=([^,]+), ?Signature=(\w+)$/.exec(headers.authorization ?? '') ?? [];
    if (!credential) return 'AccessDenied';
    const [id, ...scope] = credential.split('/');
    if (id !== keyId) return 'InvalidAccessKeyId';
    const content = String(headers['x-amz-content-sha256']);
    if (content !== 'UNSIGNED-PAYLOAD' && content !== sha256(body)) return 'XAmzContentSHA256Mismatch';
    const [path, query = ''] = url!.split('?');
    const signed = names!.split(';').map((name) => `${name}:${String(headers[name]).trim()}\n`).join('');
    const sorted = query.split('&').filter(Boolean).map((part) => (part.includes('=') ? part : `${part}=`)).toSorted().join('&');
    const asked = [method, path, sorted, signed, names, content].join('\n');
    const text = ['AWS4-HMAC-SHA256', headers['x-amz-date'], scope.join('/'), sha256(asked)].join('\n');
    const key = scope.reduce<Buffer | string>((key, part) => hmac(key, part), `AWS4${secret}`);
    return hmac(key, text).toString('hex') === signature ? '' : 'SignatureDoesNotMatch';
  }
}
