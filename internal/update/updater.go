// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// retryAfter is how long the updater waits before it tries a version that failed again.
const retryAfter = 10 * time.Minute

// Fetch opens the download of one release file.
type Fetch func(ctx context.Context, req *agentv2.FetchReleaseRequest) (io.ReadCloser, error)

// Updater handles the control plane's UpdateOffers in a running agent.
type Updater struct {
	Store *Store
	// Keys are the release keys trusted; nil is TrustedKeys.
	Keys map[string]ed25519.PublicKey
	// Version is the running build's.
	Version string
	Locks   locks.Locks
	GOOS    string
	GOARCH  string
	// RunVersion runs a downloaded build's `version` command; nil runs it.
	RunVersion func(ctx context.Context, path string) (string, error)
	Log        *slog.Logger
	Now        func() time.Time

	mu      sync.Mutex
	busy    bool
	staged  bool
	refused map[string]bool      // versions refused for a lock, reported once each
	tried   map[string]time.Time // versions that failed, and when
}

// Outcome is what an offer led to.
type Outcome struct {
	// Report is sent to the control plane; nil sends nothing.
	Report *agentv2.UpdateReport
	// Refused is a lock refusal to record; nil when no lock refused the offer.
	Refused *locks.Refusal
	// Restart is set once the release is staged: the agent restarts into it when its tasks finish.
	Restart bool
}

func (u *Updater) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

func (u *Updater) platform() (string, string) {
	if u.GOOS != "" {
		return u.GOOS, u.GOARCH
	}
	return runtime.GOOS, runtime.GOARCH
}

func (u *Updater) log() *slog.Logger {
	if u.Log != nil {
		return u.Log
	}
	return slog.Default()
}

// Offer handles one UpdateOffer. It ignores an offer that arrives while it handles another one,
// once a release is staged, and for a version that is not newer or that it marked bad.
func (u *Updater) Offer(ctx context.Context, o *agentv2.UpdateOffer, fetch Fetch) Outcome {
	v := strings.TrimPrefix(o.GetVersion(), "v")
	u.mu.Lock()
	if u.busy || u.staged || !Newer(v, u.Version) || u.now().Sub(u.tried[v]) < retryAfter {
		u.mu.Unlock()
		return Outcome{}
	}
	if lock := u.lockFor(v); lock != "" {
		first := !u.refused[v]
		if u.refused == nil {
			u.refused = map[string]bool{}
		}
		u.refused[v] = true
		u.mu.Unlock()
		if !first {
			return Outcome{}
		}
		return Outcome{Refused: &locks.Refusal{Lock: lock, What: "update to " + v}}
	}
	u.busy = true
	u.mu.Unlock()
	if st, err := u.Store.Load(); err == nil && slices.Contains(st.Bad, v) {
		u.done(v, false)
		return Outcome{}
	}

	u.log().Info("an update is offered", "from", u.Version, "to", v)
	ctx, job := doing.Start(ctx, filepath.Dir(u.Store.Dir), doing.Work{Kind: doing.Update, Automatic: true})
	defer job.End()
	err := u.fetch(ctx, v, o, fetch)
	u.done(v, err == nil)
	if err != nil {
		u.log().Warn("the update failed", "to", v, "problem", err)
		return Outcome{Report: &agentv2.UpdateReport{FromVersion: u.Version, ToVersion: v,
			Outcome: agentv2.UpdateReport_OUTCOME_FAILED, Message: err.Error(), AtUnixMs: uint64(u.now().UnixMilli())}}
	}
	u.log().Info("the update is staged; restarting into it once running tasks finish", "to", v)
	return Outcome{Restart: true, Report: &agentv2.UpdateReport{FromVersion: u.Version, ToVersion: v,
		Outcome: agentv2.UpdateReport_OUTCOME_DOWNLOADED, AtUnixMs: uint64(u.now().UnixMilli())}}
}

func (u *Updater) lockFor(v string) string {
	switch {
	case u.Locks.ApproveUpdates:
		return locks.ApproveUpdates
	case u.Locks.PinnedVersion != "" && u.Locks.PinnedVersion != v:
		return locks.PinnedVersion
	}
	return ""
}

func (u *Updater) done(v string, staged bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.busy = false
	if staged {
		u.staged = true
		return
	}
	if u.tried == nil {
		u.tried = map[string]time.Time{}
	}
	u.tried[v] = u.now()
}

func (u *Updater) fetch(ctx context.Context, v string, o *agentv2.UpdateOffer, fetch Fetch) error {
	keys := u.Keys
	if keys == nil {
		keys = TrustedKeys
	}
	m, err := Verify(o.GetManifest(), o.GetSignature(), keys)
	if err != nil {
		return err
	}
	if m.Version != v {
		return fmt.Errorf("the offer names version %s but its manifest names %s", v, m.Version)
	}
	goos, goarch := u.platform()
	e, ok := m.Entry(goos, goarch)
	if !ok {
		return fmt.Errorf("the release has no build for %s/%s", goos, goarch)
	}
	if fetch == nil {
		return errors.New("there is no connection to download the release on")
	}

	f, err := u.Store.TempFile()
	if err != nil {
		return fmt.Errorf("the release cannot be saved in the state directory: %v", err)
	}
	tmp := f.Name()
	defer os.Remove(tmp) // a no-op once staged
	err = u.download(ctx, f, &agentv2.FetchReleaseRequest{Version: v, Os: goos, Arch: goarch}, e, fetch)
	if cerr := f.Close(); err == nil && cerr != nil {
		err = cerr
	}
	if err != nil {
		return err
	}

	run := u.RunVersion
	if run == nil {
		run = runVersion
	}
	testCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := run(testCtx, tmp)
	want := fmt.Sprintf("incentru %s %s/%s", v, goos, goarch)
	if err != nil {
		if errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "permission denied") {
			return errors.New("the state directory does not allow running programs")
		}
		return fmt.Errorf("the downloaded build does not run: %v", err)
	}
	if strings.TrimSpace(out) != want {
		return fmt.Errorf("the downloaded build says %q, not %q", strings.TrimSpace(out), want)
	}
	if err := u.Store.Stage(tmp, v, u.Version, o.GetManifest(), o.GetSignature(), u.now()); err != nil {
		return fmt.Errorf("the release cannot be staged: %v", err)
	}
	return nil
}

func (u *Updater) download(ctx context.Context, f *os.File, req *agentv2.FetchReleaseRequest, e File, fetch Fetch) error {
	body, err := fetch(ctx, req)
	if err != nil {
		return fmt.Errorf("the release cannot be downloaded: %v", err)
	}
	defer body.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(body, e.Size+1))
	if err != nil {
		return fmt.Errorf("the release cannot be downloaded: %v", err)
	}
	if n != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
		return errors.New("the downloaded build does not match the signed manifest")
	}
	if err := f.Chmod(0o755); err != nil {
		return err
	}
	return f.Sync()
}

func runVersion(ctx context.Context, path string) (string, error) {
	out, err := exec.CommandContext(ctx, path, "version").Output()
	return string(out), err
}

// Welcomed is called on every Welcome. It confirms the running build when it is the staged one,
// prunes old releases and returns the report the control plane has not had yet, or nil. Call
// Sent once it is sent.
func (u *Updater) Welcomed() *agentv2.UpdateReport {
	u.Confirm()
	u.mu.Lock()
	busy := u.busy
	u.mu.Unlock()
	if !busy {
		_ = u.Store.Prune()
	}
	st, err := u.Store.Load()
	if err != nil || st.Report == nil {
		return nil
	}
	r := *st.Report
	if r.Outcome == agentv2.UpdateReport_OUTCOME_DOWNLOADED && r.To == u.Version {
		r.Outcome, r.Message, r.AtUnixMs, r.Sent = agentv2.UpdateReport_OUTCOME_APPLIED, "", uint64(u.now().UnixMilli()), false
	}
	if r.Sent {
		return nil
	}
	return r.Proto()
}

// Sent records that the report Welcomed returned reached the control plane.
func (u *Updater) Sent(r *agentv2.UpdateReport) {
	_, _ = u.Store.Update(func(st *State) bool {
		if st.Report == nil || st.Report.To != r.GetToVersion() {
			return false
		}
		st.Report.Outcome, st.Report.Message, st.Report.AtUnixMs = r.GetOutcome(), r.GetMessage(), r.GetAtUnixMs()
		st.Report.Sent = true
		return true
	})
}

// Confirm marks the running build good when it is the staged one, so it is no longer rolled back.
func (u *Updater) Confirm() {
	_, err := u.Store.Update(func(st *State) bool {
		if st.Current != u.Version || st.Confirmed {
			return false
		}
		st.Confirmed, st.Attempts = true, 0
		return true
	})
	if err != nil {
		u.log().Warn("the update state cannot be saved", "problem", err)
	}
}
