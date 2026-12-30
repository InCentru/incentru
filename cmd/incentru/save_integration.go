// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/secrets"
)

// savable is the integration whose connections can be saved, with the added actions, as an
// integration of their own: it reaches an API without knowing what the API can do.
const savable = "http"

// saveOwnModule is connector.OwnModule for a stored connection. Its secrets are opened to refuse an
// action that has one written in it. No chosen action means every one added.
func saveOwnModule(store *local.Store, directory string, c local.Connection, as connector.SavedAs, chosen []string) (fs.FS, error) {
	conn := maps.Clone(c.Config)
	for k, v := range conn {
		if !local.IsSecret(v) {
			continue
		}
		env, err := store.Key()
		if err != nil {
			return nil, err
		}
		name, value, err := env.Get(v.(map[string]any)["secret_ref"].(string))
		if err != nil || name != secrets.ConnectionSecretName(c.ID, k) {
			return nil, fmt.Errorf("the %s of %s cannot be opened", k, c.Name)
		}
		conn[k] = value
	}
	added := map[string][]byte{}
	entries, _ := extras.Store{Dir: directory}.List()
	for _, e := range entries {
		if e.Integration == c.Connector {
			added[e.Key] = e.Raw
		}
	}
	if len(chosen) == 0 {
		chosen = slices.Sorted(maps.Keys(added))
	}
	if as.Name == "" {
		as.Name = c.Name
	}
	if as.Key == "" {
		as.Key = connector.KeyFor(as.Name)
	}
	if as.Key == "" {
		as.Key = "my_integration"
	}
	return connector.OwnModule(conn, as, added, chosen)
}

// namesHeader says the connection names the header its API key goes in, which a saved integration keeps.
func namesHeader(c local.Connection) bool {
	v, ok := c.Config["api_key_header"]
	return ok && v != nil && v != ""
}

func integrationsSave(l localFlags, getenv func(string) string, name, folder, key, title, actions string, stdout, stderr io.Writer) int {
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	i := data.Find(name)
	if i < 0 {
		return complain(stderr, 1, "no connection is called %q: see incentru connection list", name)
	}
	c := data.Connections[i]
	if c.Connector != savable {
		return complain(stderr, 1, "%s has an integration already: only the actions added to a connection of the integration %s can be saved as a new one", c.Name, savable)
	}
	switch there, err := os.ReadDir(folder); {
	case err == nil && len(there) > 0:
		return complain(stderr, 1, "%s is not empty: name a new folder", folder)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return complain(stderr, 1, "%v", err)
	}
	var chosen []string
	for a := range strings.SplitSeq(actions, ",") {
		if a = strings.TrimPrefix(strings.TrimSpace(a), contract.OwnPrefix); a != "" {
			chosen = append(chosen, a)
		}
	}
	files, err := saveOwnModule(store, directory, c, connector.SavedAs{Key: key, Name: title}, chosen)
	if err != nil {
		return complain(stderr, 1, "%v; nothing was saved", err)
	}
	if err := os.CopyFS(folder, files); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "Saved the integration in %s. It asks for the address and the sign-in: nothing of %s is in it", folder, c.Name)
	if namesHeader(c) {
		fmt.Fprint(stdout, " except the name of its API key header")
	}
	fmt.Fprintf(stdout, ".\nWrite who publishes it and what it does in %s, then install it:\n  incentru integrations install --dev %s\n",
		filepath.Join(folder, contract.File), folder)
	return 0
}

// SaveOwnActions packs the integration's folder as a .zip.
func (o *nodeOps) SaveOwnActions(ctx context.Context, system, name string, chosen []string) (client.CopyFile, error) {
	if err := o.mayAdd(ctx); err != nil {
		return client.CopyFile{}, err
	}
	p, err := o.ownPlace(system)
	if err != nil {
		return client.CopyFile{}, err
	}
	if p.m == nil || p.conn.Connector != savable {
		return client.CopyFile{}, client.Problemf(http.StatusConflict, "This system has an integration already.")
	}
	if len(chosen) == 0 {
		return client.CopyFile{}, client.Problemf(http.StatusBadRequest, "Choose at least one action to save.")
	}
	store, _, err := o.open()
	if err != nil {
		return client.CopyFile{}, err
	}
	files, err := saveOwnModule(store, o.directory, p.conn, connector.SavedAs{Name: strings.TrimSpace(name)}, chosen)
	if refused := (*connector.SaveProblem)(nil); errors.As(err, &refused) {
		return client.CopyFile{}, &client.Problem{Status: http.StatusBadRequest, Message: refused.In(i18n.From(ctx), nil)}
	}
	if err != nil {
		return client.CopyFile{}, err
	}
	raw, err := fs.ReadFile(files, contract.File)
	if err != nil {
		return client.CopyFile{}, err
	}
	m, err := contract.Parse(raw)
	if err != nil {
		return client.CopyFile{}, err
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	err = fs.WalkDir(files, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(files, file)
		if err != nil {
			return err
		}
		w, err := z.Create(path.Join(m.Key, file))
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	})
	if err = errors.Join(err, z.Close()); err != nil {
		return client.CopyFile{}, err
	}
	return client.CopyFile{Name: m.Key + ".zip", Type: "application/zip", Data: base64.StdEncoding.EncodeToString(b.Bytes())}, nil
}
