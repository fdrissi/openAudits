// Command licences writes LICENCES.md: every package that ends up in the app, with its version and licence, from what is on
// this computer. With -check it compares instead and fails when the file is out of date.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const file = "LICENCES.md"

type part struct{ Name, Version, Licence string }

// inside is code that other packages carry within them and that no list of packages shows, as their own notices or build files
// name it. The version is the one that was looked at: another one stops the command until somebody has looked again.
var inside = map[string]struct {
	version string
	parts   []part
}{
	"modernc.org/libc":   {"v1.80.2", []part{{"musl libc", "", "MIT"}, {"go-netdb", "", "MIT"}, {"nixpkgs", "", "MIT"}}},
	"modernc.org/sqlite": {"v1.64.0", []part{{"SQLite", "3.54.1", "Public domain"}}},
	"github.com/gen2brain/heic": {"v0.7.2", []part{
		{"heic (Rust)", "0.1.6", "AGPL-3.0-only OR LicenseRef-Imazen-Commercial"}, {"archmage (Rust)", "0.9.27", unknown}, {"magetypes (Rust)", "0.9.27", unknown},
		{"enough (Rust)", "0.4.4", unknown}, {"whereat (Rust)", "0.1.5", unknown}, {"ultrahdr-core (Rust)", "0.4.1", unknown},
		{"linear-srgb (Rust)", "0.6.12", unknown}, {"safe_unaligned_simd (Rust)", "0.2.5", unknown}, {"memchr (Rust)", "2.8.2", unknown},
	}},
}

const unknown = "Not stated on this computer"

// usual are the licences that ask for no more than their text and the names of the authors to be passed on, or, for MPL, changes
// to its own files.
var usual = []string{"MIT", "BSD-2-Clause", "BSD-3-Clause", "Apache-2.0", "ISC", "OFL-1.1", "MPL-2.0"}

func main() {
	if err := run(slices.Contains(os.Args[1:], "-check")); err != nil {
		fmt.Fprintln(os.Stderr, "licences:", err)
		os.Exit(1)
	}
}

func run(check bool) error {
	server, err := goModules()
	if err != nil {
		return err
	}
	client, err := clientPackages("web")
	if err != nil {
		return err
	}
	text := page(server, client)
	if !check {
		return os.WriteFile(file, text, 0o644)
	}
	if was, err := os.ReadFile(file); err != nil || !bytes.Equal(was, text) {
		return errors.New(file + " is out of date: run make licences and look at what changed")
	}
	return nil
}

// goModules lists the modules linked into the program on every system it is built for, not only on this one.
func goModules() ([]part, error) {
	version, err := output(nil, "go", "env", "GOVERSION")
	if err != nil {
		return nil, err
	}
	found := map[string]part{"": {"Go, its library and its time zones", strings.TrimPrefix(strings.TrimSpace(version), "go"), "BSD-3-Clause"}}
	for _, system := range []string{"linux", "darwin", "windows"} {
		list, err := output([]string{"GOOS=" + system, "CGO_ENABLED=0"}, "go", "list", "-deps",
			"-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/audit")
		if err != nil {
			return nil, err
		}
		for line := range strings.Lines(list) {
			field := strings.Split(strings.TrimSpace(line), "\t")
			if len(field) != 3 || found[field[0]].Name != "" {
				continue
			}
			licence, err := licenceIn(field[2])
			if err != nil {
				return nil, err
			}
			found[field[0]] = part{field[0], field[1], licence}
		}
	}
	for name, more := range inside {
		if at := found[name].Version; at != more.version {
			return nil, fmt.Errorf("%s is now %q and was looked at as %s: see what it carries within it and change cmd/licences", name, at, more.version)
		}
		for _, p := range more.parts {
			p.Name += ", in " + name
			found[p.Name] = p
		}
	}
	return sorted(found), nil
}

// clientPackages lists what the client depends on, and on what that depends, and the two build tools that put lines of their own
// into its files.
func clientPackages(dir string) ([]part, error) {
	var own struct{ Dependencies map[string]string }
	if err := readJSON(filepath.Join(dir, "package.json"), &own); err != nil {
		return nil, err
	}
	found := map[string]part{}
	var add func(from, name string) error
	add = func(from, name string) error {
		if found[name].Name != "" {
			return nil
		}
		at, err := resolve(from, name)
		if err != nil {
			return err
		}
		var about struct {
			Version, License string
			Dependencies     map[string]string
		}
		if err := readJSON(filepath.Join(at, "package.json"), &about); err != nil {
			return err
		}
		if about.License == "" {
			about.License = unknown
		}
		found[name] = part{name, about.Version, about.License}
		if name == "vite" {
			return nil
		}
		for next := range about.Dependencies {
			if err := add(at, next); err != nil {
				return err
			}
		}
		return nil
	}
	for name := range own.Dependencies {
		if err := add(dir, name); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"tailwindcss", "vite"} {
		if err := add(dir, name); err != nil {
			return nil, err
		}
	}
	return sorted(found), nil
}

// resolve finds a package as Node does: in the nearest node_modules on the way up.
func resolve(from, name string) (string, error) {
	from, err := filepath.EvalSymlinks(from)
	if err != nil {
		return "", err
	}
	if from, err = filepath.Abs(from); err != nil {
		return "", err
	}
	for dir := from; ; dir = filepath.Dir(dir) {
		if at, err := filepath.EvalSymlinks(filepath.Join(dir, "node_modules", name)); err == nil {
			return at, nil
		}
		if dir == filepath.Dir(dir) {
			return "", fmt.Errorf("%s is not installed: run make setup", name)
		}
	}
}

func licenceIn(dir string) (string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "LICENSE*"))
	if err != nil {
		return "", err
	}
	for _, name := range files {
		if base := filepath.Base(name); base != "LICENSE" && base != "LICENSE.txt" && base != "LICENSE.md" {
			continue
		}
		text, err := os.ReadFile(name)
		if err != nil {
			return "", err
		}
		return recognise(string(text)), nil
	}
	return unknown, nil
}

func recognise(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	has := func(words string) bool { return strings.Contains(text, words) }
	switch {
	case has("Apache License Version 2.0"):
		return "Apache-2.0"
	case has("Mozilla Public License Version 2.0"):
		return "MPL-2.0"
	case has("Permission is hereby granted, free of charge, to any person obtaining a copy"):
		return "MIT"
	case has("Permission to use, copy, modify, and/or distribute this software"), has("Permission to use, copy, modify, and distribute this software"):
		return "ISC"
	case has("Redistribution and use in source and binary forms") && has("Neither the name"):
		return "BSD-3-Clause"
	case has("Redistribution and use in source and binary forms"):
		return "BSD-2-Clause"
	}
	return unknown
}

func page(server, client []part) []byte {
	var out bytes.Buffer
	out.WriteString(`# Licences

Everything by others that ends up in the app, with its version and licence. Tools that only build or test it are not here.
Written by ` + "`make licences`" + ` from the packages on this computer and compared by ` + "`make check`" + `: do not change it by hand.
The full texts are in the packages themselves. Whoever passes the app on to others passes those texts on with it.

`)
	var other []part
	for _, p := range slices.Concat(server, client) {
		if !slices.Contains(usual, p.Licence) {
			other = append(other, p)
		}
	}
	table(&out, "Not MIT, BSD, Apache, ISC, OFL or MPL", other)
	out.WriteString(`SQLite has no licence because its authors gave up all rights to it: anybody may use it for anything.

The Rust packages are compiled into the reader of HEIC photos (` + "`github.com/gen2brain/heic`" + `, itself MIT). It does not say
which licences they have. The licence of ` + "`heic`" + ` is from its makers, <https://github.com/imazen/heic>: the AGPL, version 3
only, or a commercial licence that they sell. The others were not looked up.

Using the app yourself is fine under the AGPL. Before you give the app to others, or offer it to others over a network, do
one of these:

- replace the reader of HEIC photos,
- buy its commercial licence,
- put the whole app under the AGPL.

Without that reader only photos sent as HEIC could not be read.

`)
	table(&out, "In the server", server)
	table(&out, "In the pages, with the font", client)
	return append(bytes.TrimRight(out.Bytes(), "\n"), '\n')
}

func table(out *bytes.Buffer, title string, parts []part) {
	fmt.Fprintf(out, "## %s\n\n| Package | Version | Licence |\n| --- | --- | --- |\n", title)
	for _, p := range parts {
		fmt.Fprintf(out, "| %s | %s | %s |\n", p.Name, p.Version, p.Licence)
	}
	out.WriteString("\n")
}

func sorted(found map[string]part) []part {
	parts := make([]part, 0, len(found))
	for _, p := range found {
		parts = append(parts, p)
	}
	slices.SortFunc(parts, func(a, b part) int { return strings.Compare(a.Name, b.Name) })
	return parts
}

func readJSON(name string, into any) error {
	text, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(text, into)
}

func output(env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stderr = os.Stderr
	text, err := cmd.Output()
	return string(text), err
}
