// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/secrets"
)

// maxKeyLine bounds the local model's API key read from standard input.
const maxKeyLine = 4096

// sampleText is the invented free text a local model is tried with.
const sampleText = "Hello, this is Ada Example from Example Org. I can't get my 2FA code since Monday and I " +
	"never set an alternative email. My colleague Dan Sample said to call me on 0722 123 456."

// sampleRecord is the record the sample text is tried in.
func sampleRecord() map[string]any {
	return map[string]any{"requester": map[string]any{"name": "Ada Example", "email": "ada@example.org"},
		"subject": "2FA", "note": sampleText}
}

// summarizers keeps one client per model setting, so the summaries it wrote are kept for the
// whole process.
var summarizers sync.Map // localmodel.Config → *localmodel.Client

// localModelClient returns the client for m, opening its API key under env.
func localModelClient(m *local.LocalModel, env *secrets.Envelope) (*localmodel.Client, error) {
	key, err := m.Key(env)
	if err != nil {
		return nil, err
	}
	cfg := localmodel.Config{URL: m.URL, Model: m.Model, Key: key, Timeout: time.Duration(m.TimeoutS) * time.Second}
	if c, ok := summarizers.Load(cfg); ok {
		return c.(*localmodel.Client), nil
	}
	c, err := localmodel.New(cfg)
	if err != nil {
		return nil, err
	}
	actual, _ := summarizers.LoadOrStore(cfg, c)
	return actual.(*localmodel.Client), nil
}

// localSummarizer is the local model the settings name, or nil when none is set.
func localSummarizer(data local.Data, env *secrets.Envelope) (masking.Summarizer, error) {
	m := data.Settings.LocalModel
	if m == nil {
		return nil, nil
	}
	c, err := localModelClient(m, env)
	if err != nil {
		return nil, fmt.Errorf("the local model: %w", err)
	}
	return c, nil
}

// fieldModel is the local model s is, to read what fields hold from their names and
// descriptions, or nil when there is none.
func fieldModel(s masking.Summarizer) agent.FieldModel {
	if c, ok := s.(*localmodel.Client); ok && c != nil {
		return c
	}
	return nil
}

// previewSummaryTime bounds the summary the Client's preview waits for.
const previewSummaryTime = 30 * time.Second

// storeSummarizer is localSummarizer for the settings in store, opening the local key only when
// the model has an API key.
func storeSummarizer(store *local.Store, data local.Data) (masking.Summarizer, error) {
	var env *secrets.Envelope
	if m := data.Settings.LocalModel; m != nil && m.KeyRef != "" {
		var err error
		if env, err = store.Key(); err != nil {
			return nil, err
		}
	}
	return localSummarizer(data, env)
}

// trySummary masks the sample record with c as the summary rule would send it to the AI. It
// fails when the model does not answer, or its answer leaves nothing to send once cleaned.
func trySummary(c *localmodel.Client) (any, time.Duration, error) {
	s := masking.Default("")
	s.Text = map[string]bool{"note": true}
	s.Exceptions = []masking.Exception{{Field: "note", Rule: masking.Summary}}
	failed := &firstError{s: c}
	s.Summarizer = failed
	started := time.Now()
	out := masking.Mask(sampleRecord(), masking.NewTable(), s, "", "", 0)
	took := time.Since(started)
	if failed.err != nil {
		return nil, took, failed.err
	}
	if _, ok := out.(map[string]any)["note"].(map[string]any)["summary"]; !ok {
		return out, took, errors.New("the model's answer left nothing to send once cleaned")
	}
	return out, took, nil
}

// firstError keeps the first error of a summarizer, which masking otherwise drops.
type firstError struct {
	s   masking.Summarizer
	err error
}

func (f *firstError) Summarize(text string) (masking.Draft, error) {
	d, err := f.s.Summarize(text)
	if err != nil && f.err == nil {
		f.err = err
	}
	return d, err
}

// saveLocalModel tries the model and stores it. key "" keeps the stored key when the address is
// the one it was set for; keepKey false drops it.
func saveLocalModel(store *local.Store, url, model, key string, timeoutS int, keepKey bool) (any, time.Duration, error) {
	url, model, key = strings.TrimSpace(url), strings.TrimSpace(model), strings.TrimSpace(key)
	if timeoutS < 0 || timeoutS > 600 {
		return nil, 0, errors.New("the timeout is between 1 and 600 seconds")
	}
	data, err := store.Load()
	if err != nil {
		return nil, 0, err
	}
	m := &local.LocalModel{URL: url, Model: model, TimeoutS: timeoutS}
	if old := data.Settings.LocalModel; key == "" && keepKey && old != nil && old.URL == url {
		m.KeyRef = old.KeyRef
	}
	var env *secrets.Envelope
	if key != "" || m.KeyRef != "" {
		if env, err = store.Key(); err != nil {
			return nil, 0, err
		}
	}
	if key != "" {
		if strings.ContainsAny(key, " \t\r\n") {
			return nil, 0, errors.New("that is not an API key")
		}
		if err := local.SetLocalModelKey(env, m, key); err != nil {
			return nil, 0, err
		}
	}
	c, err := localModelClient(m, env)
	if err != nil {
		return nil, 0, err
	}
	out, took, err := trySummary(c)
	if err != nil {
		return out, took, fmt.Errorf("the model was not saved: %w", err)
	}
	// The try can take minutes: save onto the settings as they are now, not as they were before it.
	if data, err = store.Load(); err != nil {
		return out, took, err
	}
	data.Settings.LocalModel = m
	return out, took, store.Save(data)
}

func localModelView(m *local.LocalModel) client.LocalModelView {
	if m == nil {
		return client.LocalModelView{}
	}
	return client.LocalModelView{Set: true, URL: m.URL, Model: m.Model, HasKey: m.KeyRef != "", TimeoutS: m.TimeoutS}
}

// LocalModel is the local model setting, for the Client.
func (o *nodeOps) LocalModel(ctx context.Context) (client.LocalModelView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.LocalModelView{}, err
	}
	return localModelView(data.Settings.LocalModel), nil
}

// SetLocalModel tries and saves the local model, or forgets it, for the Client. A model that
// cannot be used is a problem the person can fix, with its reason.
func (o *nodeOps) SetLocalModel(ctx context.Context, edit client.LocalModelEdit) (client.LocalModelView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.LocalModelView{}, err
	}
	if edit.Off {
		data.Settings.LocalModel = nil
		return client.LocalModelView{}, store.Save(data)
	}
	if strings.TrimSpace(edit.URL) == "" || strings.TrimSpace(edit.Model) == "" {
		return client.LocalModelView{}, client.Problemf(http.StatusBadRequest, "Give the server's address and the model's name.")
	}
	out, took, err := saveLocalModel(store, edit.URL, edit.Model, edit.Key, edit.TimeoutS, true)
	if err != nil {
		return client.LocalModelView{}, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	if data, err = store.Load(); err != nil {
		return client.LocalModelView{}, err
	}
	v := localModelView(data.Settings.LocalModel)
	v.Sample, v.TookMS = sampleText, took.Milliseconds()
	if m, ok := out.(map[string]any); ok {
		v.Tried = m["note"]
	}
	return v, nil
}

// localModelLine describes the local model setting.
func localModelLine(m *local.LocalModel) string {
	if m == nil {
		return "none"
	}
	line := m.Model + " at " + m.URL
	if m.KeyRef != "" {
		line += " (API key set)"
	}
	return line
}

func settingsLocalModel(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings local-model", stderr)
	url := l.flags.String("url", "", "the OpenAI-compatible API's base URL, such as http://127.0.0.1:11434/v1")
	model := l.flags.String("model", "", "the model's name on that server")
	fromStdin := l.flags.Bool("key-stdin", false, "read the server's API key from standard input")
	timeout := l.flags.Int("timeout", 0, "seconds one summary or field classification may take (default 60)")
	off := l.flags.Bool("off", false, "forget the local model: free text set to summary is sent as its placeholder")
	test := l.flags.Bool("test", false, "summarise an invented sample and print what the AI would get")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "settings local-model takes options only, not %q", positional[0])
	}
	store, data, _, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	given := map[string]bool{}
	l.flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	printTry := func(out any, took time.Duration) {
		if out != nil {
			raw, _ := json.MarshalIndent(out, "", "  ")
			fmt.Fprintf(stdout, "sample text:    %s\nthe AI gets:\n%s\n", sampleText, raw)
		}
		fmt.Fprintf(stdout, "took:           %s\n", took.Round(100*time.Millisecond))
	}
	switch {
	case *off:
		if given["url"] || given["model"] || given["timeout"] || *fromStdin || *test {
			return complain(stderr, 2, "--off takes no other option")
		}
		data.Settings.LocalModel = nil
		if err := store.Save(data); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	case given["url"] || given["model"] || *fromStdin || given["timeout"]:
		old := data.Settings.LocalModel
		u, m, t := *url, *model, *timeout
		if old != nil {
			if !given["url"] {
				u = old.URL
			}
			if !given["model"] {
				m = old.Model
			}
			if !given["timeout"] {
				t = old.TimeoutS
			}
		}
		if u == "" || m == "" {
			return complain(stderr, 2, "give both --url and --model")
		}
		key := ""
		if *fromStdin {
			line, err := readSecretLine(stderr, "API key (input is hidden): ", "API key", maxKeyLine)
			if err != nil {
				secrets.Wipe(line)
				return complain(stderr, 1, "%v", err)
			}
			if len(line) >= maxKeyLine {
				secrets.Wipe(line)
				return complain(stderr, 1, "that is not an API key: it is too long")
			}
			key = strings.TrimSpace(string(line))
			secrets.Wipe(line)
		}
		out, took, err := saveLocalModel(store, u, m, key, t, true)
		printTry(out, took)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if data, err = store.Load(); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	case *test:
		if data.Settings.LocalModel == nil {
			return complain(stderr, 1, "no local model is set: give --url and --model")
		}
		var env *secrets.Envelope
		if data.Settings.LocalModel.KeyRef != "" {
			if env, err = store.Key(); err != nil {
				return complain(stderr, 1, "%v", err)
			}
		}
		c, err := localModelClient(data.Settings.LocalModel, env)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		out, took, err := trySummary(c)
		printTry(out, took)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	fmt.Fprintf(stdout, "local model:    %s\n", localModelLine(data.Settings.LocalModel))
	return 0
}
