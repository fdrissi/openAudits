# How openAudits is built

One Go program, `bin/audit`. It holds the API, the jobs in the background and the built client. Its data is one SQLite file, `audit.db`, and a folder of files. There is no other service to run: no queue, no cache, no separate web server.

```text
phone or browser                      server (one program)
web/src: screens, parts               internal/httpapi: routes and guards
        |                                     |
web/src/store: IndexedDB  -- /api -->  audits, actions, schedule, ...
        outbox                                |
                                       SQLite, files, jobs --> Chrome --> PDF --> email
```

## The server

`cmd/audit` reads the settings, opens the database and starts the server, or runs one of the other commands (`owner`, `seed`, `backup` and so on). `cmd/licences` writes `LICENCES.md`. Everything else is in `internal/`:

| Package | What it does |
| --- | --- |
| `access` | decides what a person may do, and with which sites and checklists. Nothing else does |
| `actions` | what happens to an action after its audit is finished: steps, history, lists, links for fixers without a login |
| `approvals` | decides which rule asks for the approval of an audit or a fix, and who is asked |
| `audits` | audits with their answers and actions, from the first tap to the finished report |
| `auth` | signs people in and keeps their sessions |
| `backup` | makes one file of the database and the files, and puts it back in an empty folder |
| `cases` | runs the cases in `testdata/` that the client must pass too |
| `checklists` | checklists, their published versions, and the examples to start from |
| `companies` | the company with its departments, sites and people, as an audit needs them |
| `config` | reads the settings from the environment and `.env` |
| `db` | opens the database and brings it up to date |
| `downloads` | makes large zips and exports in the background, for the person who asked |
| `files` | takes in the bytes of photos and other files, and gives them back |
| `httpapi` | the JSON API under `/api`, and the built client for the rest |
| `jobs` | runs the work that nobody should wait for |
| `mail` | writes and sends emails. Without a mail server each one becomes a file |
| `messages` | messages to people in the app: who gets them, on which days, who has read them |
| `model` | the shapes that the server and the client share |
| `packed` | looks into an Excel or Word file before anything is read from it |
| `pdf` | makes the PDF of a finished audit with Chrome |
| `photos` | finds the photos of the reports, and makes them ready to download |
| `pictures` | turns a picture from a phone into the copies that the app shows |
| `results` | works out every figure about more than one audit |
| `schedule` | plans audits: which days, when they are due, who does them |
| `scoring` | works out the result of an audit |
| `seed` | the sample company, and a large one for the speed tests |
| `setup` | what a company is set up with: people, departments, fixers, tags, priorities, sites, branding |
| `sheets` | reads and writes Excel and CSV files |
| `storage` | keeps the bytes of files, in a folder or in a bucket |
| `storages` | knows which places a company uses, and which of them has a file |
| `testkit` | a database for each Go test |
| `validation` | says what an audit still needs before it can be finished |
| `vault` | encrypts what the database must not hold in the open, such as the password of a mail server |
| `word` | reads headings, lists, tables and paragraphs of a Word file |

`migrations/` has the tables, `web/embed.go` puts the built client into the program.

## The client

React and TypeScript, built by Vite. The same app serves the phone and the wide screen.

| Part of `web/src` | What it is |
| --- | --- |
| `main.tsx` | the routes. The wide pages are loaded when they are opened |
| `screens/` | one file for each page |
| `parts/` | what pages are made of: buttons, fields, lists, the report itself |
| `store/` | what is kept on the device, and the outbox |
| `api/` | `client.ts` calls the server, `types.ts` is made from `internal/model` |
| `sw.ts` | the service worker, which keeps the built app on the phone |
| `session.ts` | who is signed in, and what the server gave them to work with |
| `fix.tsx`, `approve.tsx` | the pages behind links in emails, for people without an account |
| `theme.css` | every colour, size and space |

The other files next to them hold one rule or one tool each, such as `scoring.ts` or `dates.ts`, often with a test beside it.

## From an answer to the report

1. **On the phone.** A tap writes the answer into IndexedDB (`store/db.ts`), and in the same step a note into the outbox that this answer has to be sent. The screen shows what is in the store, so it is the same with and without a signal.
2. **The outbox.** `store/outbox.ts` sends one thing at a time and in order: the audit before its answers, a photo before the finish. An item only points at the thing, so ten changes to one answer are sent once, as it is now. When the server cannot be reached it waits from 2 seconds up to 5 minutes, or until there is a signal again. What the server refuses stays on the phone, with the reason.
3. **The API.** `PUT /api/audits/{id}/answers/{questionId}` with a revision number. Ids are made on the phone, so sending the same thing twice does no harm. `internal/httpapi` checks who may call it, `internal/audits` checks the rest and writes it into the database.
4. **Finish.** The phone sends the revision of every answer and action and the SHA-256 of every file. If the server lacks something it says what, and the phone sends that again. Then the server works out the score by itself, freezes everything the report shows, and adds a job for the PDF, all in one transaction.
5. **The PDF.** The job opens the report page of the app (`/print`) in Chrome with a token that works once, and prints it. So the screen and the paper are the same.
6. **Email.** If the checklist has recipients, the report goes to them after that. When the audit has to be approved, the report waits until it is.

## Offline

- The service worker holds only files of the build. What people enter is in IndexedDB, and nothing under `/api` goes through the service worker.
- Each person has a store of their own on a device. Signing out does not throw away what was not sent.
- An audit on the phone has its own copy of the checklist, the site and the people, so it can be done and shown with no signal.
- An audit can be started, done, signed and finished offline. The pages for a wide screen need the server.
- A new version of the app waits until the person takes it or closes every window.

## Permissions

Every route in `internal/httpapi/routes.go` has a guard that says who may call it, such as `signedIn`, `owner` or `may(..., permission)`. A route without one does not compile. Roles hold the permissions. Access rules narrow a person to sites and checklists. The owner may do everything.

`web/src/access.ts` has the same rules, only to hide what a person cannot do. The server decides.

## Files and photos

`storage` has one interface with four calls (`Put`, `Get`, `Delete`, `Stat`) and two drivers: a folder, and a bucket that works like S3. The bytes are found by key, the database knows what they belong to. `storages` keeps track of which place has which file, and moves files from one to another while the app runs.

Every photo is encoded again as a full, a report and a small copy. Nothing that was hidden in the file survives, such as the place where it was taken.

## Jobs

Jobs are rows in the table `jobs`, so they survive a restart. Each kind runs one at a time. One that fails is tried again after 2 seconds, 10 seconds, 1 minute, 5 minutes and then every hour. A job can run twice, for example when the app was stopped half way, so each must do no harm the second time. The PDF, emails, reminders, the schedule and moving files are all jobs.

## The database

- SQL is written by hand, there is no ORM.
- One connection writes, several read. Writes queue and are short.
- Times are UTC text with milliseconds. Dates such as the day of an audit are plain dates.
- `migrations/` has numbered files that run at the start, with goose. They are inside the program.
- Little is ever deleted, mostly archived, because audits and reports point to it.

## The same rule in two languages

Some rules are needed on the phone without a signal and again on the server: the score, what is missing, the steps of an action, permissions, dates of a schedule, texts of emails and more. They exist in Go and in TypeScript. `testdata/` has their cases as JSON, `internal/cases` runs them in Go and `web/src/cases.test.ts` in TypeScript. A file of cases that one side does not run fails the tests.
