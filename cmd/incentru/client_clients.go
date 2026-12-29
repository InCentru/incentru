// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// clientProblem gives the errors about clients their status and the words a person reads.
func clientProblem(err error) error {
	var mail local.EmailError
	var p *client.Problem
	switch {
	case err == nil || errors.As(err, &p):
		return err
	case errors.Is(err, local.ErrNoClient):
		return client.Problemf(http.StatusNotFound, "This client is no longer here.")
	case errors.Is(err, local.ErrClientExists):
		return client.Problemf(http.StatusConflict, "There is a client with that name already.")
	case errors.As(err, &mail):
		return client.Problemf(http.StatusBadRequest, "%q is not an email address.", mail.Address)
	}
	return err
}

func checkClientName(name string) error {
	if !local.ValidClientName(name) {
		return client.Problemf(http.StatusBadRequest, "A client's name has 1 to %d characters.", local.MaxClientName)
	}
	return nil
}

func customerView(d local.Data, c local.Customer) client.CustomerView {
	v := client.CustomerView{ID: c.ID, Name: c.Name, Emails: slices.Clone(c.Emails), Systems: []string{}}
	if v.Emails == nil {
		v.Emails = []string{}
	}
	for _, conn := range d.Connections {
		if conn.Client == c.ID {
			v.Systems = append(v.Systems, conn.Name)
		}
	}
	return v
}

// changeClient changes the store with do and shows the client do returns as it then stands.
func (o *nodeOps) changeClient(do func(d *local.Data) (local.Customer, error)) (client.CustomerView, error) {
	store, _, err := o.open()
	if err != nil {
		return client.CustomerView{}, err
	}
	var v client.CustomerView
	err = store.Change(func(d *local.Data) error {
		c, err := do(d)
		if err == nil {
			v = customerView(*d, c)
		}
		return err
	})
	if err != nil {
		return client.CustomerView{}, clientProblem(err)
	}
	return v, nil
}

func (o *nodeOps) Clients(ctx context.Context) ([]client.CustomerView, error) {
	seen, err := o.seen(ctx)
	if err != nil {
		return nil, err
	}
	d := seen.data
	out := []client.CustomerView{}
	for _, c := range d.SortedClients() {
		v := customerView(d, c)
		if len(v.Systems) == 0 && o.rulesInForce() != nil && !o.manages(ctx) {
			continue // a client none of whose systems they may see
		}
		out = append(out, v)
	}
	return out, nil
}

func (o *nodeOps) AddClient(_ context.Context, edit client.CustomerEdit) (client.CustomerView, error) {
	if err := checkClientName(edit.Name); err != nil {
		return client.CustomerView{}, err
	}
	return o.changeClient(func(d *local.Data) (local.Customer, error) { return d.AddClient(edit.Name, edit.Emails) })
}

func (o *nodeOps) SetClient(_ context.Context, id string, edit client.CustomerEdit) (client.CustomerView, error) {
	if err := checkClientName(edit.Name); err != nil {
		return client.CustomerView{}, err
	}
	return o.changeClient(func(d *local.Data) (local.Customer, error) { return d.SetClient(id, edit.Name, edit.Emails) })
}

func (o *nodeOps) RemoveClient(_ context.Context, id string) error {
	_, err := o.changeClient(func(d *local.Data) (local.Customer, error) { return local.Customer{}, d.RemoveClient(id) })
	return err
}

func (o *nodeOps) SetClientSystems(_ context.Context, id string, systems []string) (client.CustomerView, error) {
	return o.changeClient(func(d *local.Data) (local.Customer, error) {
		c, ok := d.Client(id)
		if !ok {
			return c, local.ErrNoClient
		}
		for _, name := range systems {
			if d.Find(name) < 0 {
				return c, client.Problemf(http.StatusNotFound, "There is no system called %q.", name)
			}
		}
		for i := range d.Connections {
			conn := &d.Connections[i]
			switch in := slices.Contains(systems, conn.Name); {
			case in:
				conn.Client = id
			case conn.Client == id:
				conn.Client = ""
			}
		}
		return c, nil
	})
}

// setConnectionClient puts the connection called name under the client with id, or under none.
func (o *nodeOps) setConnectionClient(name, id string) error {
	_, err := o.changeClient(func(d *local.Data) (local.Customer, error) {
		i := d.Find(name)
		if i < 0 {
			return local.Customer{}, client.Problemf(http.StatusNotFound, "There is no system called %q.", name)
		}
		c, ok := d.Client(id)
		if id != "" && !ok {
			return c, local.ErrNoClient
		}
		d.Connections[i].Client = id
		return c, nil
	})
	return err
}
