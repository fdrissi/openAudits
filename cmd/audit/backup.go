package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"audit/internal/backup"
)

// Ctrl-C ends both of these cleanly, so that no half file or folder stays behind.
func makeBackup(ctx context.Context, dir, file string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	has, err := backup.Make(ctx, dir, file)
	if err != nil {
		return err
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	fmt.Printf("Backup made: %s, %.1f MB, with the database and %s.\n", file, float64(info.Size())/1e6, counted(has.Files))
	tell(has)
	fmt.Println("Keep APP_SECRET from .env in another safe place. It is not in the backup, and without it the saved passwords of the mail server and the photo storage cannot be read.")
	return nil
}

func restore(ctx context.Context, dir, file string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	has, err := backup.Restore(ctx, file, dir)
	if err != nil {
		return err
	}
	fmt.Printf("Restored to %s: the database and %s.\n", dir, counted(has.Files))
	tell(has)
	fmt.Println("Before you start the app, put the APP_SECRET that belongs to this data into .env. It is not in the backup.")
	return nil
}

// tell names what is not in a backup.
func tell(has backup.Contents) {
	for _, storage := range has.Outside {
		fmt.Printf("Not in it: %s in the photo storage %q. They stay there, and outside.txt in the backup lists them.\n", counted(storage.Files), storage.Name)
	}
	if len(has.Lost) > 0 {
		fmt.Printf("Not in it, because the data folder does not have them any more or they are damaged:\n")
		for _, key := range has.Lost {
			fmt.Println("  " + key)
		}
	}
}

func counted(files int) string {
	if files == 1 {
		return "1 photo or other file"
	}
	return fmt.Sprintf("%d photos and other files", files)
}
