import { spawn, type ChildProcess } from 'node:child_process';
import { once } from 'node:events';
import { readdirSync, readFileSync } from 'node:fs';
import { createServer, request, type IncomingMessage, type ServerResponse } from 'node:http';
import { extname, join } from 'node:path';
import { DatabaseSync } from 'node:sqlite';

const types: Record<string, string> = { '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8', '.svg': 'image/svg+xml', '.png': 'image/png', '.woff2': 'font/woff2', '.webmanifest': 'application/manifest+json' };

// What can happen to a request on a bad line, or at a server that is not well.
type Mishap =
  // It is stored, and the phone never hears of it.
  | 'no reply'
  // It does not get there, and the phone waits.
  | 'stuck'
  // The connection breaks when half of it is there.
  | 'cut'
  // The server answers this itself.
  | { status: number; message: string }
  // The server answers, and the phone hears of it when this has come true.
  | { held: Promise<void> };

type Rule = { match: RegExp; mishap: Mishap; left: number; happened: () => void };

// A server for one test, as a process of its own with its own data, that the test can stop and start again. The
// browser reaches it through a small proxy, where the test decides what goes wrong on the way.
export class OwnServer {
  readonly url: string;
  // Every request that reached the server, such as "PUT /api/audits/1", with how it was answered.
  readonly stored: { line: string; status: number }[] = [];
  // Set before starting it: the time it is at the server then. Its clock runs on from there.
  now: Date | null = null;
  private rules: Rule[] = [];
  private child: ChildProcess | null = null;
  private files: Map<string, Buffer> | null = null;
  private readonly proxy = createServer((req, res) => void this.pass(req, res));

  // Two ports beside each other: the proxy's, and the one of the server behind it.
  constructor(
    private readonly port: number,
    readonly folder: string,
  ) {
    this.url = `http://127.0.0.1:${port}`;
  }

  private run(command: string, stdin: 'ignore' | 'pipe' = 'ignore'): ChildProcess {
    const env = { PATH: process.env.PATH, HOME: process.env.HOME, TMPDIR: process.env.TMPDIR, ADDR: `127.0.0.1:${this.port + 1}`, APP_URL: this.url, DATA_DIR: this.folder, APP_SECRET: process.env.E2E_SECRET, SEED_PASSWORD: process.env.E2E_PASSWORD, TEST_CLOCK: this.now?.toISOString() ?? '' };
    return spawn('./bin/audit', [command], { cwd: '..', env, stdio: [stdin, 'ignore', 'ignore'] });
  }

  async seed(): Promise<void> {
    const [code] = (await once(this.run('seed'), 'exit')) as [number | null];
    if (code !== 0) throw new Error('The sample data was not made.');
  }

  // The first person of an empty app, from what somebody types in a terminal.
  async addOwner(...typed: string[]): Promise<void> {
    const child = this.run('owner', 'pipe');
    child.stdin!.end(typed.map((line) => `${line}\n`).join(''));
    const [code] = (await once(child, 'exit')) as [number | null];
    if (code !== 0) throw new Error('The owner was not added.');
  }

  async start(): Promise<void> {
    const child = this.run('serve');
    this.child = child;
    for (;;) {
      if (child.exitCode !== null) throw new Error('The server did not start.');
      const well = await fetch(`http://127.0.0.1:${this.port + 1}/api/health`).then((r) => r.ok, () => false);
      if (well) break;
      await new Promise((done) => setTimeout(done, 25));
    }
    this.proxy.listen(this.port, '127.0.0.1');
    await once(this.proxy, 'listening');
  }

  // The server may be writing at the same moment. This waits its turn as long as the server does.
  private database(): DatabaseSync {
    return new DatabaseSync(join(this.folder, 'audit.db'), { timeout: 5000 });
  }

  // Somebody else in the company, with the password of the owner.
  addPerson(email: string): void {
    const db = this.database();
    const owner = db.prepare('SELECT * FROM users WHERE is_owner = 1').get()!;
    const { id: role } = db.prepare(`SELECT id FROM roles WHERE type = 'auditor'`).get() as { id: string };
    const person = { ...owner, id: '01980000-0000-7000-8000-000000000001', email, first_name: 'Ben', last_name: 'Hale', is_owner: 0, role_id: role };
    db.prepare(`INSERT INTO users (${Object.keys(person).join()}) VALUES (${Object.keys(person).map(() => '?').join()})`).run(...Object.values(person));
    db.close();
  }

  // Somebody becomes an admin, who may approve audits and fixes everywhere.
  makeAdmin(email: string): void {
    const db = this.database();
    const { changes } = db.prepare(`UPDATE users SET role_id = (SELECT id FROM roles WHERE type = 'admin') WHERE email = ?`).run(email);
    db.close();
    if (changes !== 1) throw new Error(`Nobody has the email ${email}.`);
  }

  // What waits for its next try is due now. The server looks when the next email is sent.
  hurry(): void {
    const db = this.database();
    db.prepare('UPDATE jobs SET run_at = created_at WHERE done_at IS NULL').run();
    db.close();
  }

  // Nothing answers at the address after this.
  async stop(): Promise<void> {
    if (this.proxy.listening) {
      const closed = once(this.proxy, 'close');
      this.proxy.close();
      this.proxy.closeAllConnections();
      await closed;
    }
    const { child } = this;
    this.child = null;
    if (!child || child.exitCode !== null) return;
    const gone = once(child, 'exit');
    child.kill('SIGTERM');
    await gone;
  }

  // Lets the next requests that match go wrong. Resolves when the last of them did.
  next(match: RegExp, mishap: Mishap, times = 1): Promise<void> {
    return new Promise((happened) => this.rules.push({ match, mishap, left: times, happened }));
  }

  // How often the server took something in, by a part of "METHOD /path".
  taken(match: RegExp): number {
    return this.stored.filter(({ line, status }) => match.test(line) && status < 300).length;
  }

  // From now on the server has a newer version of the app, and nothing of the old one.
  release(): void {
    const dist = readdirSync('dist', { recursive: true, withFileTypes: true }).filter((file) => file.isFile());
    const contents = new Map(dist.map((file) => [join(file.parentPath, file.name).slice('dist'.length), readFileSync(join(file.parentPath, file.name))]));
    const renamed = [...contents.keys()].flatMap((path) => {
      const [, name, hash, ending] = /([^/]+)-([\w-]{8})(\.(?:js|css))$/.exec(path) ?? [];
      return name ? [[`${name}-${hash}${ending}`, `${name}-Release2${ending}`] as const] : [];
    });
    const change = (text: string) => renamed.reduce((all, [before, after]) => all.replaceAll(before, after), text);
    this.files = new Map(
      [...contents].map(([path, bytes]) => {
        if (!/\.(html|js|css)$/.test(path)) return [path, bytes];
        let text = change(bytes.toString());
        if (path === '/index.html') text = text.replace('<html', '<html data-release="2"');
        if (path === '/sw.js') text = text.replace(/"revision":"\w+","url":"index\.html"/, '"revision":"2","url":"index.html"');
        return [change(path), Buffer.from(text)];
      }),
    );
  }

  private async pass(req: IncomingMessage, res: ServerResponse): Promise<void> {
    req.on('error', () => {});
    const line = `${req.method} ${req.url}`;
    const rule = this.rules.find(({ match, left }) => left > 0 && match.test(line));
    const done = () => {
      if (rule && --rule.left === 0) rule.happened();
    };
    if (rule?.mishap === 'cut') {
      const half = Number(req.headers['content-length']) / 2;
      let got = 0;
      req.on('data', (chunk: Buffer) => {
        got += chunk.length;
        if (got < half || req.destroyed) return;
        req.destroy();
        done();
      });
      return;
    }
    if (rule?.mishap === 'stuck') return done();
    const held = rule && typeof rule.mishap === 'object' && 'held' in rule.mishap ? rule.mishap.held : null;
    if (rule && typeof rule.mishap === 'object' && 'status' in rule.mishap) {
      const { status, message } = rule.mishap;
      req.resume();
      req.on('end', () => {
        res.writeHead(status, { 'Content-Type': 'application/json' }).end(JSON.stringify({ error: { code: 'test', message, fields: {} } }));
        done();
      });
      return;
    }
    const path = new URL(req.url!, this.url).pathname;
    if (this.files && !/^\/(api|print)\//.test(path)) {
      const file = this.files.get(path) ?? (extname(path) ? undefined : this.files.get('/index.html'));
      res.writeHead(file ? 200 : 404, { 'Content-Type': types[extname(path) || '.html'] ?? 'text/plain', 'Cache-Control': 'no-cache' }).end(file);
      return;
    }
    const onward = request({ host: '127.0.0.1', port: this.port + 1, method: req.method, path: req.url, headers: req.headers }, (answer) => {
      this.stored.push({ line, status: answer.statusCode! });
      if (rule) done();
      if (rule && !held) {
        answer.resume();
        return;
      }
      answer.on('error', () => res.destroy());
      void Promise.resolve(held).then(() => {
        res.writeHead(answer.statusCode!, answer.headers);
        answer.pipe(res);
      });
    });
    onward.on('error', () => res.destroy());
    res.on('close', () => onward.destroy());
    req.pipe(onward);
  }
}
