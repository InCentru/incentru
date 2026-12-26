// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package control is the running node's local control socket: a Unix socket in the node's state
// directory that `incentru recover` and `incentru trust` (and later the Client) use to
// reach `incentru up`. Only the node's user reaches it (the state directory is 0700, the
// socket 0600). It takes one request at a time. Its operations are recover (restore the org key
// from a recovery kit), trust (pin the administrators' keys) and admit (admit the node to the org
// key with a setup key an administrator made for it), a few kilobytes at most, and open (decrypt
// run data sealed under the org key, for `incentru mcp`) and seal (encrypt values under the org key
// as run data, for `incentru mcp` to send a change to InCentru Cloud for an approver), each at most
// 8 MiB and 512 values. An admit waits for the control plane's answer, so it can hold the socket for
// up to half a minute.
//
// Open makes the node a decryption service for run data to any process of the node's user; that
// user can already act as the node, so no new party gains anything. Open takes run data only:
// chat and view data, sealed under other contexts, stay closed. Seal gives the node's user nothing
// new either: it encrypts values that user already holds. Values are never logged.
package control

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"os"
	"sort"
	"strings"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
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
	opOpen        = "open"
	opSeal        = "seal"

	maxOpen      = 8 << 20
	maxOpenBlobs = 512
	openDeadline = 30 * time.Second
)

// ErrNotRunning is returned when no node answers on the socket.
var ErrNotRunning = errors.New("the node is not running here (start it with `incentru up`)")

// ErrNoOrgKey is returned by Seal when the node holds no organisation key.
var ErrNoOrgKey = errors.New("this node holds no organisation key")

// Node is what the socket asks of the running node (agent.Agent).
type Node interface {
	// RestoreOrgKey restores the org key from a recovery kit and returns its key id.
	RestoreOrgKey(kit []byte) (keyID string, err error)
	// Trust pins the node to an administrators' fingerprint and returns the head's code.
	Trust(fingerprint string) (code string, err error)
	// Admit admits the node to the org key with a setup key an administrator made for it.
	Admit(setupKey []byte) error
	// OpenRunData opens run data sealed under the org key, by marker id. A value that does not
	// open is left out.
	OpenRunData(blobs map[string]*agentv2.SealedData) (map[string][]byte, error)
	// SealRunData seals values under the org key as run data, by marker id. It returns an error
	// with ErrNoOrgKey's text when the node holds no org key.
	SealRunData(values map[string][]byte) (map[string]*agentv2.SealedData, error)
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
	ln, err := listen(ctx, path)
	if err != nil {
		log.Warn("no control socket: `incentru recover` and `trust` cannot reach this node", "path", path, "error", err)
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

// listen creates the socket at path, which only its owner can use.
func listen(ctx context.Context, path string) (net.Listener, error) {
	lc := net.ListenConfig{Control: ownerOnly}
	ln, err := lc.Listen(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}

// handle answers one request: "recover\n<kit>\n" → "ok <key id>\n", "trust\n<fingerprint>\n" →
// "ok <code>\n", "admit\n<setup key>\n" → "ok \n", or "open\n<base64 JSON>\n" and
// "seal\n<base64 JSON>\n" → "ok <base64 JSON>\n"; "error <message>\n" when it fails. It reads up to
// the second newline rather than to EOF, so the client need not half-close. Only open and seal read
// past maxRequest.
func handle(c net.Conn, r Node) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(deadline))
	buf := make([]byte, maxRequest)
	defer secrets.Wipe(buf)
	n := 0
	for bytes.Count(buf[:n], []byte("\n")) < 2 {
		if op, _, ok := bytes.Cut(buf[:n], []byte("\n")); ok && (string(op) == opOpen || string(op) == opSeal) {
			break
		}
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
	if string(op) == opOpen || string(op) == opSeal {
		_ = c.SetDeadline(time.Now().Add(openDeadline))
		raw, ok := readLong(c, rest)
		if !ok {
			answer(c, "", errors.New("unknown request"))
			return
		}
		defer secrets.Wipe(raw)
		if string(op) == opOpen {
			handleOpen(c, r, raw)
		} else {
			handleSeal(c, r, raw)
		}
		return
	}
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

// wireBlob is a sealed value on the socket.
type wireBlob struct {
	KeyID      string `json:"key_id"`
	Salt       []byte `json:"salt_b64"`
	Ciphertext []byte `json:"ciphertext_b64"`
}

// readLong reads the rest of an open or seal request (head is what came with the op line) and
// returns its decoded argument. The caller wipes it.
func readLong(c net.Conn, head []byte) ([]byte, bool) {
	line := make([]byte, 0, max(len(head), 4096))
	line = append(line, head...)
	chunk := make([]byte, 64<<10)
	for !bytes.Contains(line, []byte("\n")) {
		if len(line) > maxOpen {
			secrets.Wipe(line)
			return nil, false
		}
		m, err := c.Read(chunk)
		line = append(line, chunk[:m]...)
		if err != nil {
			break
		}
	}
	defer secrets.Wipe(line)
	arg, _, complete := bytes.Cut(line, []byte("\n"))
	if !complete || len(arg) > maxOpen {
		return nil, false
	}
	raw, err := base64.StdEncoding.DecodeString(string(bytes.TrimRight(arg, "\r")))
	if err != nil {
		return nil, false
	}
	return raw, true
}

// handleOpen opens the values of an open request and answers with them.
func handleOpen(c net.Conn, r Node, raw []byte) {
	var req struct {
		Blobs map[string]wireBlob `json:"blobs"`
	}
	if json.Unmarshal(raw, &req) != nil {
		answer(c, "", errors.New("unknown request"))
		return
	}
	if len(req.Blobs) > maxOpenBlobs {
		answer(c, "", errors.New("too many values"))
		return
	}
	blobs := make(map[string]*agentv2.SealedData, len(req.Blobs))
	for id, b := range req.Blobs {
		blobs[id] = &agentv2.SealedData{KeyId: b.KeyID, Salt: b.Salt, Ciphertext: b.Ciphertext}
	}
	values, err := r.OpenRunData(blobs)
	if err != nil {
		answer(c, "", err)
		return
	}
	out, err := json.Marshal(map[string]any{"values": values})
	for _, v := range values {
		secrets.Wipe(v)
	}
	if err != nil {
		answer(c, "", errors.New("the values could not be sent"))
		return
	}
	enc := base64.StdEncoding.EncodeToString(out)
	secrets.Wipe(out)
	answer(c, enc, nil)
}

// handleSeal seals the values of a seal request under the org key and answers with the blobs.
func handleSeal(c net.Conn, r Node, raw []byte) {
	var req struct {
		Values map[string][]byte `json:"values"`
	}
	if json.Unmarshal(raw, &req) != nil {
		answer(c, "", errors.New("unknown request"))
		return
	}
	defer func() {
		for _, v := range req.Values {
			secrets.Wipe(v)
		}
	}()
	if len(req.Values) > maxOpenBlobs {
		answer(c, "", errors.New("too many values"))
		return
	}
	blobs, err := r.SealRunData(req.Values)
	if err != nil {
		answer(c, "", err)
		return
	}
	wire := make(map[string]wireBlob, len(blobs))
	for id, d := range blobs {
		wire[id] = wireBlob{KeyID: d.GetKeyId(), Salt: d.GetSalt(), Ciphertext: d.GetCiphertext()}
	}
	out, err := json.Marshal(map[string]any{"blobs": wire})
	if err != nil {
		answer(c, "", errors.New("the values could not be sealed"))
		return
	}
	answer(c, base64.StdEncoding.EncodeToString(out), nil)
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
		return "", ErrNotRunning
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
		return ErrNotRunning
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
		return "", ErrNotRunning
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(deadline + 5*time.Second))
	return exchange(c, []byte(opTrust+"\n"+fingerprint+"\n"))
}

// errTooLarge is a request to open more than one exchange may carry.
var errTooLarge = errors.New("the values are too large to open")

// Open asks the node listening on path to open run data sealed under the org key, and returns
// the values that opened, by marker id. The caller wipes them. Many or large values are sent in
// several requests, each within what the node takes; a value too large on its own stays sealed.
func Open(path string, blobs map[string]*agentv2.SealedData) (map[string][]byte, error) {
	ids := make([]string, 0, len(blobs))
	for id := range blobs {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return openOnce(path, blobs)
	}
	sort.Strings(ids)
	out := map[string][]byte{}
	for len(ids) > 0 {
		n := min(len(ids), maxOpenBlobs)
		if err := openBatch(path, blobs, ids[:n], out); err != nil {
			for _, v := range out {
				secrets.Wipe(v)
			}
			return nil, err
		}
		ids = ids[n:]
	}
	return out, nil
}

// openBatch opens the blobs named by ids into out, halving the batch while it is too large.
func openBatch(path string, blobs map[string]*agentv2.SealedData, ids []string, out map[string][]byte) error {
	batch := make(map[string]*agentv2.SealedData, len(ids))
	for _, id := range ids {
		batch[id] = blobs[id]
	}
	values, err := openOnce(path, batch)
	if errors.Is(err, errTooLarge) {
		if len(ids) == 1 {
			return nil
		}
		half := len(ids) / 2
		if err := openBatch(path, blobs, ids[:half], out); err != nil {
			return err
		}
		return openBatch(path, blobs, ids[half:], out)
	}
	if err != nil {
		return err
	}
	for id, v := range values {
		out[id] = v
	}
	return nil
}

// openOnce sends one open request.
func openOnce(path string, blobs map[string]*agentv2.SealedData) (map[string][]byte, error) {
	if len(blobs) > maxOpenBlobs {
		return nil, errTooLarge
	}
	wire := make(map[string]wireBlob, len(blobs))
	for id, d := range blobs {
		wire[id] = wireBlob{KeyID: d.GetKeyId(), Salt: d.GetSalt(), Ciphertext: d.GetCiphertext()}
	}
	raw, err := json.Marshal(map[string]any{"blobs": wire})
	if err != nil {
		return nil, err
	}
	arg := base64.StdEncoding.EncodeToString(raw)
	if len(arg) > maxOpen {
		return nil, errTooLarge
	}
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, ErrNotRunning
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(openDeadline + 5*time.Second))
	answer, err := exchange(c, []byte(opOpen+"\n"+arg+"\n"))
	if err != nil {
		return nil, err
	}
	out, err := base64.StdEncoding.DecodeString(answer)
	if err != nil {
		return nil, errors.New("the node gave an answer this version does not understand")
	}
	defer secrets.Wipe(out)
	var resp struct {
		Values map[string][]byte `json:"values"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, errors.New("the node gave an answer this version does not understand")
	}
	return resp.Values, nil
}

// Seal asks the node listening on path to seal values under the org key as run data, and returns
// the blobs by marker id. The caller wipes values. It returns ErrNoOrgKey when the node holds no org
// key, and ErrNotRunning when no node answers.
func Seal(path string, values map[string][]byte) (map[string]*agentv2.SealedData, error) {
	if len(values) > maxOpenBlobs {
		return nil, errTooLarge
	}
	raw, err := json.Marshal(map[string]any{"values": values})
	if err != nil {
		return nil, err
	}
	defer secrets.Wipe(raw)
	arg := base64.StdEncoding.EncodeToString(raw)
	if len(arg) > maxOpen {
		return nil, errTooLarge
	}
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, ErrNotRunning
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(openDeadline + 5*time.Second))
	answer, err := exchange(c, []byte(opSeal+"\n"+arg+"\n"))
	if err != nil {
		if err.Error() == ErrNoOrgKey.Error() {
			return nil, ErrNoOrgKey
		}
		return nil, err
	}
	out, err := base64.StdEncoding.DecodeString(answer)
	if err != nil {
		return nil, errors.New("the node gave an answer this version does not understand")
	}
	var resp struct {
		Blobs map[string]wireBlob `json:"blobs"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, errors.New("the node gave an answer this version does not understand")
	}
	blobs := make(map[string]*agentv2.SealedData, len(resp.Blobs))
	for id, b := range resp.Blobs {
		blobs[id] = &agentv2.SealedData{KeyId: b.KeyID, Salt: b.Salt, Ciphertext: b.Ciphertext}
	}
	return blobs, nil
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
