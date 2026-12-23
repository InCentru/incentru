// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package repeats

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

// What a person did with an offer.
const (
	Shown  = "shown"
	Opened = "opened"
	No     = "no"
)

// Offer times: an offer nobody answers goes away after showFor, and the next one waits pause
// after the last one was answered or went away.
const (
	showFor = 7 * 24 * time.Hour
	pause   = 7 * 24 * time.Hour
)

// Offer is what is kept of an offer once it was shown.
type Offer struct {
	FirstShown time.Time `json:"first_shown"`
	// Answer is Opened or No, empty while there is none; At is when it was given.
	Answer string    `json:"answer,omitempty"`
	At     time.Time `json:"at,omitzero"`
}

// over is when the offer was answered or went away.
func (o Offer) over() time.Time {
	if o.Answer != "" {
		return o.At
	}
	return o.FirstShown.Add(showFor)
}

// Offers are the offers shown so far, by Job.Key.
type Offers map[string]Offer

// LoadOffers reads the offers shown so far.
func LoadOffers(dir string) (Offers, error) {
	data, err := os.ReadFile(filepath.Join(dir, OffersFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Offers{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := Offers{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", OffersFile, err)
	}
	return out, nil
}

// Answer notes that the offer key was Shown, Opened or answered with No.
func Answer(dir, key, answer string, now time.Time) error {
	unlock, err := fileutil.Lock(filepath.Join(dir, LockFile))
	if err != nil {
		return err
	}
	defer unlock()
	all, err := LoadOffers(dir)
	if err != nil {
		return err
	}
	o, seen := all[key]
	if answer == Shown && seen {
		return nil
	}
	if o.FirstShown.IsZero() {
		o.FirstShown = now.UTC()
	}
	if answer != Shown {
		o.Answer, o.At = answer, now.UTC()
	}
	all[key] = o
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(dir, OffersFile, data, 0o600)
}

// Next is the one job to offer now, or nil: the one being offered already, else, once the pause
// after the last offer is over, the first of jobs that was never offered.
func (o Offers) Next(jobs []Job, now time.Time) *Job {
	open, wait := "", false
	for key, x := range o {
		switch {
		case x.Answer == "" && now.Before(x.over()):
			open = key
		case now.Before(x.over().Add(pause)):
			wait = true
		}
	}
	for i := range jobs {
		if _, seen := o[jobs[i].Key]; jobs[i].Key == open || open == "" && !wait && !seen {
			return &jobs[i]
		}
	}
	return nil
}
