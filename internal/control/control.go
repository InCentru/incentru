// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package control is the running node's local control socket: a Unix socket in the node's state
// directory that `incentru recover` and `incentru trust` (and later the Client) use to
// reach `incentru up`. Only the node's user reaches it (the state directory is 0700, the
// socket 0600). It takes one request at a time, a few kilobytes at most. Its operations are
// recover (restore the org key from a recovery kit), trust (pin the administrators' keys) and
// admit (admit the node to the org key with a setup key an administrator made for it). An admit
// waits for the control plane's answer, so it can hold the socket for up to half a minute.
package control

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/secrets"
)

// SocketFile is the control socket's name in the node's state directory.
const SocketFile = "control.sock"

const (
	maxRequest = 4608 // a setup key is up to 4096 characters
	deadline   = 10 * time.Second
	// admitDeadline covers the node's wait for the control plane's answer to an admission.
	admitDeadline = 40 * time.Second
	opRecover     = "recover"
	opTrust       = "trust"
	opAdmit       = "admit"
)

// Node is what the socket asks of the running node (agent.Agent).
type Node interface {
	// RestoreOrgKey restores the org key from a recovery kit and returns its key id.
	RestoreOrgKey(kit []byte) (keyID string, err error)
	// Trust pins the node to an administrators' fingerprint and returns the head's code.
	Trust(fingerprint string) (code string, err error)
	// Admit admits the node to the org key with a setup key an administrator made for it.
	Admit(setupKey []byte) error
}

// Serve listens on path until ctx is done. When it cannot (another node answers there, or the path
// is too long for a Unix socket), it logs why and returns: the node runs on without it.
func Serve(ctx context.Context, path string, r Node, log *slog.Logger) {
	if _, err := os.Lstat(path); err == nil {
		if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
			_ = c.Close()
			log.Warn("no control socket: another node answers on it", "path", path)
			return
		}
		_ = os.Remove(path)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		log.Warn("no control socket: `incentru recover` and `trust` cannot reach this node", "path", path, "error", err)
		return
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		log.Warn("no control socket", "path", path, "error", err)
		return
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	defer os.Remove(path)
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("control socket closed", "error", err)
			}
			return
		}
		handle(c, r)
	}
}

// handle answers one request: "recover\n<kit>\n" → "ok <key id>\n", or
// "trust\n<fingerprint>\n" → "ok <code>\n", or "admit\n<setup key>\n" → "ok \n"; "error <message>\n" when it fails. It reads up to
// the second newline rather than to EOF, so the client need not half-close.
func handle(c net.Conn, r Node) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(deadline))
	buf := make([]byte, maxRequest)
	defer secrets.Wipe(buf)
	n := 0
	for bytes.Count(buf[:n], []byte("\n")) < 2 {
		if n == maxRequest {
			answer(c, "", errors.New("the request is too long"))
			return
		}
		m, err := c.Read(buf[n:])
		n += m
		if err != nil {
			break
		}
	}
	op, rest, _ := bytes.Cut(buf[:n], []byte("\n"))
	arg, _, complete := bytes.Cut(rest, []byte("\n"))
	if !complete {
		answer(c, "", errors.New("unknown request"))
		return
	}
	arg = bytes.TrimRight(arg, "\r")
	switch string(op) {
	case opRecover:
		keyID, err := r.RestoreOrgKey(arg)
		answer(c, keyID, err)
	case opTrust:
		code, err := r.Trust(string(arg))
		answer(c, code, err)
	case opAdmit:
		_ = c.SetDeadline(time.Now().Add(admitDeadline))
		answer(c, "", r.Admit(arg))
	default:
		answer(c, "", errors.New("unknown request"))
	}
}

func answer(c net.Conn, result string, err error) {
	line := "ok " + result
	if err != nil {
		line = "error " + strings.ReplaceAll(err.Error(), "\n", " ")
	}
	_, _ = c.Write([]byte(line + "\n"))
}

// Recover asks the node listening on path to restore the org key from kit, and returns the key id.
// The caller wipes kit.
func Recover(path string, kit []byte) (string, error) {
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return "", errors.New("the node is not running here (start it with `incentru up`)")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(deadline + 5*time.Second))
	if bytes.ContainsAny(kit, "\n") {
		return "", errors.New("a recovery kit is one line")
	}
	req := make([]byte, 0, len(opRecover)+len(kit)+2)
	req = append(append(append(append(req, opRecover...), '\n'), kit...), '\n')
	defer secrets.Wipe(req)
	if len(req) >= maxRequest {
		return "", errors.New("that is too long for a recovery kit")
	}
	return exchange(c, req)
}

// Admit asks the node listening on path to admit itself to the org key with setupKey. The caller
// wipes setupKey.
func Admit(path string, setupKey []byte) error {
	if bytes.ContainsAny(setupKey, "\r\n") {
		return errors.New("a setup key is one line")
	}
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return errors.New("the node is not running here (start it with `incentru up`)")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(admitDeadline + 5*time.Second))
	req := make([]byte, 0, len(opAdmit)+len(setupKey)+2)
	req = append(append(append(append(req, opAdmit...), '\n'), setupKey...), '\n')
	defer secrets.Wipe(req)
	if len(req) >= maxRequest {
		return errors.New("that is too long for a setup key")
	}
	_, err = exchange(c, req)
	return err
}

// Trust asks the node listening on path to pin the administrators' keys at fingerprint, and
// returns the administrators' code of its verified head.
func Trust(path, fingerprint string) (string, error) {
	if strings.ContainsAny(fingerprint, "\r\n") || len(fingerprint) > 64 {
		return "", errors.New("that is not an administrators' fingerprint")
	}
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return "", errors.New("the node is not running here (start it with `incentru up`)")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(deadline + 5*time.Second))
	return exchange(c, []byte(opTrust+"\n"+fingerprint+"\n"))
}

// exchange sends one request and reads the node's answer.
func exchange(c net.Conn, req []byte) (string, error) {
	if _, err := c.Write(req); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return "", errors.New("the node did not answer")
	}
	line = strings.TrimRight(line, "\n")
	if keyID, ok := strings.CutPrefix(line, "ok "); ok {
		return keyID, nil
	}
	if msg, ok := strings.CutPrefix(line, "error "); ok {
		return "", errors.New(msg)
	}
	return "", errors.New("the node gave an answer this version does not understand")
}
