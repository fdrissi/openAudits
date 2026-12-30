# AGENTS.md

For coding agents, and for people who change the code. What the app is stands in [README.md](README.md), how it is built in [docs/architecture.md](docs/architecture.md), how it is run in [docs/running.md](docs/running.md).

## Commands

Run `make` in the root folder. Needed: Go 1.27.5, Node.js 26, pnpm 10.32.0, a C compiler for the race detector, and Chrome or Chromium for the tests that make a PDF.

| Command | What it does | How long |
| --- | --- | --- |
| `make setup` | packages, `.env` with new secrets, sample data in `data/` | the first time as long as the downloads |
| `make dev` | the app on <http://127.0.0.1:5173>, pages reload as they change. Restart it after a change in Go | until Ctrl-C |
| `make build` | the client and then `bin/audit` | seconds |
| `make check` | `go vet`, `gofmt`, `tsc`, and whether `LICENCES.md` is up to date | seconds |
| `make test` | `make test-go` and `make test-web` at once | about a minute, longer the first time |
| `make e2e` | builds, gets the browsers for Playwright, runs over 800 browser tests | about 16 minutes |
| `make types` | writes `web/src/api/types.ts` from `internal/model` | seconds |
| `make licences` | writes `LICENCES.md` from the packages | seconds |

After a change run `make check`, `make test` and `make build`, and the browser tests of what you touched. Run all of them (`make e2e`) after a change to the store, the outbox, the session or the shared parts.

One Go test:

```sh
go test ./internal/cases -run TestSharedCases
```

One Vitest file:

```sh
cd web
pnpm exec vitest run src/cases.test.ts
```

One Playwright file in one project. It runs `bin/audit`, so build first:

```sh
make build
cd web
pnpm exec playwright install chromium webkit
pnpm exec playwright test e2e/messages.spec.ts --project=chromium-390 --no-deps
```

The projects are `chromium-390` (phone), `chromium-1280` (wide), `webkit-390` (phone), `settings` and `speed`. `speed` measures time: run it with nothing else busy.

**Node 26.** `make` takes the version in `.nvmrc` from nvm when it is there. Commands without `make` take what is on your `PATH`, so run `nvm use` first. With an older Node pnpm only warns, and later the browser tests can fail with "database is locked".

## Map

| Folder | What is there |
| --- | --- |
| `cmd/audit` | the program and its commands |
| `cmd/licences` | writes `LICENCES.md` |
| `internal/` | the server, one package for each subject. Each says at its top what it is for |
| `internal/httpapi/routes.go` | every address of the API with its guard |
| `internal/model` | the shapes that the server and the client share |
| `migrations/` | the tables, as numbered SQL files |
| `testdata/` | cases for the rules that exist in Go and in TypeScript |
| `web/src/screens`, `web/src/parts` | pages, and what they are made of |
| `web/src/store` | what is kept on the phone, and the outbox |
| `web/e2e` | browser tests, with their helpers in the files without `.spec` |

## Rules that are not obvious

**Files that are made.** Never edit `web/src/api/types.ts` or `LICENCES.md` by hand. Change `internal/model` and run `make types`, or change the packages and run `make licences`.

**Migrations.** A change to the tables is a new file in `migrations/` with the next number. Never change one that is there: somebody's database has run it already. When a migration changes rows, test it with old rows in `migrations/upgrade_test.go`.

**One rule, two languages.** Scoring, validation, access, steps of an action, dates of a schedule and some more exist in Go and in TypeScript. Change both, and add the case to `testdata/`. `internal/cases` and `web/src/cases.test.ts` run every file there.

**The phone comes first.** What a person does in an audit is written to the store on the phone and sent by the outbox. Do not call the API from a screen for that. Ids are made on the phone (`web/src/ids.ts`) and everything is sent with `PUT`, so each request must do no harm when it comes twice. A new kind of thing to send needs its place in the order in `web/src/store/outbox.ts`. A phone may still have data from an older version: a change to the store in `web/src/store/db.ts` is a new version of it, never a changed one.

**The server decides.** Every route has a guard in `routes.go`, and the service checks the sites and checklists with `internal/access`. What the client hides is only for comfort. When you add a route, test it with somebody who may not use it.

**A finished report never changes by itself.** It shows what was frozen when it was finished, not what the checklist, the site or the person is called today.

**Jobs can run twice.** They must do no harm the second time.

**Plain SQL.** No ORM and no query builder. Values go in as parameters, never into the text. Keep write transactions short: there is one writer, and no network call belongs inside one.

**Size and speed.** The first script that a phone loads is at most 200 KB compressed, checked in `web/e2e/base.spec.ts`. Load a page for the wide screen only when it is opened. `web/e2e/speed.spec.ts` has the limits for time, with 2,000 audits.

**No outside addresses.** The app loads nothing from other servers: no fonts, scripts or pictures. A browser test fails when a page asks for another address, or writes an error to the console.

**Dependencies.** Few, with exact versions. Say why when you add one, and look at its licence.

## Tests

- No real email, no real bucket, no outside account. `web/e2e/mail.ts` and `web/e2e/bucket.ts` are servers for tests. Addresses end in `.example`.
- The browser tests start their own servers with new data, on ports 8091 and 8092 and from 8100 on. They do not touch `data/` or port 8080. For a server of your own take another port and folder:

  ```sh
  export DATA_DIR="$(mktemp -d)" ADDR=127.0.0.1:8095
  ./bin/audit seed
  ./bin/audit serve
  ```

- A Go test gets its own database from `internal/testkit` or `t.TempDir()`.
- In browser tests find things as a person does, by role and label. Wait for something that is seen, not for a time.
- Never make a test weaker to get it to pass.

## Style

- Simple, direct code. No layers for later, no dead code.
- A comment says why, or what a thing is for, in a plain sentence. It does not repeat the code. Exported names in Go have one.
- Texts in the app are `en-GB`, in plain words and short sentences. They say what happened and what to do. No em-dashes, in texts, comments or documentation.
- Go is formatted by `gofmt`. TypeScript has two spaces, single quotes and semicolons, as in the files around it.

## Never commit

`.env`, `data/`, `bin/`, backups, and anything with a real name, email address, password, key or photo. `APP_SECRET` and `SEED_PASSWORD` are secrets: do not print them in logs, tests or reports.
