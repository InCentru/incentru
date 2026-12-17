// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// registerLinks registers, for this user, incentru:// links to open this app, and the name and
// icon its notifications show under.
func (a *app) registerLinks() error {
	icon := filepath.Join(a.stateDir, "incentru.png")
	if err := os.WriteFile(icon, iconLarge, 0o644); err != nil {
		return err
	}
	keys := []struct {
		path   string
		values map[string]string
	}{
		{`Software\Classes\incentru`, map[string]string{"": "URL:incentru", "URL Protocol": ""}},
		{`Software\Classes\incentru\DefaultIcon`, map[string]string{"": `"` + a.self + `",0`}},
		{`Software\Classes\incentru\shell\open\command`, map[string]string{"": `"` + a.self + `" --link "%1"`}},
		{`Software\Classes\AppUserModelId\` + appID, map[string]string{"DisplayName": "incentru", "IconUri": icon}},
	}
	for _, k := range keys {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, k.path, registry.SET_VALUE)
		if err != nil {
			return err
		}
		for name, v := range k.values {
			if err := key.SetStringValue(name, v); err != nil {
				key.Close()
				return err
			}
		}
		key.Close()
	}
	id, err := windows.UTF16PtrFromString(appID)
	if err != nil {
		return err
	}
	_, _, _ = windows.NewLazySystemDLL("shell32.dll").NewProc("SetCurrentProcessExplicitAppUserModelID").Call(uintptr(unsafe.Pointer(id)))
	return nil
}
