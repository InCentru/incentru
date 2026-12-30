// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

func reader(t *testing.T) Reader {
	r := Reader{Signs: map[string][]marketplace.IndexScriptSign{}, Connections: []local.Connection{{ID: "c", Name: "chat", Connector: "messaging"}, {ID: "w", Name: "website", Connector: "site"}}}
	for _, k := range strings.Fields("ldap sql files spreadsheet smtp mailbox http") {
		b, err := os.ReadFile("../connector/modules/" + k + "/connector.json")
		if err != nil {
			t.Fatal(err)
		}
		var m contract.Module
		if err = json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		var entry marketplace.IndexEntry
		entry.Describe(&m)
		raw, _ := json.Marshal(entry)
		var decoded marketplace.IndexEntry
		if err = json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		r.Signs[k] = decoded.ScriptSigns
	}
	return r
}

func TestPasswords(t *testing.T) {
	r := reader(t)
	for _, form := range []string{
		`curl -u "owner:X"`, `curl --user=owner:X`, `ConvertTo-SecureString -AsPlainText -Force "X"`,
		`password=r'X'`, `password=f"X"`, `password = N'X'`, `--client-secret "X"`, `--access-token X`,
		`$password = 'X'`, `$pass = "X"`, `$pwD='X'`, `$secure = ConvertTo-SecureString 'X' -AsPlainText`, `-Password "X"`,
		`$c = [PSCredential]::new('me', 'X')`, `NetworkCredential("me","X")`, `$password='abc' + 'X'`, `$password = 'X' + 'abc'`,
		`password = "X"`, `passphrase='X'`, `{"password": "X"}`, `client_secret = 'X'`, `token = "X"`, `api_key="X"`,
		`login("me","X")`, `auth("me", "X")`, `db.connect("host","me","X")`, `HTTPBasicAuth("a","X")`, `conn.simple_bind_s("dn","X")`,
		`PASS=X`, `export PGPASSWORD='X'`, `ldapsearch -w X`, "x='X'\nldapsearch -w \"$x\"", `ldapmodify -w "X"`, `sshpass -p X ssh user`, `curl -u me:X`,
		`set PASS=X`, `set "PASSWORD=X"`, `net use \\host\share X /user:me`, `sqlcmd -P X`, `mysql --password=X`,
		`CREATE USER me IDENTIFIED BY 'X'`, `ALTER USER me WITH PASSWORD 'X'`, `"Server=example;pwd=X;foo=y"`, `"postgres://me:X@db.example.org"`,
		`const password = 'X';`, `let apiKey = "X"`, `{"token":"X"}`, `{password: "X"}`, `const hdr='Bearer X'`, `"Basic X"`, `"Token X"`, `"ApiKey X"`, `--password X`,
		`# password is X`, `// pass: X`, `/* pwd=X */`, `# token = X`, `# password: "X"`,
	} {
		for _, v := range []string{"little", "Winter2019!", rand.Text()} {
			src := strings.ReplaceAll(form, "X", v) + "\n# " + v
			p, err := r.Clean(Source{Raw: []byte(src)})
			if err != nil || strings.Contains(p.Text, v) {
				t.Errorf("%s: %v %s", form, err, p.Text)
				break
			}
		}
	}
}

func TestExamples(t *testing.T) {
	r := reader(t)
	files, _ := filepath.Glob("../../examples/scripts/*/script.*")
	systems := map[string]string{
		"1": "website", "2": "Active", "3": "LDAP chat", "4": "Active", "5": "Active", "6": "Active",
		"7": "LDAP", "8": "LDAP chat website", "9": "LDAP PostgreSQL", "10": "Active", "11": "LDAP API",
	}
	if len(files) != len(systems) {
		t.Fatal(len(files))
	}
	for _, f := range files {
		number, _, _ := strings.Cut(filepath.Base(filepath.Dir(f)), "-")
		b, _ := os.ReadFile(f)
		x, err := r.Clean(Source{Name: f, Raw: b})
		if err != nil {
			t.Fatal(f, err)
		}
		if strings.Contains(x.Text, "Winter2019!") || strings.Contains(x.Text, "EXAMPLE-DEMO-ONLY") {
			t.Fatal(f)
		}
		var names []string
		for _, sys := range x.Systems {
			names = append(names, sys.Is+" "+sys.Suggest)
		}
		for _, name := range strings.Fields(systems[number]) {
			if !strings.Contains(strings.Join(names, " "), name) {
				t.Errorf("%s: %v", f, names)
			}
		}
		path := fmt.Sprintf("testdata/%s.txt", number)
		if os.Getenv("UPDATE_SCRIPT_COPIES") == "1" {
			if err = os.WriteFile(path, []byte(x.Text), 0644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil || string(want) != x.Text {
			t.Errorf("%s: %v\n%s", f, err, x.Text)
		}
	}
}

func TestStore(t *testing.T) {
	if len([]rune(Guide)) > 2600 {
		t.Fatal("long guide")
	}
	env, _ := secrets.NewEnvelope(secrets.NewOrgKey())
	s := Store{tasks.NewWrittenStore(t.TempDir(), env)}
	p, err := reader(t).Clean(Source{Raw: []byte("password='do-not-keep'\nuser='private@example.org'")})
	if err != nil {
		t.Fatal(err)
	}
	x, err := s.Save(p)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(x)
	if strings.Contains(string(b), "do-not-keep") || len(s.List()) != 1 {
		t.Fatal(string(b))
	}
	p.Original = []byte("original")
	kept, err := s.Save(p)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := os.ReadFile(filepath.Join(s.dir(), kept.ID))
	if err != nil || strings.Contains(string(sealed), "original") || strings.Contains(string(sealed), "private@example.org") {
		t.Fatal("unsealed copy")
	}
	if loaded, err := s.read(kept.ID); err != nil || string(loaded.Original) != "original" {
		t.Fatal(err)
	}
	s.NoValues = func() bool { return true }
	for _, m := range s.List()[0].Marks {
		if m.Value != "" {
			t.Fatal(m)
		}
	}
	s.NoValues = nil
	for _, copy := range s.List() {
		if !copy.Ask || len(copy.Original) > 0 {
			t.Fatal("lock left values behind")
		}
	}
	s.Now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	if len(s.List()) != 0 {
		t.Fatal("expired")
	}
}

func TestReadingText(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"\xef\xbb\xbftext", "text"}, {"\xff\xfea\x00b\x00", "ab"}, {"\xfe\xff\x00a", "a"}, {"\x93a\x94", "“a”"}, {"x\r\ny", "x\ny"},
		{"before\x00after", ""}, {strings.Repeat("x", MaxBytes+1), ""}, {strings.Repeat("x\n", 5001), ""},
	} {
		text, err := Read([]byte(tc.raw))
		if text != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%d bytes: %q, %v", len(tc.raw), text, err)
		}
	}
}

func TestScriptCorrectionsAndNames(t *testing.T) {
	r := reader(t)
	r.Scanner = copies.NewScanner([]copies.Word{{Text: "user", Kind: "name"}, {Text: "Example Org", Own: true}})
	src := Source{Name: "sample.ps1", Raw: []byte("$user = 'user'\n# Example Org\n# $cutoff = 3\nGet-Address\n'Alpha123'\nhello hello")}
	p, err := r.Clean(src)
	if err != nil || len(p.Systems) != 0 || !strings.Contains(p.Text, "$user = '[person 1]'") || strings.Contains(p.Text, "Example Org") || !slices.Contains(p.Off, 3) {
		t.Fatalf("%v %s", err, p.Text)
	}
	src.Show = []string{"Alpha123"}
	src.Hide = map[string]string{"hello": "folder"}
	src.Reviewed = p.Text
	if _, err = r.Clean(src); err == nil {
		t.Fatal("the copy changed without a review")
	}
	src.Reviewed = ""
	x, err := r.Clean(src)
	if err != nil || !strings.Contains(x.Text, "Alpha123") || strings.Count(x.Text, "[folder 1]") != 2 {
		t.Fatalf("%v %s", err, x.Text)
	}
}

func TestScriptConnectionSelection(t *testing.T) {
	r := reader(t)
	r.Connections = append(r.Connections, local.Connection{ID: "first", Name: "first", Connector: "ldap"}, local.Connection{ID: "second", Name: "second", Connector: "ldap", Config: map[string]any{"uri": "ldap://directory.example.org:389"}})
	src := Source{Raw: []byte("ldapsearch -x -H ldap://directory.example.org -w little -D 'cn=admin,dc=example'")}
	p, err := r.Clean(src)
	if err != nil || len(p.Systems) != 1 || p.Systems[0].Connection != "second" || p.Settings["0"]["bind_password"] != "little" {
		t.Fatal(p.Systems, p.Settings, err)
	}
	src.Raw = []byte("ldapsearch -x")
	p, err = r.Clean(src)
	if err != nil || p.Systems[0].State != "choose" {
		t.Fatal(p.Systems, err)
	}
	src.Choose = map[string]string{"0": "first"}
	p, err = r.Clean(src)
	if err != nil || p.Systems[0].Connection != "first" {
		t.Fatal(p.Systems, err)
	}
	r.Signs["site"] = []marketplace.IndexScriptSign{{ScriptSign: contract.ScriptSign{Is: "Example site", Addresses: []string{"public.example.org"}}}}
	p, err = r.Clean(Source{Raw: []byte("curl https://public.example.org:8443/posts\ncurl https://chat.example.org/posts")})
	if err != nil || len(p.Systems) != 2 || p.Systems[1].Suggest != "chat" || p.Systems[1].Connection != "" || !strings.Contains(p.Text, "public.example.org:8443/posts") || !strings.Contains(p.Text, "[server 1]/posts") {
		t.Fatal(p.Text, p.Systems, err)
	}
}

func TestShortAndUncertainSecrets(t *testing.T) {
	for _, tc := range []struct {
		text, value string
		sure        bool
	}{
		{`set "PASS=two words"`, "two words", true},
		{`password="basic"`, "basic", true},
		{`$password = 'a)b'`, "a)b", true},
		{`print("abcdef123")`, "abcdef123", false},
		{`print("aB!def")`, "aB!def", false},
		{`print("deadbeefdeadbeef")`, "deadbeefdeadbeef", false},
	} {
		x, err := (Reader{}).Clean(Source{Raw: []byte(tc.text)})
		if err != nil || len(x.Marks) != 1 || x.Marks[0].Sure != tc.sure || strings.Contains(x.Text, tc.value) {
			t.Errorf("%s: %v %+v", tc.text, err, x.Marks)
		}
	}
}

func TestSavedTasksKeepTheirSources(t *testing.T) {
	env, _ := secrets.NewEnvelope(secrets.NewOrgKey())
	st := Store{tasks.NewWrittenStore(t.TempDir(), env)}
	now := time.Now()
	st.Now = func() time.Time { return now }
	p := Preview{Script: Script{Name: "sample.sh", Text: "echo 1"}}
	x, err := st.Save(p)
	if err != nil {
		t.Fatal(err)
	}
	task := contract.OwnTask{Name: "Sample", Script: &contract.OwnScript{Name: x.Name, ID: x.ID}, Systems: map[string]contract.OwnSystem{"dir": {Integration: "ldap"}}, Steps: []contract.OwnStep{{Key: "find", System: "dir", Action: "search"}}}
	if _, err = tasks.NewOwnStore(st.State, nil).Save(task); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 51; i++ {
		now = now.Add(time.Minute)
		if _, err = st.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if len(st.List()) != 51 {
		t.Fatal("keep fifty waiting copies and the saved task's source")
	}
	now = now.Add(31 * 24 * time.Hour)
	if got := st.List(); len(got) != 1 || got[0].ID != x.ID {
		t.Fatal(got)
	}
}

func TestScriptAddressOwnership(t *testing.T) {
	r := reader(t)
	add := func(key string, sign contract.ScriptSign) {
		sign.Is = key
		r.Signs[key] = []marketplace.IndexScriptSign{{ScriptSign: sign}}
	}
	add("gitlab", contract.ScriptSign{Words: []string{"gitlab"}, Paths: []string{"/api/v4/"}})
	add("mattermost", contract.ScriptSign{Paths: []string{"/api/v4/posts"}})
	add("wordpress", contract.ScriptSign{Paths: []string{"/wp-json/wp/v2/"}})
	add("confluence", contract.ScriptSign{Paths: []string{"/wiki/rest/api/"}})
	add("jira", contract.ScriptSign{Addresses: []string{"*.atlassian.net"}, Words: []string{"Set-JiraConfigServer"}})
	add("wiki", contract.ScriptSign{Words: []string{"wiki"}, Paths: []string{"/rest/api/"}})
	add("keycloak", contract.ScriptSign{Words: []string{"kcadm"}})
	add("redmine", contract.ScriptSign{Words: []string{"Redmine"}})
	add("snipe", contract.ScriptSign{Words: []string{"Connect-SnipeitPS"}})
	for _, tc := range []struct{ file, key, script string }{
		{"posts.py", "mattermost", "base = \"https://chat.example.org\"\nrequests.get(f\"{base}/api/v4/posts\")"},
		{"posts.py", "mattermost", "base = 'https://chat.example.org'\nrequests.get(base + '/api/v4/posts')"},
		{"users.sh", "wordpress", `curl "$SITE/wp-json/wp/v2/users"`},
		{"users.sh", "wordpress", "SITE=https://site.example.org\ncurl \"$SITE/wp-json/wp/v2/users\""},
		{"users.js", "wordpress", "const site = 'https://site.example.org'\nfetch(`${site}/wp-json/wp/v2/users`)"},
		{"projects.py", "gitlab", `gitlab.Gitlab("https://git.example.org")`},
		{"projects.py", "gitlab", "base = 'https://git.example.org'\ngitlab.Gitlab(base)"},
		{"issues.ps1", "jira", "$site = 'https://issues.example.org'\nSet-JiraConfigServer -Server $site"},
		{"issues.ps1", "jira", `Set-JiraConfigServer -Server "https://jira.example.org"`},
		{"roles.sh", "keycloak", `kcadm.sh config credentials --server https://sso.example.org`},
		{"issues.py", "redmine", `Redmine("https://issues.example.org")`},
		{"assets.ps1", "snipe", `Connect-SnipeitPS -URL https://assets.example.org`},
		{"pages.sh", "confluence", `curl https://example.atlassian.net/wiki/rest/api/content`},
		{"pages.sh", "confluence", "base=https://example.atlassian.net\ncurl \"${base}/wiki/rest/api/content\""},
		{"posts.py", "mattermost", "self.base = 'https://chat.example.org'\nrequests.get(f'{self.base}/api/v4/posts')"},
		{"posts.py", "mattermost", "base = 'https://chat.example.org/api/v4'\nrequests.get(f'{base}/posts')"},
		{"posts.py", "mattermost", "base = 'https://chat.example.org'\nrequests.get('{}/api/v4/posts'.format(base))"},
		{"posts.py", "mattermost", "base = 'https://chat.example.org'\nrequests.get(urljoin(base, '/api/v4/posts'))"},
		{"posts.py", "mattermost", "base = 'https://chat.example.org'\nrequests.get(base + '/api/v4/users/me')\nrequests.get(base + '/api/v4/posts')"},
		{"users.sh", "wordpress", "SITE=\"${SITE:-https://site.example.org}\"\ncurl \"${SITE%/}/wp-json/wp/v2/users\""},
		{"users.sh", "wordpress", "SITE=https://site.example.org\ncurl https://site.example.org/health\ncurl \"$SITE/wp-json/wp/v2/users\""},
		{"users.ps1", "wordpress", "$site = 'https://site.example.org'\nInvoke-RestMethod -Uri \"$($site)/wp-json/wp/v2/users\""},
		{"users.bat", "wordpress", "set SITE=https://site.example.org\ncurl \"%SITE%/wp-json/wp/v2/users\""},
		{"projects.py", "gitlab", `gitlab.Gitlab(private_token=token, url="https://git.example.org")`},
		{"projects.py", "gitlab", "URL = os.environ.get('URL', 'https://git.example.org')\ngitlab.Gitlab(URL)"},
		{"projects.sh", "gitlab", `GITLAB=https://git.example.org`},
		{"assets.ps1", "snipe", "Connect-SnipeitPS -ApiKey 'abcdefgh12345678' `\n  -URL https://assets.example.org"},
	} {
		p, err := r.Clean(Source{Name: tc.file, Raw: []byte(tc.script)})
		if err != nil || len(p.Systems) != 1 || p.Systems[0].Key != tc.key || !slices.Contains(p.Systems[0].Lines, strings.Count(tc.script, "\n")+1) {
			t.Errorf("%s: got %v, %v", tc.script, p.Systems, err)
		}
	}
}

func TestScriptAddressSelectsOnlyItsOwnConnection(t *testing.T) {
	r := reader(t)
	r.Signs["chat"] = []marketplace.IndexScriptSign{{ScriptSign: contract.ScriptSign{
		Is: "Chat", Words: []string{"ChatClient"}, Paths: []string{"/chat/v1/"},
	}}}
	r.Connections = []local.Connection{
		{ID: "one", Connector: "chat", Config: map[string]any{"host": "one.example.org"}},
		{ID: "two", Connector: "chat", Config: map[string]any{"host": "two.example.org"}},
	}
	for _, script := range []string{
		"base = 'https://two.example.org'\nrequests.get(base + '/chat/v1/posts')",
		"ChatClient('https://two.example.org')",
	} {
		script += "; requests.get('https://other.example.org')"
		p, err := r.Clean(Source{Name: "chat.py", Raw: []byte(script)})
		if err != nil || len(p.Systems) != 2 || p.Systems[0].Connection != "two" || p.Systems[1].Key != "http" || strings.Contains(p.Text, "example.org") {
			t.Errorf("%s: got %v, %v, %s", script, p.Systems, err, p.Text)
		}
	}
	script := "base = 'https://one.example.org'\nbase = 'https://two.example.org'\nrequests.get(base + '/chat/v1/posts')"
	p, err := r.Clean(Source{Name: "chat.py", Raw: []byte(script)})
	if err != nil || len(p.Systems) == 0 || p.Systems[0].Key != "chat" || p.Systems[0].State != "choose" {
		t.Errorf("ambiguous address: got %v, %v", p.Systems, err)
	}
}

func TestScriptAddressSpecificity(t *testing.T) {
	r := reader(t)
	for key, address := range map[string]string{
		"exact": "one.team.example.org", "team": "*.team.example.org",
		"wildcard": "*.example.org", "web": "https://",
	} {
		r.Signs[key] = []marketplace.IndexScriptSign{{ScriptSign: contract.ScriptSign{
			Is: key, Addresses: []string{address},
		}}}
	}
	for host, key := range map[string]string{
		"one.team.example.org": "exact", "two.team.example.org": "team",
		"three.example.org": "wildcard", "example.net": "web",
	} {
		p, err := r.Clean(Source{Raw: []byte("curl https://" + host)})
		if err != nil || len(p.Systems) != 1 || p.Systems[0].Key != key {
			t.Errorf("%s: got %v, %v", host, p.Systems, err)
		}
	}
}

func TestScriptAddressesOfSeveralSystems(t *testing.T) {
	r := reader(t)
	add := func(key string, sign contract.ScriptSign) {
		sign.Is = key
		r.Signs[key] = []marketplace.IndexScriptSign{{ScriptSign: sign}}
	}
	add("directory", contract.ScriptSign{Addresses: []string{"api.example.com"}})
	add("chat", contract.ScriptSign{Paths: []string{"/v1/teams"}})
	add("tracker", contract.ScriptSign{Words: []string{"tracker"}, Paths: []string{"/issues.json"}})
	for _, tc := range []struct{ file, script, want string }{
		// One address can serve two systems.
		{"a.py", "api = 'https://api.example.com'\nget(f'{api}/v1/users')\nget(f'{api}/v1/teams')", "chat directory"},
		{"a.py", "get('https://api.example.com/v1/users')\nget('https://api.example.com/v1/teams')", "chat directory"},
		// Another port is another server.
		{"a.sh", "curl http://10.0.0.5:8065/v1/teams\ncurl http://10.0.0.5:9090/metrics", "chat http"},
		// The next statement is not part of the command.
		{"a.py", "tracker('https://tracker.example.org'); get(url='https://people.example.org')", "tracker http"},
		// A folder is not a server.
		{"a.sh", "OUT=/var/backups\ncp a.json \"$OUT/issues.json\"", ""},
	} {
		p, err := r.Clean(Source{Name: tc.file, Raw: []byte(tc.script)})
		var got []string
		for _, x := range p.Systems {
			got = append(got, x.Key)
		}
		if err != nil || strings.Join(got, " ") != tc.want {
			t.Errorf("%s: got %v, want %s, %v", tc.script, got, tc.want, err)
		}
	}
}
