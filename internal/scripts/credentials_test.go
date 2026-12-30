// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

const psLogin = `$server = "dc01.example.org"
$user = "svc-sync@example.org"
$pass = ConvertTo-SecureString "Example-1" -AsPlainText -Force
$cred = New-Object System.Management.Automation.PSCredential($user, $pass)
`

func TestPowerShellCredential(t *testing.T) {
	r := reader(t)
	for _, tc := range []struct{ command, user, password string }{
		{"Get-ADUser -Server $server", "bind_dn", "bind_password"},
		{"Send-MailMessage -SmtpServer $server", "username", "password"},
		{"Invoke-Sqlcmd -ServerInstance $server", "user", "password"},
	} {
		for _, ctor := range []string{"New-Object System.Management.Automation.PSCredential", "[PSCredential]::new"} {
			src := strings.Replace(psLogin, "New-Object System.Management.Automation.PSCredential", ctor, 1) + tc.command + " -Credential $cred -Filter *"
			p, err := r.Clean(Source{Raw: []byte(src)})
			if err != nil || len(p.Systems) != 1 {
				t.Fatal("expected one system")
			}
			fields := p.Settings["0"]
			if fields[tc.user] != "svc-sync@example.org" || fields[tc.password] != "Example-1" || (tc.user == "bind_dn" && fields["uri"] != "dc01.example.org") {
				t.Errorf("%s with %s: missing connection fields", tc.command, ctor)
			}
			for value, line := range map[string]int{"svc-sync@example.org": 2, "Example-1": 3} {
				found := false
				for _, m := range p.Marks {
					if m.Value == value && m.SignIn && m.Sure && m.Lines[0] == line && (line != 3 || m.Kind == "password") {
						found = true
					}
				}
				if !found {
					t.Errorf("missing sign-in mark on line %d", line)
				}
			}
		}
	}
}

func TestPowerShellCredentialForms(t *testing.T) {
	r := reader(t)
	const user, secret, use = "$user = 'svc'\n", "$pass = ConvertTo-SecureString 'Example-1' -AsPlainText -Force\n", "Get-ADUser -Credential $cred"
	for _, src := range []string{
		user + secret + "$cred = New-Object PSCredential $user, $pass\n" + use,
		user + secret + "$cred = New-Object -TypeName System.Management.Automation.PSCredential -ArgumentList $user, $pass\n" + use,
		user + secret + "$cred = New-Object 'System.Management.Automation.PSCredential' -ArgumentList @($user, $pass)\n" + use,
		user + secret + "$cred = New-Object PSCredential `\n  -ArgumentList ($user, $pass)\n" + use,
		user + secret + "[pscredential]$cred = [System.Management.Automation.PSCredential]::new($user, $pass)\n" + use,
		user + "$cred = [PSCredential]::new($user, (ConvertTo-SecureString 'Example-1' -AsPlainText -Force))\n" + use,
		user + secret + "Get-ADUser -Credential ([PSCredential]::new($user, $pass)) -Filter *",
		user + "$pass = ConvertTo-SecureString -AsPlainText -Force -String 'Example-1'\n$cred = [PSCredential]::new($user, $pass)\n" + use,
		user + "$pass = 'Example-1' | ConvertTo-SecureString -AsPlainText -Force\n$cred = [PSCredential]::new($user, $pass)\n" + use,
		user + secret + "$cred = [PSCredential]::new($user, $pass)\nif (Get-ADUser -LDAPFilter '(|(cn=a)(cn=b))' -Credential $cred) { }",
		user + secret + "$cred = [PSCredential]::new($user, $pass)\nforeach ($u in Get-ADUser -Filter { Name -like 'a;b' } -Credential $cred) { }",
		user + secret + "$cred = [PSCredential]::new($user, $pass)\n$all = 1 # one\nGet-ADUser -Filter * `\n  -Credential $cred",
	} {
		p, err := r.Clean(Source{Name: "lookup.ps1", Raw: []byte(src)})
		if err != nil || len(p.Systems) != 1 || p.Settings["0"]["bind_dn"] != "svc" || p.Settings["0"]["bind_password"] != "Example-1" || strings.Contains(p.Text, "Example-1") {
			t.Errorf("not filled in, or not hidden:\n%s", src)
		}
	}
}

func TestPowerShellCredentialUncertain(t *testing.T) {
	r := reader(t)
	const use = "Get-ADUser -Server $server -Credential $cred\n"
	for name, src := range map[string]string{
		"prompt":             "$cred = Get-Credential\n" + use,
		"file":               strings.Replace(psLogin, `"Example-1"`, `(Get-Content 'secret.txt')`, 1) + use,
		"interpolated":       strings.Replace(psLogin, `"Example-1"`, `"$env:SECRET"`, 1) + use,
		"encrypted":          strings.Replace(psLogin, " -AsPlainText -Force", "", 1) + use,
		"reassigned":         psLogin + "$pass = Get-Content secret.txt\n" + use,
		"different user":     psLogin + use + "$other = [PSCredential]::new('other', $pass)\nGet-ADGroup -Credential $other",
		"different password": psLogin + use + "$key = ConvertTo-SecureString 'second' -AsPlainText -Force\n$other = [PSCredential]::new($user, $key)\nGet-ADGroup -Credential $other\n" + use,
		"unknown second":     psLogin + use + "Get-ADGroup -Credential $unknown",
		"in a condition":     psLogin + "$other = [PSCredential]::new('other', $pass)\nif (Get-ADUser -Credential $other) { }\n" + use,
		"inline encrypted":   psLogin + "$other = [PSCredential]::new('other', (ConvertTo-SecureString $text))\nGet-ADGroup -Credential $other\n" + use,
		"asked for inline":   psLogin + use + "Get-ADGroup -Credential (Get-Credential)",
		"other command":      psLogin + "Get-ADUser -Server $server\nGet-Item -Credential $cred",
	} {
		p, err := r.Clean(Source{Name: "lookup.ps1", Raw: []byte(src)})
		if err != nil || len(p.Systems) != 1 || p.Settings["0"]["bind_dn"] != "" || p.Settings["0"]["bind_password"] != "" {
			t.Error(name)
		}
	}
}

func TestPowerShellCredentialsByCommand(t *testing.T) {
	src := psLogin + `$raw = 'Second-2'
$key = ConvertTo-SecureString -String $raw -AsPlainText -Force
$mail = [PSCredential]::new('sender', $key)
Get-ADUser -Credential $cred
Send-MailMessage -Credential $mail
Get-ADGroup -CREDENTIAL $CRED`
	p, err := reader(t).Clean(Source{Name: "lookup.ps1", Raw: []byte(src)})
	if err != nil || len(p.Systems) != 2 || p.Settings["0"]["bind_password"] != "Example-1" ||
		p.Settings["1"]["password"] != "Second-2" || p.Settings["1"]["username"] != "sender" {
		t.Fatal("credentials did not follow their commands")
	}
}

func TestPowerShellPasswordStaysLocal(t *testing.T) {
	const password = "https://private.example.org/path"
	src := strings.Replace(psLogin, "Example-1", password, 1) + "Get-ADUser -Server $server -Credential $cred"
	p, err := reader(t).Clean(Source{Name: "lookup.ps1", Raw: []byte(src)})
	if err != nil || len(p.Systems) != 1 || p.Settings["0"]["bind_password"] != password || p.Settings["0"]["uri"] != "dc01.example.org" {
		t.Fatal("password mistaken for an address or missing")
	}
	env, _ := secrets.NewEnvelope(secrets.NewOrgKey())
	store := Store{tasks.NewWrittenStore(t.TempDir(), env)}
	saved, err := store.Save(p)
	if err != nil {
		t.Fatal("save failed")
	}
	data, err := os.ReadFile(filepath.Join(store.dir(), saved.ID))
	b, _ := json.Marshal(saved)
	if err != nil || strings.Contains(string(data)+string(b)+p.Text, "private.example.org") {
		t.Fatal("password in saved or cleaned script")
	}
}

func TestPowerShellPasswordIsNoAddress(t *testing.T) {
	r := reader(t)
	r.Signs["gitlab"] = []marketplace.IndexScriptSign{{ScriptSign: contract.ScriptSign{Paths: []string{"/api/v4/"}}}}
	src := strings.Replace(psLogin, "Example-1", "%site%/api/v4/users", 1) + "Get-ADUser -Server $server -Credential $cred"
	p, err := r.Clean(Source{Name: "lookup.ps1", Raw: []byte(src)})
	if err != nil || len(p.Systems) != 1 || p.Settings["0"]["bind_password"] != "%site%/api/v4/users" {
		t.Error("a path in a password named a system")
	}
	src = "$plain = \"website.local\"\n$pass = ConvertTo-SecureString $plain -AsPlainText -Force\n\"$plain/api/v4/users\""
	p, err = r.Clean(Source{Name: "lookup.ps1", Raw: []byte(src)})
	if err != nil || len(p.Systems) != 1 || p.Systems[0].Suggest != "" {
		t.Error("a password was used as the server of a system")
	}
}
