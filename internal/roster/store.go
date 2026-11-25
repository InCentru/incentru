package roster

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/InCentru/incentru/internal/fileutil"
)

// FileName is the node's trust state in its state directory.
const FileName = "admins.json"

// File is what the node trusts: the pin, and the newest version it verified from it.
type File struct {
	// Pin is the administrators' fingerprint the node is pinned to, or "" for none.
	Pin string
	// Head is the newest verified version, or nil for none yet.
	Head *Version
}

type fileJSON struct {
	Version int    `json:"version"`
	Pin     string `json:"pin"`
	Head    string `json:"head"`
}

// Load reads the trust state. A missing file means unpinned; a damaged one is an error, never
// read as unpinned.
func Load(stateDir string) (File, error) {
	data, err := os.ReadFile(filepath.Join(stateDir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, nil
	}
	if err != nil {
		return File{}, err
	}
	var j fileJSON
	if err := json.Unmarshal(data, &j); err != nil || j.Version != 1 {
		return File{}, fmt.Errorf("%s is damaged: remove it and pin the node again with `incentru trust <fingerprint>`", FileName)
	}
	f := File{Pin: j.Pin}
	if f.Pin != "" && !ValidFingerprint(f.Pin) {
		return File{}, fmt.Errorf("%s holds a malformed pin", FileName)
	}
	if j.Head != "" {
		if f.Pin == "" {
			return File{}, fmt.Errorf("%s holds a head but no pin", FileName)
		}
		statement, err := base64.StdEncoding.DecodeString(j.Head)
		if err != nil {
			return File{}, fmt.Errorf("%s holds a damaged head", FileName)
		}
		if f.Head, err = ParseVersion(statement); err != nil {
			return File{}, fmt.Errorf("%s holds a damaged head: %w", FileName, err)
		}
	}
	return f, nil
}

// Save writes the trust state atomically, readable by the node's user only.
func Save(stateDir string, f File) error {
	j := fileJSON{Version: 1, Pin: f.Pin}
	if f.Head != nil {
		j.Head = base64.StdEncoding.EncodeToString(f.Head.Statement)
	}
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(stateDir, FileName, append(data, '\n'), 0o600)
}
