// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"log"
	"os"
	"os/exec"
	"strings"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/client"
)

// appID is the name Windows shows the app's notifications under; registerLinks registers it.
const appID = "InCentru.App"

// notify shows n as a Windows notification with an Approve and an Open button. Windows opens a
// button as an incentru:// link, which reaches this app through a second start: the Approve
// link carries a code only this app handed out, for that change, once.
func (a *app) notify(n client.Notice) {
	a.mu.Lock()
	st := a.st
	a.mu.Unlock()
	open := applink.ForRoute(n.Route)
	env := []string{
		"INCENTRU_TITLE=" + client.CleanText(n.Title), "INCENTRU_BODY=" + client.CleanText(n.Body),
		"INCENTRU_OPEN=" + open, "INCENTRU_OPEN_LABEL=" + label(st, "open_n"), "INCENTRU_APP=" + appID,
	}
	if n.ApproveID != "" {
		env = append(env, "INCENTRU_APPROVE="+applink.ForApproval(n.ApproveID, a.nonces.mint(n.ApproveID)),
			"INCENTRU_APPROVE_LABEL="+label(st, "approve"))
	}
	cmd := hidden(exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", toastScript))
	cmd.Env = append(os.Environ(), env...)
	go func() {
		out, err := cmd.CombinedOutput()
		said := strings.Join(strings.Fields(string(out)), " ")
		if err != nil {
			log.Printf("the notification could not be shown: %v: %s", err, said)
		} else if said != "" {
			log.Printf("the notification: %s", said)
		}
	}()
}

// toastScript shows a notification from the INCENTRU_ environment values. The text only ever
// travels in the environment, and is escaped for the XML here. When Windows refuses the app's own
// name, the notification shows under PowerShell's, and the script prints why.
const toastScript = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[void][Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime]
[void][Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime]
$e = { param($s) [System.Security.SecurityElement]::Escape($s) }
$actions = ''
if ($env:INCENTRU_APPROVE) {
  $actions += '<action activationType="protocol" content="' + (& $e $env:INCENTRU_APPROVE_LABEL) + '" arguments="' + (& $e $env:INCENTRU_APPROVE) + '"/>'
}
$actions += '<action activationType="protocol" content="' + (& $e $env:INCENTRU_OPEN_LABEL) + '" arguments="' + (& $e $env:INCENTRU_OPEN) + '"/>'
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml('<toast activationType="protocol" launch="' + (& $e $env:INCENTRU_OPEN) + '"><visual><binding template="ToastGeneric"><text>' + (& $e $env:INCENTRU_TITLE) + '</text><text>' + (& $e $env:INCENTRU_BODY) + '</text></binding></visual><actions>' + $actions + '</actions></toast>')
try {
  [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($env:INCENTRU_APP).Show([Windows.UI.Notifications.ToastNotification]::new($xml))
} catch {
  "shown under the name of PowerShell: $($_.Exception.Message)"
  $id = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
  [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($id).Show([Windows.UI.Notifications.ToastNotification]::new($xml))
}`
