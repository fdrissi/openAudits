package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/term"

	"audit/internal/auth"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/setup"
)

// owner makes the first person, or gives them a new password.
func owner(ctx context.Context, database *db.DB, reset bool) error {
	id, email, err := auth.Owner(ctx, database.Read)
	if err != nil && !errors.Is(err, auth.ErrNoOwner) {
		return err
	}
	exists := err == nil
	if reset {
		if !exists {
			return errors.New("there is no owner yet. Run audit owner")
		}
		fmt.Printf("New password for %s\n", email)
		password, err := newTerminal().password(email)
		if err != nil {
			return err
		}
		if err := auth.ResetPassword(ctx, database, id, password, time.Now()); err != nil {
			return err
		}
		fmt.Println("Password changed. You are signed out on every device.")
		return nil
	}
	if exists {
		return fmt.Errorf("%s is already the owner. Run audit owner --reset for a new password", email)
	}

	ask := newTerminal()
	person := model.Me{IsOwner: true, TimeZone: zoneHere()}
	if person.Email, err = ask.line("Email"); err != nil {
		return err
	}
	if err := auth.CheckEmail(person.Email); err != nil {
		return err
	}
	if person.FirstName, err = ask.line("First name"); err != nil {
		return err
	}
	if person.FirstName == "" {
		return errors.New("enter a first name")
	}
	if person.LastName, err = ask.line("Last name"); err != nil {
		return err
	}
	password, err := ask.password(person.FirstName, person.LastName, person.Email)
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(ctx, password)
	if err != nil {
		return err
	}
	err = database.Tx(ctx, func(tx *sql.Tx) error {
		// The owner needs a company to belong to. It gets its real name in the app.
		company := model.Company{ID: uuid.Must(uuid.NewV7()).String(), Name: setup.Unnamed, BrandColour: "#1F3A5F"}
		if err := companies.Add(ctx, tx, company, time.Now()); err != nil {
			return err
		}
		return auth.AddUser(ctx, tx, company.ID, person, hash, time.Now())
	})
	if err != nil {
		return err
	}
	fmt.Printf("Owner added. You can sign in now. Your time zone is %s, you can change it in Settings.\n", person.TimeZone)
	return nil
}

type terminal struct{ lines *bufio.Reader }

func newTerminal() terminal { return terminal{bufio.NewReader(os.Stdin)} }

func (t terminal) line(label string) (string, error) {
	fmt.Print(label + ": ")
	text, err := t.lines.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && text != "") {
		return "", errors.New("nothing was typed")
	}
	return strings.TrimSpace(text), nil
}

// password asks twice and hides what is typed on a real terminal.
func (t terminal) password(about ...string) (string, error) {
	first, err := t.hidden("Password")
	if err != nil {
		return "", err
	}
	if err := auth.CheckNewPassword(first, about...); err != nil {
		return "", err
	}
	second, err := t.hidden("Password again")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("the two passwords are not the same")
	}
	return first, nil
}

func (t terminal) hidden(label string) (string, error) {
	stdin := int(os.Stdin.Fd())
	if !term.IsTerminal(stdin) {
		return t.line(label)
	}
	fmt.Print(label + ": ")
	typed, err := term.ReadPassword(stdin)
	fmt.Println()
	return string(typed), err
}
