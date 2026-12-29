// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

// blocksDir holds a folder for each block: a sealed file for each thing, named by its number, and
// the index. The folder of a block inside another one is in the folder of the outer block.
const blocksDir = "blocks"

const indexFile = "index"

var blockID = regexp.MustCompile(`^[a-f0-9]{16}(/[a-f0-9]{16})?$`)

func (s *Store) blockDir(id string) string {
	return filepath.Join(s.State, Dir, blocksDir, filepath.FromSlash(id))
}

func thingSeal(id, file string) string { return "incentru-task-block:" + id + "/" + file }

func (s *Store) makeBlock(id string) error {
	if !blockID.MatchString(id) {
		return fmt.Errorf("bad block id %q", id)
	}
	return os.MkdirAll(s.blockDir(id), 0o700)
}

// writeBlock writes a file of the block. sure waits until the disk has it, which takes long when it
// is done for every thing: it matters only before a change.
func (s *Store) writeBlock(id, file string, v any, sure bool) error {
	if !blockID.MatchString(id) {
		return fmt.Errorf("bad block id %q", id)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ref, err := s.Env.Put(thingSeal(id, file), string(raw))
	if err != nil {
		return err
	}
	if sure && !s.quick {
		return fileutil.WriteAtomic(s.blockDir(id), file, []byte(ref), 0o600)
	}
	tmp := filepath.Join(s.blockDir(id), file+".new")
	if err := os.WriteFile(tmp, []byte(ref), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.blockDir(id), file))
}

func (s *Store) readBlock(id, file string, v any) error {
	if !blockID.MatchString(id) {
		return fmt.Errorf("block %q: %w", id, ErrNotFound)
	}
	b, err := os.ReadFile(filepath.Join(s.blockDir(id), file))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("block %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return err
	}
	name, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	if name != thingSeal(id, file) {
		return errors.New("the file belongs elsewhere")
	}
	return json.Unmarshal([]byte(plain), v)
}

// saveThing writes the run of a thing.
func (s *Store) saveThing(r *Run, sure bool) error {
	return s.writeBlock(r.Block, strconv.Itoa(r.Row), r.bare(), sure)
}

// bare is the run of a thing without the answers, which are with the whole run.
func (r *Run) bare() *Run {
	c, p := *r, *r.Plan
	p.Inputs, c.Plan = nil, &p
	return &c
}

// loadThing reads the run of thing n of the block.
func (s *Store) loadThing(id string, n int) (*Run, error) {
	var r Run
	err := s.readBlock(id, strconv.Itoa(n), &r)
	if errors.Is(err, ErrNotFound) {
		err = s.loadPacked(id, n, &r)
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// packOf is how many things a pack is for.
const packOf = 200

func packFile(n int) string { return "pack-" + strconv.Itoa((n-1)/packOf) }

// lastPack is the pack read last: things are mostly read in order.
type lastPack struct {
	mu   sync.Mutex
	key  string
	runs map[int]json.RawMessage
}

func (s *Store) loadPacked(id string, n int, r *Run) error {
	p := &s.pack
	p.mu.Lock()
	defer p.mu.Unlock()
	if key := id + "/" + packFile(n); p.key != key {
		var b []byte
		if err := s.readBlock(id, packFile(n), &b); err != nil {
			return err
		}
		var runs map[int]json.RawMessage
		if err := unzipped(b, &runs); err != nil {
			return err
		}
		p.key, p.runs = key, runs
	}
	raw, ok := p.runs[n]
	if !ok {
		return fmt.Errorf("thing %d of block %q: %w", n, id, ErrNotFound)
	}
	return json.Unmarshal(raw, r)
}

// packs saves the things of a block as they are checked. One that has something to do gets a file of
// its own, since it is written again when it runs. The others go together, packOf to a file: a list
// of 50,000 where nothing changes is then a few hundred files.
type packs struct {
	s  *Store
	id string
	of int

	mu   sync.Mutex
	runs map[int]map[int]json.RawMessage
	done map[int]int
}

func newPacks(s *Store, id string, of int) *packs {
	return &packs{s: s, id: id, of: of, runs: map[int]map[int]json.RawMessage{}, done: map[int]int{}}
}

func (p *packs) save(r *Run, todo bool) error {
	var raw json.RawMessage
	var err error
	if todo {
		if err := p.s.saveThing(r, false); err != nil {
			return err
		}
	} else if raw, err = json.Marshal(r.bare()); err != nil {
		return err
	}
	k := (r.Row - 1) / packOf
	p.mu.Lock()
	if raw != nil {
		if p.runs[k] == nil {
			p.runs[k] = map[int]json.RawMessage{}
		}
		p.runs[k][r.Row] = raw
	}
	p.done[k]++
	full := p.done[k] == min(packOf, p.of-k*packOf)
	runs := p.runs[k]
	if full {
		delete(p.runs, k)
	}
	p.mu.Unlock()
	if !full || len(runs) == 0 {
		return nil
	}
	b, err := zipped(runs)
	if err != nil {
		return err
	}
	return p.s.writeBlock(p.id, packFile(r.Row), b, false)
}

func (s *Store) saveIndex(id string, all []Thing) error {
	return s.writeBlock(id, indexFile, all, false)
}

func (s *Store) loadIndex(id string) ([]Thing, error) {
	var all []Thing
	err := s.readBlock(id, indexFile, &all)
	return all, err
}

// blockBeat is when the index of the block was last saved.
func (s *Store) blockBeat(id string) time.Time {
	if fi, err := os.Stat(filepath.Join(s.blockDir(id), indexFile)); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

func (s *Store) dropBlock(id string) {
	if blockID.MatchString(id) {
		_ = os.RemoveAll(s.blockDir(id))
	}
}

// dropBlocks removes the folders of the plan's blocks, with those inside them.
func (s *Store) dropBlocks(p *Plan) {
	if p == nil {
		return
	}
	for _, b := range p.Blocks() {
		s.dropBlock(b.Things.ID)
	}
}

// checksKept is how long the things of a plan nobody started are kept: an approval can wait a day.
const checksKept = 25 * time.Hour

// dropOldChecks removes the blocks no run in used has, once nobody can start them any more.
func (s *Store) dropOldChecks(used map[string]bool, now time.Time) {
	dirs, err := os.ReadDir(filepath.Join(s.State, Dir, blocksDir))
	if err != nil {
		return
	}
	for _, d := range dirs {
		fi, err := d.Info()
		if err != nil || used[d.Name()] || now.Sub(fi.ModTime()) < checksKept || now.Sub(s.blockBeat(d.Name())) < checksKept {
			continue
		}
		s.dropBlock(d.Name())
	}
}

// stopPath is the file that asks the process that runs the run to stop between two things. It is
// a file, because that can be another process than the one the person asks in.
func (s *Store) stopPath(run string) string { return filepath.Join(s.dir(), run+".stop") }

func (s *Store) askStop(run string) error {
	if !runID.MatchString(run) {
		return fmt.Errorf("run %q: %w", run, ErrNotFound)
	}
	return os.WriteFile(s.stopPath(run), nil, 0o600)
}

func (s *Store) stopAsked(run string) bool {
	_, err := os.Stat(s.stopPath(run))
	return err == nil
}

func (s *Store) clearStop(run string) { _ = os.Remove(s.stopPath(run)) }
