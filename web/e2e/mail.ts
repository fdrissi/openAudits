import { once } from 'node:events';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { createServer, type AddressInfo, type Socket } from 'node:net';
import { join } from 'node:path';
import type { SaveMailServer } from '../src/api/types';

// An email as it was sent, with its parts read.
export type Mail = { raw: string; head: string; text: string; html: string; pdf: Buffer | null; pdfName: string };

// Reads what our server writes: one level of parts in another, with base64 or quoted-printable.
export function readMail(raw: string): Mail {
  const mail: Mail = { raw, head: '', text: '', html: '', pdf: null, pdfName: '' };
  const read = (part: string) => {
    const [, top, body] = /^([\s\S]*?)\r?\n\r?\n([\s\S]*)$/.exec(part)!;
    const head = top!.replace(/\r?\n[ \t]+/g, ' ');
    mail.head ||= head;
    const boundary = /^Content-Type: multipart\/.*boundary="?([^";\r\n]+)/im.exec(head)?.[1];
    if (boundary) return body!.split(`--${boundary}`).slice(1, -1).forEach((inner) => read(inner.replace(/^\r?\n/, '')));
    const data = /^Content-Transfer-Encoding: base64/im.test(head) ? Buffer.from(body!, 'base64') : plain(body!);
    if (/^Content-Type: application\/pdf/im.test(head)) {
      mail.pdf = data;
      mail.pdfName = /filename="?([^"\r\n]+)/i.exec(head)?.[1] ?? '';
    } else if (/^Content-Type: text\/html/im.test(head)) mail.html = data.toString();
    else mail.text = data.toString();
  };
  read(raw);
  return mail;
}

const plain = (text: string) =>
  Buffer.from(
    text.replace(/=\r?\n/g, '').replace(/=([0-9A-F]{2})/g, (_, hex: string) => String.fromCharCode(parseInt(hex, 16))),
    'latin1',
  );

// The emails that a server without a mail server kept as files in its data folder.
export function mailFiles(data: string): Mail[] {
  const folder = join(data, 'mail');
  if (!existsSync(folder)) return [];
  return readdirSync(folder)
    .filter((name) => name.endsWith('.eml'))
    .map((name) => readMail(readFileSync(join(folder, name), 'latin1')));
}

// A mail server on this computer for one test. It keeps what it gets and passes nothing on.
export class MailServer {
  readonly took: { to: string[]; mail: Mail }[] = [];
  // Addresses that it does not take.
  readonly refuses = new Set<string>();
  // Addresses that it does not take yet.
  readonly later = new Set<string>();
  // What it was given to sign in, as "name password".
  readonly signedIn: string[] = [];
  private readonly open = new Set<Socket>();
  private readonly server = createServer((socket) => this.talk(socket));

  async start(): Promise<void> {
    this.server.listen(0, '127.0.0.1');
    await once(this.server, 'listening');
  }

  async stop(): Promise<void> {
    for (const socket of this.open) socket.destroy();
    if (!this.server.listening) return;
    this.server.close();
    await once(this.server, 'close');
  }

  get port(): number {
    return (this.server.address() as AddressInfo).port;
  }

  get settings(): SaveMailServer {
    return { server: '127.0.0.1', port: this.port, security: 'none', userName: '', password: '', fromName: 'Northside', fromAddress: 'reports@northside.example', replyTo: '' };
  }

  private talk(socket: Socket): void {
    this.open.add(socket);
    socket.on('close', () => this.open.delete(socket));
    socket.on('error', () => {});
    let left = '';
    let inData = false;
    let to: string[] = [];
    const say = (line: string) => socket.write(`${line}\r\n`);
    say('220 test');
    socket.setEncoding('latin1');
    socket.on('data', (chunk: string) => {
      left += chunk;
      for (;;) {
        const end = left.indexOf(inData ? '\r\n.\r\n' : '\r\n');
        if (end < 0) return;
        const line = left.slice(0, end);
        left = left.slice(end + (inData ? 5 : 2));
        if (inData) {
          inData = false;
          this.took.push({ to, mail: readMail(line.replace(/^\.\./gm, '.')) });
          to = [];
          say('250 taken');
          continue;
        }
        const command = line.slice(0, 4).toUpperCase();
        const address = /<([^>]*)>/.exec(line)?.[1] ?? '';
        if (command === 'EHLO') socket.write('250-test\r\n250 AUTH PLAIN\r\n');
        else if (command === 'AUTH') {
          this.signedIn.push(Buffer.from(line.split(' ')[2] ?? '', 'base64').toString().split('\0').slice(1).join(' '));
          say('235 welcome');
        } else if (command === 'RCPT') {
          if (this.refuses.has(address)) say('550 nobody here');
          else if (this.later.has(address)) say('451 not now');
          else {
            to.push(address);
            say('250 fine');
          }
        } else if (command === 'DATA') {
          inData = to.length > 0;
          say(inData ? '354 go on' : '503 nobody to give it to');
        } else if (command === 'QUIT') {
          say('221 bye');
          socket.end();
          return;
        } else {
          if (command === 'RSET' || command === 'MAIL') to = [];
          say('250 fine');
        }
      }
    });
  }
}
