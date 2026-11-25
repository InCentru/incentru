// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"errors"
	"io"
	"time"

	"google.golang.org/grpc"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const (
	// updateTimeout bounds downloading and checking a release.
	updateTimeout = 30 * time.Minute
	// updateDrain is how long running tasks may take before the agent restarts into an update.
	updateDrain = 15 * time.Minute
)

var fetchReleaseDesc = &grpc.StreamDesc{StreamName: "FetchRelease", ServerStreams: true}

// onUpdateOffer runs the updater on an offer and acts on its outcome: a lock refusal is
// recorded, a report sent, and a staged release restarts the agent once its tasks finish.
func (a *Agent) onUpdateOffer(o *agentv2.UpdateOffer) {
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	out := a.cfg.Updater.Offer(ctx, o, a.fetchRelease)
	if out.Refused != nil {
		a.cfg.Recorder.Record(*out.Refused)
	}
	if r := out.Report; r != nil {
		sent := a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_UpdateReport{UpdateReport: r}})
		if sent && r.GetOutcome() == agentv2.UpdateReport_OUTCOME_DOWNLOADED {
			a.cfg.Updater.Sent(r)
		}
	}
	if out.Restart {
		a.restartWhenIdle(updateDrain)
	}
}

// sendUpdateReport sends, after a Welcome, the update outcome the control plane has not had.
func (a *Agent) sendUpdateReport() {
	u := a.cfg.Updater
	if u == nil {
		return
	}
	if r := u.Welcomed(); r != nil {
		if a.send(&agentv2.AgentMessage{Kind: &agentv2.AgentMessage_UpdateReport{UpdateReport: r}}) {
			u.Sent(r)
		}
	}
}

// restartWhenIdle stops taking tasks, waits up to limit for running ones and asks for a restart.
func (a *Agent) restartWhenIdle(limit time.Duration) {
	a.mu.Lock()
	a.draining = true
	a.mu.Unlock()
	a.sendStatus()
	a.waitTasks(limit)
	if a.cfg.Restart != nil {
		a.log.Info("restarting into the update")
		a.cfg.Restart()
	}
}

// fetchRelease opens FetchRelease on the current session's connection.
func (a *Agent) fetchRelease(ctx context.Context, req *agentv2.FetchReleaseRequest) (io.ReadCloser, error) {
	a.mu.Lock()
	conn := a.conn
	a.mu.Unlock()
	if conn == nil {
		return nil, errors.New("the agent is not connected")
	}
	ctx, cancel := context.WithCancel(ctx)
	s, err := conn.NewStream(ctx, fetchReleaseDesc, "/incentru.agent.v2.AgentService/FetchRelease")
	if err == nil {
		err = s.SendMsg(req)
	}
	if err == nil {
		err = s.CloseSend()
	}
	if err != nil {
		cancel()
		return nil, err
	}
	return &chunkReader{s: s, cancel: cancel}, nil
}

// chunkReader reads the ReleaseChunks of a FetchRelease stream as one body.
type chunkReader struct {
	s      grpc.ClientStream
	cancel context.CancelFunc
	buf    []byte
}

func (r *chunkReader) Read(p []byte) (int, error) {
	for len(r.buf) == 0 {
		var c agentv2.ReleaseChunk
		if err := r.s.RecvMsg(&c); err != nil {
			return 0, err // io.EOF once the stream ends cleanly
		}
		r.buf = c.GetData()
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

func (r *chunkReader) Close() error {
	r.cancel()
	return nil
}
