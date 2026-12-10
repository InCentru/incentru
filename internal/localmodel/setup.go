// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package localmodel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// App is a program that runs models on this machine and serves them over HTTP.
type App struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Base is where the program listens, without a path, such as http://127.0.0.1:11434.
	Base string `json:"-"`
	// Download is the page the app is downloaded from.
	Download string `json:"download"`
}

// Apps are the programs looked for, at their usual addresses.
var Apps = []App{
	{ID: "ollama", Name: "Ollama", Base: "http://127.0.0.1:11434", Download: "https://ollama.com/download"},
	{ID: "lmstudio", Name: "LM Studio", Base: "http://127.0.0.1:1234", Download: "https://lmstudio.ai/download"},
}

// Found is what Detect learned about one App.
type Found struct {
	App
	Running bool `json:"running"`
	// Models are the names of the models it already has.
	Models []string `json:"models,omitempty"`
}

// Has reports whether the app already has the model named.
func (f Found) Has(model string) bool {
	for _, m := range f.Models {
		if m == model || (f.ID == "ollama" && m == model+":latest") {
			return true
		}
	}
	return false
}

// Choice is a model that writes summaries well enough, with its name in each App.
type Choice struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Ollama   string  `json:"-"`
	LMStudio string  `json:"-"`
	SizeGB   float64 `json:"size_gb"`
	// MinMemoryGB is the least memory the machine should have for this model to be suggested.
	MinMemoryGB float64 `json:"min_memory_gb"`
}

// Model is the choice's name in app.
func (c Choice) Model(app App) string {
	if app.ID == "lmstudio" {
		return c.LMStudio
	}
	return c.Ollama
}

// Choices are the models offered, smallest first.
var Choices = []Choice{
	{ID: "gemma3-1b", Name: "Gemma 3 1B", Ollama: "gemma3:1b", LMStudio: "google/gemma-3-1b", SizeGB: 0.8},
	{ID: "gemma3-4b", Name: "Gemma 3 4B", Ollama: "gemma3:4b", LMStudio: "google/gemma-3-4b", SizeGB: 3.3, MinMemoryGB: 12},
}

// ChoiceByID is the choice with that id.
func ChoiceByID(id string) (Choice, bool) {
	for _, c := range Choices {
		if c.ID == id {
			return c, true
		}
	}
	return Choice{}, false
}

// Recommend is the largest choice that suits a machine with memBytes of memory; 0, unknown, is
// the smallest.
func Recommend(memBytes uint64) Choice {
	best := Choices[0]
	gb := float64(memBytes) / (1 << 30)
	for _, c := range Choices {
		if memBytes > 0 && c.MinMemoryGB <= gb && c.MinMemoryGB >= best.MinMemoryGB {
			best = c
		}
	}
	return best
}

// ErrNotAnswering means the app did not answer: it is closed, or its server is off.
var ErrNotAnswering = errors.New("the app is not answering")

// ErrNoSpace means the disk is full.
var ErrNoSpace = errors.New("no space left on the disk")

func setupClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirects are not followed")
		},
	}
}

// getJSON reads a JSON answer from base+path into v.
func getJSON(ctx context.Context, c *http.Client, base, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNotAnswering, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", path, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(v)
}

// Detect looks for each app and the models it has.
func Detect(ctx context.Context, apps []App) []Found {
	c := setupClient(2 * time.Second)
	out := make([]Found, 0, len(apps))
	for _, app := range apps {
		f := Found{App: app}
		models, err := listModels(ctx, c, app)
		if err == nil {
			f.Running, f.Models = true, models
		}
		out = append(out, f)
	}
	return out
}

func listModels(ctx context.Context, c *http.Client, app App) ([]string, error) {
	var names []string
	if app.ID == "lmstudio" {
		var v1 struct {
			Models []struct {
				Type string `json:"type"`
				Key  string `json:"key"`
			} `json:"models"`
		}
		if err := getJSON(ctx, c, app.Base, "/api/v1/models", &v1); err == nil {
			for _, m := range v1.Models {
				if m.Type == "llm" {
					names = append(names, m.Key)
				}
			}
			return names, nil
		}
		var openai struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := getJSON(ctx, c, app.Base, "/v1/models", &openai); err != nil {
			return nil, err
		}
		for _, m := range openai.Data {
			names = append(names, m.ID)
		}
		return names, nil
	}
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := getJSON(ctx, c, app.Base, "/api/tags", &tags); err != nil {
		return nil, err
	}
	for _, m := range tags.Models {
		names = append(names, m.Name)
	}
	return names, nil
}

// Download has app fetch the choice, calling progress with the bytes done and the total as it
// goes, and returns the model's name in app.
func Download(ctx context.Context, app App, choice Choice, progress func(done, total int64)) (string, error) {
	if progress == nil {
		progress = func(int64, int64) {}
	}
	if app.ID == "lmstudio" {
		return downloadLMStudio(ctx, app, choice, progress)
	}
	return downloadOllama(ctx, app, choice, progress)
}

// problem turns an app's error text into an error, recognising a full disk.
func problem(text string) error {
	if strings.Contains(strings.ToLower(text), "no space left") {
		return ErrNoSpace
	}
	return errors.New(text)
}

func post(ctx context.Context, c *http.Client, url string, body any) (*http.Response, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %v", ErrNotAnswering, err)
	}
	return resp, nil
}

func downloadOllama(ctx context.Context, app App, choice Choice, progress func(done, total int64)) (string, error) {
	model := choice.Ollama
	resp, err := post(ctx, setupClient(0), app.Base+"/api/pull", map[string]any{"model": model, "name": model, "stream": true})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			return "", problem(e.Error)
		}
		return "", fmt.Errorf("the download was refused: %s", resp.Status)
	}
	type part struct{ total, done int64 }
	parts := map[string]*part{}
	var order []string
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(make([]byte, 64<<10), 1<<20)
	for lines.Scan() {
		var line struct {
			Status    string `json:"status"`
			Digest    string `json:"digest"`
			Total     int64  `json:"total"`
			Completed int64  `json:"completed"`
			Error     string `json:"error"`
		}
		if json.Unmarshal(lines.Bytes(), &line) != nil {
			continue
		}
		if line.Error != "" {
			return "", problem(line.Error)
		}
		if line.Status == "success" {
			return model, nil
		}
		if line.Digest == "" || line.Total == 0 {
			continue
		}
		p := parts[line.Digest]
		if p == nil {
			p = &part{}
			parts[line.Digest] = p
			order = append(order, line.Digest)
		}
		p.total, p.done = line.Total, line.Completed
		var done, total int64
		for _, d := range order {
			done += parts[d].done
			total += parts[d].total
		}
		progress(done, total)
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err := lines.Err(); err != nil {
		return "", fmt.Errorf("%w: %v", ErrNotAnswering, err)
	}
	return "", fmt.Errorf("%w: the download stopped before it finished", ErrNotAnswering)
}

func downloadLMStudio(ctx context.Context, app App, choice Choice, progress func(done, total int64)) (string, error) {
	c := setupClient(30 * time.Second)
	resp, err := post(ctx, c, app.Base+"/api/v1/models/download", map[string]any{"model": choice.LMStudio})
	if err != nil {
		return "", err
	}
	var job struct {
		JobID  string `json:"job_id"`
		Status string `json:"status"`
		Total  int64  `json:"total_size_bytes"`
		Done   int64  `json:"downloaded_bytes"`
		Error  any    `json:"error"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &job) != nil {
		return "", problem(fmt.Sprintf("the download was refused: %s %s", resp.Status, strings.TrimSpace(string(raw))))
	}
	for job.Status != "completed" && job.Status != "already_downloaded" {
		if job.Status == "failed" {
			return "", problem(fmt.Sprintf("the download failed: %v", job.Error))
		}
		progress(job.Done, job.Total)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
		if err := getJSON(ctx, c, app.Base, "/api/v1/models/download/status/"+url.PathEscape(job.JobID), &job); err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", err
		}
	}
	if job.Total > 0 {
		progress(job.Total, job.Total)
	}
	// The name chat completions take is the key the app lists the model under.
	models, err := listModels(ctx, c, app)
	if err != nil {
		return "", err
	}
	for _, m := range models {
		if m == choice.LMStudio {
			return m, nil
		}
	}
	tail := choice.LMStudio[strings.LastIndex(choice.LMStudio, "/")+1:]
	for _, m := range models {
		if strings.Contains(m, tail) {
			return m, nil
		}
	}
	return choice.LMStudio, nil
}
