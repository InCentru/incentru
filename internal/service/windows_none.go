// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package service

func createWindowsService(string, []string) error { return ErrUnsupported }

func removeWindowsService() error { return ErrUnsupported }

func queryWindowsService() (bool, bool, error) { return false, false, ErrUnsupported }
