// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

// standIns makes a directory in which ldapsearch and ldapmodify are this program, which answers for
// them (see standIn), so that the benchmark does not need OpenLDAP's tools.
func standIns(dir string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		return "", err
	}
	for _, name := range []string{"ldapsearch", "ldapmodify"} {
		if err := os.Symlink(self, filepath.Join(bin, name)); err != nil {
			return "", err
		}
	}
	return bin, nil
}

// standIn runs this program as ldapsearch or ldapmodify when it was started under one of those
// names. It knows the options the benchmark's commands use and prints what the real tools print.
func standIn() {
	name := filepath.Base(os.Args[0])
	if name != "ldapsearch" && name != "ldapmodify" {
		return
	}
	if err := ldapTool(name, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func ldapTool(name string, args []string, in io.Reader, out io.Writer) error {
	opt, rest := map[string]string{}, []string{}
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "-x", "-LLL":
		case "-H", "-D", "-w", "-b":
			if i++; i == len(args) {
				return fmt.Errorf("%s needs a value", a)
			}
			opt[a] = args[i]
		default:
			rest = append(rest, a)
		}
	}
	conn, err := ldap.DialURL(opt["-H"])
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.Bind(opt["-D"], opt["-w"]); err != nil {
		return err
	}
	if name == "ldapmodify" {
		return ldapModify(conn, in, out)
	}
	if len(rest) == 0 {
		return errors.New("give a filter")
	}
	found, err := conn.Search(ldap.NewSearchRequest(opt["-b"], ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		0, 0, false, rest[0], rest[1:], nil))
	if err != nil {
		return err
	}
	for _, e := range found.Entries {
		fmt.Fprintf(out, "dn: %s\n", e.DN)
		for _, a := range e.Attributes {
			for _, v := range a.Values {
				fmt.Fprintf(out, "%s: %s\n", a.Name, v)
			}
		}
		fmt.Fprintln(out)
	}
	return nil
}

// ldapModify makes the changes in an LDIF text: records of changetype modify, a blank line between
// them.
func ldapModify(conn *ldap.Conn, in io.Reader, out io.Writer) error {
	text, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	for _, record := range strings.Split(strings.TrimSpace(string(text)), "\n\n") {
		var req *ldap.ModifyRequest
		op, attr, values := "", "", []string{}
		flush := func() {
			switch op {
			case "add":
				req.Add(attr, values)
			case "replace":
				req.Replace(attr, values)
			case "delete":
				req.Delete(attr, values)
			}
			op, values = "", []string{}
		}
		for _, line := range strings.Split(record, "\n") {
			if line == "-" {
				flush()
				continue
			}
			key, value, ok := strings.Cut(line, ": ")
			switch {
			case !ok:
				return fmt.Errorf("not LDIF: %q", line)
			case key == "dn":
				req = ldap.NewModifyRequest(value, nil)
			case req == nil:
				return errors.New("a record starts with its dn")
			case key == "changetype":
			case op == "":
				op, attr = key, value
			default:
				values = append(values, value)
			}
		}
		if req == nil {
			return errors.New("a record starts with its dn")
		}
		flush()
		fmt.Fprintf(out, "modifying entry \"%s\"\n\n", req.DN)
		if err := conn.Modify(req); err != nil {
			return err
		}
	}
	return nil
}
