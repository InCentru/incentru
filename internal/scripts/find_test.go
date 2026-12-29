// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Ways to write a password, one on each line: X stands for it, ~ for a backquote and \n for a new line.
const passwordForms = `<password>X</password>
<add key="Password" value="X"/>
$h.Add("Password","X")
os.environ["PASS"] = "X"
os.environ['DB_PASSWORD']='X'
$env:DB_PASS = "X"
$params['Password'] = 'X'
$cfg.password = "X"
setx PASS X
cmdkey /add:srv /user:me /pass:X
mysql -uroot -pX db
smbclient //srv/share -U user%X
echo X | sudo -S ls
echo 'X' | passwd --stdin bob
echo "bob:X" | chpasswd
openssl enc -k X
openssl rsa -passin pass:X
schtasks /create /RU me /RP X
curl "https://a.example.org/x?token=X"
curl "https://a.example.org/x?api_key=X&b=1"
curl "https://a.example.org/x?sig=X&b=1"
curl -H "X-Api-Key: X" https://a.example.org
curl -H 'X-Auth-Token: X' https://a.example.org
curl -H "PRIVATE-TOKEN: X" https://a.example.org
curl -H "Authorization: X" https://a.example.org
curl -H "Cookie: session=X" https://a.example.org
@{ "X-Api-Key" = "X" }
{"Authorization": "X"}
requests.get(u, auth=("me", "X"))
requests.get(u, auth=('me', 'X'))
AUTH = ("me", "X")
parola = "X"
$parola = 'X'
passwort = "X"
mdp = "X"
contrasena = "X"
PASSWORD="X" ldapsearch -x
: "\${PASS:=X}"
PASS=\${PASS:-X}
os.getenv("PASS", "X")
os.environ.get("PASSWORD", "X")
process.env.PASS || "X"
const {password = "X"} = opts
password: X
password: 'X',
creds = {"user": "me", "pass": "X"}
$cred = New-Object System.Management.Automation.PSCredential("me", ("X" | ConvertTo-SecureString -AsPlainText -Force))
"X" | ConvertTo-SecureString -AsPlainText -Force
$sec = 'X'; $p = ConvertTo-SecureString $sec -AsPlainText -Force
$p = "X"; $c = New-Object PSCredential('me', $p)
p = "X"; conn.simple_bind_s(dn, p)
p = "X"\nserver.login(user, p)
$ds = New-Object DirectoryEntry("LDAP://x","me","X")
New-Object System.DirectoryServices.DirectoryEntry("LDAP://dc", "me", "X")
Set-ADAccountPassword bob -NewPassword (ConvertTo-SecureString "X" -AsPlainText -Force)
Connection(server, 'cn=admin', 'X', auto_bind=True)
Connection(server, user='cn=admin', password='X')
psycopg2.connect("host=db dbname=x user=me password=X")
pyodbc.connect("DRIVER={x};SERVER=s;UID=me;PWD=X")
"Data Source=s;User ID=me;Password=X;"
"Data Source=s;User ID=me;Password='X';"
sqlcmd -S s -U me -PX
psql "postgresql://me:X@db/x"
export MYSQL_PWD=X
read -s PASS <<< "X"
$password = @'\nX\n'@
password = """X"""
password = ("abc"\n  "X")
password = "abc" \\n  "X"
password = "".join(["X"])
password = str("X")
password = base64.b64decode("X")
password = b"X"
password = 'it''s X'
password = "say \"X"
let password = ~X~
db.query("SET PASSWORD FOR 'me' = PASSWORD('X')")
CREATE LOGIN me WITH PASSWORD = N'X'
CREATE USER me PASSWORD 'X'
GRANT ALL ON a TO b IDENTIFIED BY "X"
# old password: X
# the password was X
# pw: X
$pw = "X"
pw = "X"
pswd = "X"
passw = "X"
DB_PW=X
wget --http-user=me --http-password=X
wget --password X
sshpass -pX ssh a
sshpass -e; SSHPASS=X
plink -pw X host
pscp -pw X a b
winscp /command "open sftp://me:X@host"
ftp -n <<E\nuser me X\nE
quote PASS X
expect -c 'send "X\\r"'
rsync --password-file=<(echo X)
kinit me <<< X
az login -u me -p X
docker login -u me -p X
Connect-X -ClientSecret X
net user bob X /add
net user bob "X" /add
dsadd user cn=a -pwd X
$smtp.Credentials = New-Object Net.NetworkCredential("me", "X")
$wc.Headers.Add("Authorization", "Bearer X")
headers.set("Authorization", "Bearer " + "X")
"Authorization: Basic " + "X"
SECRET = "X"
login(password="X")
user=me pass=X
"pass" => "X"
<input type="password" value="X">
$credentials = "me:X"
CREDS="me:X"
auth: { username: "me", password: "X" }
auth: { user: 'me', pass: 'X' }
INSERT INTO users (login, password) VALUES ('me', 'X')
UPDATE users SET password='X' WHERE id=1
UPDATE users SET password = MD5('X') WHERE id=1
gpg --passphrase X
zip -P X a.zip
7z a -pX a.7z
unzip -P X a.zip
ldappasswd -w Y -s X dn
curl -ume:X https://a
curl -s -u "me:X" https://a
http.setRequestHeader("Authorization", "Token token=X")
String pin = "X"
pin = X
PASSCODE=X`

func lines(text string) []string {
	return strings.Split(strings.NewReplacer("\\n", "\x00", "~", "\x60").Replace(text), "\n")
}

func TestWaysToWriteAPassword(t *testing.T) {
	r := reader(t)
	for _, form := range lines(passwordForms) {
		form = strings.ReplaceAll(form, "\x00", "\n")
		for _, v := range []string{"little", "Winter2019!", "correct-horse", "aB3dE5gH7jK9mN1p"} {
			p, err := r.Clean(Source{Raw: []byte(strings.ReplaceAll(form, "X", v))})
			if err != nil || strings.Contains(p.Text, v) {
				t.Errorf("%s: %q is in the copy: %v %s", form, v, err, p.Text)
			}
		}
	}
}

// Code that speaks of passwords and keys, and holds none.
const ordinaryCode = `password = os.environ["LDAP_PASSWORD"]
password = getpass.getpass("Password: ")
password = args.password
password = input("Password for the directory: ")
$password = Read-Host "Password" -AsSecureString
$cred = Get-Credential
$password = $config.Password
if password == "":\n    sys.exit("no password given")
if (password === undefined) { throw new Error("x") }
if ($password -eq $null) { exit }
PASS="$1"
set /p PASS=Password:
for key in keys:\n    print(key)
key = row["id"]
for key, value in entry.items():\n    out[key] = value
sorted(rows, key=lambda r: r["name"])
sock.connect(("localhost", 389))
button.bind("click", handler)
print("Your token has expired, sign in again")
# The password policy asks for 12 characters
# passwords are never written to the log
# reset the password if the account is locked
Set-ADUser $user -ChangePasswordAtLogon $true
Set-ADUser $user -PasswordNeverExpires $false
Where-Object { $_.PasswordLastSet -lt (Get-Date).AddDays(-90) }
New-ADUser -Name $n -AccountPassword (ConvertTo-SecureString $pw -AsPlainText -Force) -Enabled $true
$pw = -join ((33..126) | Get-Random -Count 16 | ForEach-Object {[char]$_})
const token = await getToken();
const apiKey = process.env.API_KEY;
headers = {"Authorization": f"Bearer {token}"}
headers = {"Authorization": "Bearer " + token}
date.strftime("%Y-%m-%d %H:%M")
print(f"{name:<20} {count:>5}")
SELECT id, password_hash FROM users WHERE token IS NOT NULL
primary_key = "id"
$filter = "(&(objectClass=user)(!(userAccountControl:1.2.840.113556.1.4.803:=2)))"
$date = (Get-Date).ToString("yyyyMMddHHmmss")
print("naïve café 100% done!")
echo "Done! See you."
author = "Example"
pinned = "yes"
key = "department"
row.get("Email Address*")
read -s -p "Password: " PASS
parser.add_argument("--password", help="the password to sign in with", required=True)
token => axios.get(url + "/contacts")`

func TestOrdinaryCodeStaysAsItIs(t *testing.T) {
	r := reader(t)
	for _, code := range lines(ordinaryCode) {
		code = strings.ReplaceAll(code, "\x00", "\n")
		for _, name := range []string{"pasted", "script.py", "script.ps1", "script.sh"} {
			p, err := r.Clean(Source{Name: name, Raw: []byte(code)})
			if err != nil || name == "pasted" && p.Text != code {
				t.Errorf("%s: %v\n%s\nbecame\n%s", name, err, code, p.Text)
			}
		}
	}
}

func TestLoginsAndShortWordsAreHiddenAsWholeWords(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"a.py", "auth('admin', 'Winter2019!')\nadministrator = 'admin'\n# ask an admin", "auth('[login 1]', '[password 1]')\nadministrator = '[login 1]'\n# ask an admin"},
		{"a.sh", "USER=backup\nPASS=abc\ncat /backup/alphabet.txt # abc", "USER=[login 1]\nPASS=[password 1]\ncat [file 1] # [password 1]"},
		{"a.sh", "PASS=letmein\ncurl example?x=1letmein2", "PASS=[password 1]\ncurl example?x=1[password 1]2"},
		{"a.py", "sock.connect('localhost', 389)\nserver.connect('mail.example.org', 587)", "sock.connect('localhost', 389)\nserver.connect('[server 1]', 587)"},
		{"a.py", "PASSWORD = os.getenv('PASSWORD', 'changeme')\nlogin('bot', password=PASSWORD)", "PASSWORD = os.getenv('PASSWORD', '[password 1]')\nlogin('[login 1]', password=PASSWORD)"},
	} {
		p, err := (Reader{}).Clean(Source{Name: tc.name, Raw: []byte(tc.text)})
		if err != nil || p.Text != tc.want {
			t.Errorf("%v\n%s\nwant\n%s", err, p.Text, tc.want)
		}
	}
}

func TestNoTextTakesLong(t *testing.T) {
	r := reader(t)
	for i, part := range []string{"password=(\"", "login(\"a\",\"b\")\n", "\"password\": f(", "a'", "-Password (", "${PASS:-", "{", "\"", "$pass=$pass+", "password=a12345\n", "net user a b ", "/a /b "} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			_, _ = r.Clean(Source{Raw: []byte("x\n" + strings.Repeat(part, 16<<10/len(part)))})
			if d := time.Since(start); d > 20*time.Second {
				t.Errorf("%q took %v", part, d)
			}
		})
	}
}
