# openAudits

Checklists, audits and signed reports for the sites of one company: done on a phone, also with no signal, and set up in a browser. One program with one database file, on your own computer or server.

![Overview in the browser: the latest score of each checklist at each site, and the questions that fail again and again](docs/screenshots/overview.png)

| Today | An audit | Sign off | An action |
| --- | --- | --- | --- |
| ![Today on a phone: audits that are due, in progress and finished](docs/screenshots/today.png) | ![A question that failed, with a comment, a photo and an action](docs/screenshots/audit.png) | ![Sign off: what failed, a summary note and a signature](docs/screenshots/sign-off.png) | ![An action that was fixed, with a photo, waiting for approval](docs/screenshots/action.png) |

More pictures: [the checklist builder](docs/screenshots/builder.png), [Trends](docs/screenshots/trends.png), [the first page of a report as a PDF](docs/screenshots/report.png). The company and the people in them are made up.

## What it does

- **Audits on a phone.** Answers, comments, photos, files and a signature. With no signal everything stays on the phone and is sent later.
- **Checklists.** Sections, answer types, scores, critical questions, and questions that depend on an answer. Built in the browser, or read from Excel, CSV or Word.
- **Reports.** Each finished audit becomes a PDF with score, failures, photos and signature. It can go out by email by itself.
- **Actions.** What failed gets a person, a date and a priority. A fixer needs no account: a link in an email is enough.
- **Approvals.** Rules say which audits and which fixes somebody has to approve.
- **Schedules.** Audits that come back every day, week or month, with reminders.
- **Results.** Overview, trends and repeated failures by site, checklist, question and person, with export to Excel.
- **People and access.** Roles say what somebody may do, rules say at which sites and with which checklists.
- **Messages.** Tell people something in the app, and see who has read it.
- **Your data stays with you.** It sends nothing anywhere, except emails through a mail server that you enter and photos to a storage that you choose.

## Quick start

| What | Version | For |
| --- | --- | --- |
| Go | 1.27.5 or later | building the program |
| Node.js | 26 or later, `.nvmrc` has the exact one | building the pages |
| pnpm | 10.32.0 | the packages of the pages |
| git, make and openssl | any | getting the source and running the commands |
| Google Chrome or Chromium | a current one | making PDFs, while the app runs |

If you use nvm and it has the version in `.nvmrc`, `make` takes that one by itself. Otherwise it takes the `node` on your `PATH`. Without Chrome everything works but the PDFs. The packages are fetched the first time, after that no internet is needed.

With a sample company:

```sh
git clone https://github.com/fdrissi/openAudits.git
cd openAudits
make setup
make build
./bin/audit serve
```

`make setup` writes `.env` with new secrets and adds the sample. Open <http://127.0.0.1:8080> and sign in as `owner@northside.example`. The password is `SEED_PASSWORD` in `.env`:

```sh
grep SEED_PASSWORD .env
```

Ctrl-C stops the app. If port 8080 is taken, change `ADDR` in `.env`.

## With your own data

Without the sample, in a new clone:

```sh
make .env
make build
./bin/audit owner
./bin/audit serve
```

`./bin/audit owner` asks for your email, name and a password. After you sign in, **Get started** leads you through the seven steps: company, sites, checklist, report design, people, email delivery and fixers.

If the sample is there already, stop the app and put it aside first:

```sh
mv data sample-data
./bin/audit owner
```

To use it on phones it needs an address with https. That, the settings, email, backups and updates are in [docs/running.md](docs/running.md).

## How it is built

A Go server with SQLite, and a client in React and TypeScript that is built into the program. The phone keeps an audit in its own store and sends each change when it can. The server checks every change again, and Chrome prints the report page of the app as the PDF. There is no other service to run.

[docs/architecture.md](docs/architecture.md) has the parts, and the way of an answer from the phone to the report.

## For coding agents

Start with [AGENTS.md](AGENTS.md): the commands, a map of the code and the rules that are not obvious. [llms.txt](llms.txt) is a short index of the documentation. To check a change:

```sh
make check
make test
make build
```

## Documentation

- [docs/running.md](docs/running.md): settings, email, photo storage, backup, restore, update, a server with https.
- [docs/architecture.md](docs/architecture.md): how the program is built.
- [AGENTS.md](AGENTS.md): how to change it, for people too.
- [LICENCES.md](LICENCES.md): every package in it, with version and licence.

## What is left out

- Notifications on the phone. The app says things on Today and by email.
- Other languages than English.
- Making a checklist from a PDF. Excel, CSV and Word work.
- Removing the personal data of one person. A person can be disabled.
- Taking back an approval. The report has left by then.
- Numbers for audits. They are found by checklist, site, date and auditor.
- More than one company in one app. Departments divide one company.

## Status

Young, and not yet used on a public server. It was built and tested on macOS. The tests run it in Chromium and WebKit at the size of a phone, with a mail server and a storage of their own. It was never tried with a real phone, a real mail provider or a real storage provider, and the Linux build was made but not run.

## Licence

The source is under the MIT licence, see [LICENSE](LICENSE).

The built program contains `heic`, the reader of HEIC photos, which is under the AGPL-3.0-only or a commercial licence of its makers. Whoever passes on a built program, or offers it to others over a network, has to follow one of the two. [LICENCES.md](LICENCES.md) says which ways there are, and lists everything else that is in the program.
