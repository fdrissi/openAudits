// Command audit runs the audit app.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // for a server without zone files

	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/auth"
	"audit/internal/checklists"
	"audit/internal/config"
	"audit/internal/db"
	"audit/internal/downloads"
	"audit/internal/files"
	"audit/internal/httpapi"
	"audit/internal/jobs"
	"audit/internal/mail"
	"audit/internal/messages"
	"audit/internal/pdf"
	"audit/internal/photos"
	"audit/internal/results"
	"audit/internal/schedule"
	"audit/internal/seed"
	"audit/internal/setup"
	"audit/internal/storages"
	"audit/web"
)

const version = "0.1.0"

const usage = `Usage: audit <command>

  serve           run the app
  migrate         bring the database up to date
  owner           make the owner, who can sign in
  owner --reset   set a new password for the owner
  seed            add the sample company to an empty database
  backup FILE     write a copy of the data to a new file, also while the app runs
  restore FILE    put such a copy into the data folder, which must be empty
  bulk            add 5,000 sites, 200 checklists and 2,000 audits with 20,000 photos and 20,000 actions to the sample company, to measure speed
  version         print the version
`

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "audit:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	command := ""
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	reset := command == "owner" && len(args) == 1 && args[0] == "--reset"
	file := ""
	if command == "backup" || command == "restore" {
		if len(args) != 1 || strings.HasPrefix(args[0], "-") {
			return fmt.Errorf("%s needs the name of one file\n\n%s", command, usage)
		}
		file = args[0]
	} else if len(args) > 0 && !reset {
		return fmt.Errorf("%s does not take %q\n\n%s", command, args[0], usage)
	}
	switch command {
	case "version":
		fmt.Println(version)
		return nil
	case "serve", "migrate", "owner", "seed", "bulk", "backup", "restore":
	default:
		return errors.New("choose a command\n\n" + usage)
	}

	settings, err := config.Load(".env")
	if err != nil {
		return err
	}
	if command == "serve" {
		if err := settings.CheckServe(); err != nil {
			return err
		}
	}
	// These two come first, because the others make a database that is not there and bring it up to date.
	switch command {
	case "backup":
		return makeBackup(ctx, settings.DataDir, file)
	case "restore":
		return restore(ctx, settings.DataDir, file)
	}
	database, err := db.Open(ctx, settings.DataDir)
	if err != nil {
		return err
	}
	defer database.Close()
	applied, err := database.Migrate(ctx)
	if err != nil {
		return err
	}

	switch command {
	case "migrate":
		fmt.Printf("The database is up to date. New changes: %d\n", applied)
		return nil
	case "owner":
		return owner(ctx, database, reset)
	case "seed":
		places, err := storages.New(storages.Options{DB: database, Log: slog.Default(), Now: settings.Now, Secret: settings.Secret, Dir: settings.DataDir})
		if err != nil {
			return err
		}
		defer places.Close()
		kept, err := files.New(files.Options{DB: database, Storages: places, Dir: settings.DataDir, Now: settings.Now})
		if err != nil {
			return err
		}
		added, err := seed.Run(ctx, database, kept, settings.SeedPassword, settings.Now())
		if err != nil {
			return err
		}
		if !added {
			fmt.Println("The sample data is already here. Nothing was changed.")
			return nil
		}
		fmt.Printf("Sample data added. Sign in as %s with SEED_PASSWORD from .env\n", seed.OwnerEmail)
		return nil
	case "bulk":
		return seed.Bulk(ctx, database, seed.Large, settings.Now())
	default:
		return serve(ctx, settings, database)
	}
}

func serve(ctx context.Context, settings config.Config, database *db.DB) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	var output slog.Handler = slog.NewTextHandler(os.Stderr, nil)
	if settings.Env == "production" {
		output = slog.NewJSONHandler(os.Stderr, nil)
	}
	log := slog.New(output)

	printURL, err := settings.PrintURL()
	if err != nil {
		return err
	}
	var print pdf.Print
	var draw photos.Draw
	if path := pdf.FindChrome(settings.ChromePath); path != "" {
		chrome := pdf.NewChrome(path, printURL)
		defer chrome.Close()
		print, draw = chrome.Print, chrome.Draw
	} else {
		log.Warn("Google Chrome was not found, so no PDF can be made, and no photo that was drawn on can be downloaded. CHROME_PATH can name it")
	}
	queue := jobs.New(database, log, settings.Now)
	saved := audits.New(database, log, settings.Now)
	given := actions.New(database, settings.Secret, settings.Now)
	saved.OnFinish(given.Give)
	planned := schedule.New(database, settings.Now)
	saved.OnBegin(planned.Start)
	saved.OnFinish(planned.Finish)
	saved.OnRemove(planned.Remove)
	queue.HandleFor(schedule.Job, 10*time.Minute, planned.PlanAll)
	told := messages.New(database, settings.Now)
	queue.Handle(messages.SettleJob, told.SettleAll)
	// The emails that these two queue go out now and not in the next round.
	thenSend := func(look jobs.Handler) jobs.Handler {
		return func(ctx context.Context, payload []byte) error {
			defer queue.Wake()
			return look(ctx, payload)
		}
	}
	queue.Handle(schedule.WatchJob, thenSend(planned.Watch))
	queue.HandleFor(actions.WeeklyJob, 10*time.Minute, thenSend(given.Weekly))
	if err := errors.Join(schedule.Begin(ctx, database.Write, settings.Now()), actions.BeginWeekly(ctx, database.Write, settings.Now()), messages.Begin(ctx, database.Write, settings.Now())); err != nil {
		return err
	}
	places, err := storages.New(storages.Options{DB: database, Queue: queue, Log: log, Now: settings.Now, Secret: settings.Secret, Dir: settings.DataDir})
	if err != nil {
		return err
	}
	defer places.Close()
	kept, err := files.New(files.Options{DB: database, Storages: places, Dir: settings.DataDir, Now: settings.Now})
	if err != nil {
		return err
	}
	// In a bucket on a slow line every copy takes a moment to delete.
	queue.HandleFor(audits.DropJob, time.Hour, kept.Drop)
	reports := pdf.New(pdf.Options{
		DB: database, Audits: saved, Files: kept, Queue: queue, Print: print, Base: printURL.String(),
		Dir: filepath.Join(settings.DataDir, "reports"), Now: settings.Now,
	})
	seen := photos.New(photos.Options{DB: database, Files: kept, Draw: draw, Base: printURL.String(), Now: settings.Now})
	made, err := downloads.New(downloads.Options{DB: database, Audits: saved, PDFs: reports, Photos: seen, Queue: queue, Log: log, Dir: filepath.Join(settings.DataDir, "downloads"), Now: settings.Now})
	if err != nil {
		return err
	}
	post, err := mail.New(mail.Options{
		DB: database, Audits: saved, Actions: given, Planned: planned, Messages: told, PDFs: reports, Queue: queue, Log: log, Now: settings.Now, Secret: settings.Secret, Origin: settings.URL,
		Dir: filepath.Join(settings.DataDir, "mail"),
	})
	if err != nil {
		return err
	}
	handler, err := httpapi.New(httpapi.Options{
		DB: database, Auth: auth.New(database, settings.Secret, settings.Now), Audits: saved, Actions: given, Files: kept, Storages: places, Reports: reports, Downloads: made, Mail: post, SetUp: setup.New(database, settings.Now), Checklists: checklists.New(database, settings.Now), Schedule: planned, Messages: told, Results: results.New(database, settings.Now), Photos: seen, Queue: queue, Log: log, Now: settings.Now,
		Origin: settings.URL, Secure: settings.Secure(), Client: web.Files(),
	})
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", settings.Addr)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(output, slog.LevelWarn),
	}
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()
	log.Info("ready", "open", settings.URL)

	// The jobs stop first, then Chrome, and the database last.
	working, stopWork := context.WithCancel(context.Background())
	var work sync.WaitGroup
	work.Go(func() { queue.Run(working) })
	defer work.Wait()
	defer stopWork()

	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
	}
	log.Info("stopping")
	// Open requests get this long to finish. The database is closed after them.
	closing, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return server.Shutdown(closing)
}
