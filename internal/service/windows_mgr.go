// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package service

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// createWindowsService creates the service, or updates the one there, and starts it.
func createWindowsService(binary string, args []string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("the Windows service manager: %w", err)
	}
	defer m.Disconnect()
	config := mgr.Config{
		DisplayName:      "incentru",
		Description:      "Runs incentru's routines, index and tasks on this computer.",
		StartType:        mgr.StartAutomatic,
		ServiceStartName: `NT AUTHORITY\LocalService`,
	}
	s, err := m.OpenService(WindowsName)
	if err == nil {
		// The service exists: stop it, then give it the new binary and settings.
		stopWindowsService(s)
		old, err := s.Config()
		if err == nil {
			config.BinaryPathName = windows.EscapeArg(binary)
			for _, a := range args {
				config.BinaryPathName += " " + windows.EscapeArg(a)
			}
			old.BinaryPathName, old.StartType, old.ServiceStartName = config.BinaryPathName, config.StartType, config.ServiceStartName
			old.DisplayName, old.Description = config.DisplayName, config.Description
			err = s.UpdateConfig(old)
		}
		if err != nil {
			s.Close()
			return err
		}
	} else {
		s, err = m.CreateService(WindowsName, binary, config, args...)
		if err != nil {
			return fmt.Errorf("create the service: %w", err)
		}
	}
	defer s.Close()
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 5 * time.Second}}, 0)
	if err := s.Start(); err != nil {
		return fmt.Errorf("start the service: %w", err)
	}
	return nil
}

func stopWindowsService(s *mgr.Service) {
	status, err := s.Control(svc.Stop)
	for i := 0; err == nil && status.State != svc.Stopped && i < 40; i++ {
		time.Sleep(time.Second)
		status, err = s.Query()
	}
}

func removeWindowsService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(WindowsName)
	if err != nil {
		return errNotInstalled
	}
	defer s.Close()
	stopWindowsService(s)
	return s.Delete()
}

func queryWindowsService() (installed, running bool, err error) {
	m, err := mgr.Connect()
	if err != nil {
		return false, false, err
	}
	defer m.Disconnect()
	s, err := m.OpenService(WindowsName)
	if err != nil {
		return false, false, nil
	}
	defer s.Close()
	status, err := s.Query()
	if err != nil {
		return true, false, err
	}
	return true, status.State == svc.Running, nil
}
