# Running openAudits

Settings, email, photos, backups, updates and a server with https. How to start it the first time is in the [README](../README.md#quick-start).

The commands are for the folder of the project, with the program built by `make build`. The program is one file with everything in it, so Go, Node.js and pnpm are only needed where it is built. Google Chrome or Chromium is needed where it runs, to make PDFs. Without it everything else works.

`./bin/audit` without a command lists what it can do.

- [Settings in `.env`](#settings-in-env)
- [The password of the owner](#the-password-of-the-owner)
- [Email](#email)
- [Photo storage](#photo-storage)
- [Back up](#back-up)
- [Restore](#restore)
- [Update](#update)
- [On a server, with https](#on-a-server-with-https)
- [What to know behind a proxy](#what-to-know-behind-a-proxy)

## Settings in `.env`

The app reads `.env` in the folder where it is started. A variable of the environment with the same name wins. Restart the app after a change. Keep the file to yourself.

| Setting | What it is | If it is missing |
| --- | --- | --- |
| `APP_SECRET` | At least 32 random characters. It protects links in emails and the saved passwords of the mail server and the photo storage. Do not change it later: those passwords and all links would stop working | the app does not start |
| `ADDR` | Where the app listens, on this computer | `127.0.0.1:8080` |
| `APP_URL` | The address that people type, with no path, such as `https://audits.example.com`. Links in emails use it. With `https` sign-in only works over https | `http://` and `ADDR` |
| `ALLOW_REMOTE` | `1` lets `ADDR` be reached from other computers. Only behind something that adds https | only this computer |
| `DATA_DIR` | The folder with the database and the files | `data` |
| `APP_ENV` | `production` on a server: the log is then written as JSON | `development` |
| `CHROME_PATH` | Where Chrome is, if the app does not find it | it looks in the usual places |
| `SEED_PASSWORD` | The password of the owner of the sample. Only used while the sample is added | no sample can be added |
| `TEST_CLOCK` | Only for tests: starts the app at another time. It is refused with `APP_ENV=production` | the real time |

## The password of the owner

`./bin/audit owner` makes the owner of a new copy. When the password is lost, this asks for a new one:

```sh
./bin/audit owner --reset
```

## Email

In the app under **Connections**: server, encryption, port, user name and password, as your mail provider gives them, and the address the emails come from. **Send a test** shows whether it works.

Until a mail server is set, every email becomes a file in `data/mail` and nobody gets one.

Who gets the report of a checklist, and with which text, is under **Report design**, **Email delivery**. Emails that could not be sent are listed there and on the Schedule page, with "Try again".

## Photo storage

Photos and files are kept in the data folder. Under **Connections** you can add a bucket at Amazon S3, Backblaze B2, Cloudflare R2, Wasabi, DigitalOcean Spaces, MinIO or another storage that works like S3, test it, and move the files there. A bucket costs money at its provider. Give the key access to that one bucket only.

## Back up

While the app runs, or when it is stopped:

```sh
./bin/audit backup backup.zip
```

With the date in the name:

```sh
./bin/audit backup "audit-$(date +%Y-%m-%d).zip"
```

It never writes over a file. The file has the whole database, as it was at one moment, and the photos and files of the data folder. **Not in it:**

- **`APP_SECRET`.** Keep a copy of `.env` in another safe place. Without it the saved passwords of the mail server and the storage cannot be read, and you have to enter them again.
- Photos in a storage of your own. The command says how many there are, and `outside.txt` in the backup lists them.
- PDFs, which are made again when somebody opens them, prepared downloads, and emails that were written to `data/mail`.

The backup is not encrypted. It has names, email addresses and photos, so keep it as safe as the app. Keep it on another computer.

## Restore

Only into an empty data folder, never over data. Stop the app, put the old data aside, and restore:

```sh
mv data old-data
./bin/audit restore backup.zip
./bin/audit serve
```

Put the `APP_SECRET` that belongs to the backup into `.env` before you start. A backup that was cut off or changed is refused before anything is written.

Emails that were waiting when the backup was made go out after the start. To only look at a backup, restore it to another folder and leave the app stopped, or start it on a computer without a connection:

```sh
DATA_DIR=restored ./bin/audit restore backup.zip
```

## Update

1. Make a backup.
2. Stop the app.
3. Replace the files of the app, in a clone with `git pull`. Keep `.env` and `data`.
4. Build and start:

```sh
make build
./bin/audit serve
```

The database is brought up to date at the start. To do that alone, run `./bin/audit migrate`. To go back to an older version, restore the backup you made before with that older version: it cannot read a newer database.

Phones update by themselves: the app says that a new version is there, and what waits to be sent stays.

## On a server, with https

People can only use it on their phones when it has an address with https. Without https there is no work without a signal.

1. Build for the server. For Linux on an ordinary 64-bit processor (`arm64` instead of `amd64` for ARM):

   ```sh
   make client
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/audit-linux ./cmd/audit
   ```

   That one file is the whole app. Copy it to a folder on the server, with a user of its own that is not root. Chrome does not start as root.

2. Install Google Chrome or Chromium there.

3. Write `.env` in the same folder, readable for that user only:

   ```sh
   APP_ENV=production
   ADDR=127.0.0.1:8080
   APP_URL=https://audits.example.com
   DATA_DIR=data
   APP_SECRET=
   ```

   This makes a value for `APP_SECRET`:

   ```sh
   openssl rand -hex 32
   ```

4. Make the owner with `audit owner`, or restore a backup with its own `APP_SECRET`.

5. Let the system start `audit serve` in that folder and start it again when it stops. Ask it whether it is well:

   ```sh
   curl -fsS http://127.0.0.1:8080/api/health
   ```

6. Put a web server in front that has the certificate and passes everything on to `127.0.0.1:8080`, such as Caddy or nginx. It must let through uploads of 26 MB and wait at least a minute for an answer. Pass on no other port.

7. Make a backup every night with a new name, and copy it to another computer.

## What to know behind a proxy

Wrong passwords are counted for each email and for each address that connects. Behind a proxy every request comes from the address of the proxy, so 20 wrong tries by one person within 15 minutes stop everybody from signing in for up to 15 minutes. People who are signed in go on working. The app does not believe the header with the real address, because anybody can write one. It says so in the log and under **Connections**. If strangers can reach the address, let the proxy limit how often one address may try `/api/session`.
