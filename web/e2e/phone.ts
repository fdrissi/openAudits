import { mkdtempSync } from 'node:fs';
import { join } from 'node:path';
import {
  expect,
  test as base,
  type BrowserContext,
  type BrowserType,
  type Page,
  type PlaywrightTestArgs,
  type PlaywrightTestOptions,
  type PlaywrightWorkerArgs,
  type PlaywrightWorkerOptions,
  type TestFixture,
} from '@playwright/test';
import { expected } from './app';
import { BucketServer } from './bucket';
import { MailServer } from './mail';
import { OwnServer } from './server';

type Options = Parameters<BrowserType['launchPersistentContext']>[1];

// A browser that can be closed and opened again and still has what it stored, like the app on a phone.
export class Phone {
  readonly errors: string[] = [];
  readonly outside: string[] = [];
  // Set before opening it: this phone has a share sheet. What is shared stands in window.shared then.
  sharesFiles = false;
  // Set before opening it: the day it is on this phone.
  now: Date | null = null;
  context: BrowserContext | null = null;
  private readonly profile = mkdtempSync(join(process.env.E2E_DATA!, 'phone-'));

  constructor(
    private readonly browser: BrowserType,
    private readonly options: Options,
  ) {}

  async open(path = '/'): Promise<Page> {
    this.context = await this.browser.launchPersistentContext(this.profile, this.options);
    this.context.on('page', (page) => this.watch(page));
    await this.context.addInitScript((shares) => {
      const shared: { name: string; size: number }[] = [];
      Object.assign(window, { shared });
      Object.defineProperty(Navigator.prototype, 'canShare', { value: () => shares, configurable: true });
      const share = async ({ files }: { files: File[] }) => {
        if (!navigator.userActivation.isActive) throw new DOMException('No tap', 'NotAllowedError');
        shared.push(...files.map(({ name, size }) => ({ name, size })));
      };
      Object.defineProperty(Navigator.prototype, 'share', { value: share, configurable: true });
    }, this.sharesFiles);
    if (this.now) await this.context.clock.install({ time: this.now });
    const [page] = this.context.pages();
    this.watch(page!);
    await page!.goto(path);
    return page!;
  }

  // One more window of the same browser.
  async another(path = '/'): Promise<Page> {
    const page = await this.context!.newPage();
    await page.goto(path);
    return page;
  }

  async close(): Promise<void> {
    await this.context?.close();
    this.context = null;
  }

  private watch(page: Page): void {
    page.on('request', (request) => {
      const { origin, protocol } = new URL(request.url());
      if (origin !== this.options!.baseURL && protocol.startsWith('http')) this.outside.push(request.url());
    });
    page.on('pageerror', (error) => this.errors.push(String(error)));
    page.on('console', (message) => {
      if (message.type() === 'error' && !expected.test(message.text())) this.errors.push(message.text());
    });
  }
}

type Own = { now: Date | null; server: OwnServer };

const onePhone: TestFixture<Phone, PlaywrightTestArgs & PlaywrightTestOptions & PlaywrightWorkerArgs & PlaywrightWorkerOptions & Own> = async ({ now, server, playwright, browserName, viewport, userAgent, hasTouch, isMobile, deviceScaleFactor, locale }, use) => {
  const phone = new Phone(playwright[browserName], { baseURL: server.url, viewport, userAgent, hasTouch, isMobile, deviceScaleFactor, locale });
  phone.now = now;
  await use(phone);
  await phone.close();
  expect(phone.outside, 'requests to other addresses').toEqual([]);
  expect(phone.errors, 'errors in the console').toEqual([]);
};

// other is the phone of somebody else.
export const test = base.extend<Own & { phone: Phone; other: Phone; mail: MailServer; bucket: BucketServer }>({
  // The time it is at the server and on the phone when the test begins, instead of the real one.
  now: [null, { option: true }],
  // Ports below those that the computer gives out by itself, and two for each worker.
  server: async ({ now }, use, { parallelIndex }) => {
    const server = new OwnServer(8100 + parallelIndex * 2, mkdtempSync(join(process.env.E2E_DATA!, 'own-')));
    server.now = now;
    await server.seed();
    await server.start();
    await use(server);
    await server.stop();
  },
  phone: onePhone,
  other: onePhone,
  // Nothing goes through it until a test saves it in Connections.
  mail: async ({}, use) => {
    const mail = new MailServer();
    await mail.start();
    await use(mail);
    await mail.stop();
  },
  // Nothing goes to it until a test saves it in Connections.
  bucket: async ({}, use) => {
    const bucket = new BucketServer();
    await bucket.start();
    await use(bucket);
    await bucket.stop();
  },
});

// Waits until the app and everything it loads later is stored, as after the first visit.
export async function installed(page: Page): Promise<void> {
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
    if (!navigator.serviceWorker.controller) await new Promise((done) => navigator.serviceWorker.addEventListener('controllerchange', done, { once: true }));
  });
}

// A good moment to try again, as when the phone finds a signal or the person comes back to the app.
export const signal = (page: Page) => page.evaluate(() => dispatchEvent(new Event('online')) as unknown as void);

// What the phone's store has, as counts by name.
export function kept(page: Page, ...names: string[]): Promise<number[]> {
  return page.evaluate(async (names) => {
    const info = (await indexedDB.databases()).find(({ name }) => name?.startsWith('audit-'));
    const db = await new Promise<IDBDatabase>((done) => (indexedDB.open(info!.name!).onsuccess = (e) => done((e.target as IDBOpenDBRequest).result)));
    const counts = await Promise.all(names.map((name) => new Promise<number>((done) => (db.transaction(name).objectStore(name).count().onsuccess = (e) => done((e.target as IDBRequest<number>).result)))));
    db.close();
    return counts;
  }, names);
}
