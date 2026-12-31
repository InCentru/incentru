// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/secretname"
)

const (
	quotes  = "\"'\x60"
	longest = 4096 // what a value is read up to, so that no text takes long
	stretch = 1024 // the same for a statement
)

var (
	prefix      = regexp.MustCompile(`(?i)^(?:r|f|b|rf|fr|br|rb|u|n|@|\$)["']`)
	optionStart = regexp.MustCompile(`(?:^|[\s"',(\[])(--?[a-zA-Z][\w-]*|/[a-zA-Z]+)`)
	optionGap   = regexp.MustCompile(`^(?:["']\s*,\s*|[=:]|[ \t]+(?:[\x60\\]\r?\n[ \t]*)?)`)

	// name = value, name: value, name => value, also ["name"] = value.
	assignment = regexp.MustCompile(`([\pL\pN_.-]+)["'\])}]*[ \t]*(:=|=>|\+=|=|:)`)
	compared   = regexp.MustCompile(`([\pL\pN_.-]+)["'\])}]*[ \t]*(?:===?|!==?|=~|<<<|\|\||\?\?|-c?eq|-c?ne|\bor\b)[ \t]*`)
	inComment  = regexp.MustCompile(`([\pL\pN_-]+)[ \t]+(?:is|was)[ \t]+`)
	element    = regexp.MustCompile(`<([\w:.-]+)(?:\s[^<>]*)?>([^<>]+)</`)
	attributes = regexp.MustCompile(`(?i)\b(?:key|name|type|id)\s*=\s*["']([\w:.-]+)["'][^<>]*?\bvalue\s*=\s*["']([^"'<>]+)["']`)
	keyValue   = regexp.MustCompile(`["']([\w.-]+)["']\s*,\s*`)
	parameter  = regexp.MustCompile(`[?&]([\w.-]+)=([^&\s"'\x60#]+)`)
	defaulted  = regexp.MustCompile(`\$\{(\w+):?[-=]([^}]+)\}`)
	setLine    = regexp.MustCompile(`(?i)(?:^|\n)[ \t]*@?set[ \t]+"?$`)
	promptFor  = regexp.MustCompile(`(?i)/p[ \t]+"?$`)

	scheme    = regexp.MustCompile(`(?i)(["'\x60]|authorization["']?\s*[:=,]\s*["']?|^|\s)(bearer|basic|token|apikey)(?:\s+token=|\s+)`)
	sqlSecret = regexp.MustCompile(`(?i)\b(?:identified\s+by(?:\s+password)?|password)\s*[=(]?\s*N?['"]`)
	inserted  = regexp.MustCompile(`(?i)\binsert\s+into\s[^;(]*\(([^)]*)\)\s*values\b`)
	literal   = regexp.MustCompile(`'[^'\n]*'`)
	secure    = regexp.MustCompile(`(?i)\bconvertto-securestring\b(?:\s+-(?:asplaintext|force|string)\b)*[ \t]*`)
	piped     = regexp.MustCompile(`(?i)("(?:[^"\n])*"|'[^'\n]*'|\$\w+)\s*\|\s*convertto-securestring\b`)

	call = regexp.MustCompile(`(?i)([\w.:\]]*?)(login|log_in|logon|signin|sign_in|connect|connection|auth|authenticate|basic_auth|pscredential|networkcredential|` +
		`httpbasicauth|httpdigestauth|basicauth|directoryentry|simple_bind_s|simple_bind|bind_s|bind|setpassword|set_password|changepassword|credentials?|securestring)` +
		`(?:\]?::new)?\s*\(`)
	newObject = regexp.MustCompile(`(?i)\bnew-object\s+(?:-typename\s+)?[\w.]*(?:credential|directoryentry)\s+(?:-argumentlist\s+|-args?\s+)?([^\s(])`)

	urlUserPass = regexp.MustCompile(`(?i)\b[a-z][\w+.-]*://([^:\s"'@/]+):([^@/\s"']+)@`)
	userPass    = regexp.MustCompile(`(?:^|[\s"'])(?:-u|--user|--proxy-user)(?:["']\s*,\s*|\s*=\s*|\s*)(?:"([^:"\s]+):([^"]+)"|'([^:'\s]+):([^']+)'|([^:\s"',]+):([^\s"']+))`)
	smbUser     = regexp.MustCompile(`(?:^|\s)(?:-U|--user)(?:\s+|=)["']?([^%\s"']+)%([^\s"']+)`)

	// Commands that take a password without a switch that says so. The group is the password.
	commands = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bnet[ \t]+use\b[^\n|]*?\\\\\S+[ \t]+("[^"\n]+"|'[^'\n]+'|[^\s/"'*]\S*)`),
		regexp.MustCompile(`(?i)\bnet[ \t]+user[ \t]+(?:"[^"\n]+"|[^\s/"]\S*)[ \t]+("[^"\n]+"|[^\s/"*]\S*)`),
		regexp.MustCompile(`\b(?:mysql\w*|mariadb[\w-]*|sshpass|7z[ar]?|rar)\b[^\n|;]*?[ \t]-p("[^"\n]+"|'[^'\n]+'|[^\s"']+)`),
		regexp.MustCompile(`\b(?:sqlcmd|bcp|isql|osql|zip|unzip|zipcloak)\b[^\n|;]*?[ \t]-P[ \t]*("[^"\n]+"|'[^'\n]+'|[^\s"']+)`),
		regexp.MustCompile(`\bsshpass[ \t]+-p[ \t]+("[^"\n]+"|'[^'\n]+'|[^\s"']+)`),
		regexp.MustCompile(`\blogin\b[^\n|;]*?[ \t]-p[ \t]+("[^"\n]+"|'[^'\n]+'|[^\s"']+)`),
		regexp.MustCompile(`(?i)\bschtasks\b[^\n|]*?[ \t]/rp[ \t]+("[^"\n]+"|[^\s"]+)`),
		regexp.MustCompile(`(?i)\bsetx?[ \t]+"?\w*pass\w*"?[ \t]+("[^"\n]+"|[^\s"=]+)`),
		regexp.MustCompile(`\bopenssl\b[^\n|;]*?[ \t]-(?:k|K)[ \t]+("[^"\n]+"|'[^'\n]+'|[^\s"']+)`),
		regexp.MustCompile(`\bpass:([^\s"']+)`),
		regexp.MustCompile(`\bldappasswd\b[^\n|;]*?[ \t]-[sa][ \t]+("[^"\n]+"|'[^'\n]+'|[^\s"']+)`),
		regexp.MustCompile(`\b(?:echo|printf)[ \t]+(?:-n[ \t]+)?("[^"\n]+"|'[^'\n]+'|[^\s"']+)[ \t]*\|[^\n]*?(?:\bsudo[ \t]+-\w*S|\bpasswd\b|\bkinit\b|--password-stdin|\bcryptsetup\b)`),
		regexp.MustCompile(`\b(?:kinit|passwd|cryptsetup)\b[^\n|;]*<<<[ \t]*("[^"\n]+"|'[^'\n]+'|[^\s"']+)`),
		regexp.MustCompile(`(?i)\bpassword-file=<\(\s*echo[ \t]+([^\s)]+)`),
		regexp.MustCompile(`(?im)^[ \t]*(?:quote[ \t]+)?user[ \t]+[\w.@-]+[ \t]+(\S+)[ \t]*$`),
		regexp.MustCompile(`(?im)^[ \t]*(?:quote[ \t]+)?pass[ \t]+(\S+)[ \t]*$`),
		regexp.MustCompile(`(?m)\bsend[ \t]+(?:--[ \t]+)?"([^"$\\\n]+)(?:\\+r)?"`),
	}
	changeUser = regexp.MustCompile(`["']?([\w.@-]+):([^\s"']+)["']?[ \t]*\|[^\n]*\bchpasswd\b`)
	runAs      = regexp.MustCompile(`(?i)\s/user:("[^"\n]+"|[^\s"]+)`)

	chained    = regexp.MustCompile(`^(?:[ \t]*(?:\+|&|\.)[ \t]*(?:\\?\r?\n[ \t]*)?|[ \t]*[\\\x60]\r?\n[ \t]*)`)
	reference  = regexp.MustCompile(`^(?:\$\{?[\w:.]+\}?|\$\(.*\)|\$\{\{.*\}\}|%\w+%|!\w+!|\$?\{+[^{}]*\}+|%\(\w+\)s|%s|<[\w -]+>|[*.xX]+|\$?\{[^}]*)$`)
	identifier = regexp.MustCompile(`^\$?[A-Za-z_]\w*(?:\.\w+)*$`)
	member     = regexp.MustCompile(`^\$?[A-Za-z_]\w*(?:\.\w+)+$`)
	cmdlet     = regexp.MustCompile(`^[A-Z][a-z]+-[A-Z][A-Za-z]+$`)
	named      = regexp.MustCompile(`^\s*([\w-]+)\s*=[^=]`)
	loginName  = regexp.MustCompile(`(?i)^[$\w.-]*?(?:user|username|user_name|userid|user_id|login|uid|bind_?dn)$`)
	number     = regexp.MustCompile(`^\d{1,5}$`)
	asksFor    = regexp.MustCompile(`(?i)(?:\w\[|\b(?:get|getenv|getenvironmentvariable|environ|env|config|input|getpass|raw_input|prompt|question|open|read|fetch|query|execute|header|sys\.exit|print|error|exception)\(|read-host(?:\s+-prompt)?\s+|get-content(?:\s+-\w+)?\s+|get-secret\s+|\$env:)\s*[rfbuRFBU]?$`)

	guid        = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}\b`)
	dn          = regexp.MustCompile(`(?i)\b(?:cn|ou|uid|dc|o)=[^,()'";\r\n]+(?:,\s*(?:cn|ou|dc|o|uid)=[^,()'";\r\n]+)+`)
	pathRE      = regexp.MustCompile(`(?i)["']((?:[a-z]:[\\/]|\\\\|//[\w.-]+/|\.{0,2}/|~/)[^'"\r\n|<>;()]+)|(?:^|[\s(=])((?:[a-z]:[\\/]|\\\\|//[\w.-]+/|\.{0,2}/|~/)[^\s'"|<>;(),]+)|(?:^|[\s("'=])([\w.-]+\.(?:csv|xlsx?|txt|json|xml|log|tsv|ini|sql|ps1|py|sh|pem|conf|bat|cmd|ya?ml|cfg|gz|tgz|zip|tar|bak|db|sqlite3?|crt|cer|pfx|p12|jks|html?|pdf|docx?)\b)`)
	hostRE      = regexp.MustCompile(`(?i)(?:^|[\s("'=/:@])((?:[\w-]+\.){2,}[a-z]{2,}|\d{1,3}(?:\.\d{1,3}){3})\b`)
	mailAddress = regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)

	suspect   = regexp.MustCompile(`[^\s"'\x60]{6,}`)
	hexString = regexp.MustCompile(`(?i)^[0-9a-f]{16,}$`)
	encoded   = regexp.MustCompile(`^[A-Za-z0-9+/_-]{16,}={0,2}$`)
	dated     = regexp.MustCompile(`^\d{4}-\d\d(?:-\d\d)?(?:T[\d:.]+Z?)?$|^[yMdHhmsfT:./_-]+$|%[a-zA-Z]`)
	standard  = regexp.MustCompile(`(?i)^(?:utf|iso|windows|cp|sha|md|aes|rsa|tls|ssl|http|ipv|rfc|base|x)[-_]?v?\d+(?:[-_.]\d+)*(?:sum)?$`)
)

// Words that stand where a secret could, and are none.
var notSecret = strings.Fields(`true false null none nil undefined not in is and or if for the a an as to of on at so
	required needed missing wrong invalid empty incorrect expired never no yes set given stored kept unknown different
	bearer basic digest ntlm negotiate kerberos oauth oauth2 await new lambda function return string str int bool any
	object convertto-securestring new-object get-credential read-host help dest action type default`)

// code says that a bare word on the right of "=" is a name, as in Python, and not a text, as in Bash.
func (s *search) code() bool {
	return s.lang == "Python" || s.lang == "JavaScript" || s.lang == "PowerShell"
}

// region is the string or comment that holds i.
func (s *search) region(i int) (span, bool) {
	n, _ := slices.BinarySearchFunc(s.regions, i, func(r span, i int) int {
		if r.end <= i {
			return -1
		}
		return 1
	})
	if n < len(s.regions) && s.regions[n].start <= i {
		return s.regions[n], true
	}
	return span{}, false
}

func (s *search) quoted(v span) bool {
	return v.start > 0 && strings.IndexByte(quotes, s.text[v.start-1]) >= 0
}

// options are the switches of a command with the place where their value starts.
func (s *search) options() [][]int {
	var out [][]int
	for _, m := range optionStart.FindAllStringSubmatchIndex(s.text, -1) {
		if gap := optionGap.FindString(s.text[m[1]:]); gap != "" {
			m[1] += len(gap)
			out = append(out, m)
		}
	}
	return out
}

// value reads one value: what is between quotes, or a bare word. The second result is where the
// text goes on.
func (s *search) value(i int) (span, int) {
	t := s.text
	if i >= len(t) {
		return span{len(t), len(t)}, len(t)
	}
	if match := prefix.FindString(t[i:]); match != "" {
		i += len(match) - 1
	}
	if strings.IndexByte(quotes, t[i]) >= 0 {
		delim := t[i : i+1]
		if strings.HasPrefix(t[i:], strings.Repeat(delim, 3)) {
			delim = strings.Repeat(delim, 3)
		}
		i += len(delim)
		for j := i; j < len(t); j++ {
			if strings.HasPrefix(t[j:], delim) {
				if len(delim) == 1 && strings.HasPrefix(t[j+1:], delim) {
					j++
					continue
				}
				return span{i, j}, j + len(delim)
			}
			if (t[j] == '\\' || t[j] == '\x60') && j+1 < len(t) {
				j++
			}
		}
		return span{i, len(t)}, len(t)
	}
	// Inside a string or a comment a word goes on to the next space, so that no part of it stays.
	stop := " \t\r\n\"';,)]}"
	if r, ok := s.region(i); ok && r.start < i {
		stop = " \t\r\n\"';&<>"
	} else if !s.code() {
		stop = " \t\r\n\"';|&)"
	}
	end := len(t)
	if n := strings.IndexAny(t[i:], stop); n >= 0 {
		end = i + n
	}
	return span{i, end}, end
}

func (s *search) resolve(v span) []span {
	x := s.text[v.start:v.end]
	if s.quoted(v) && !strings.HasPrefix(x, "$") && !strings.HasPrefix(x, "%") {
		return []span{v}
	}
	for range 5 {
		defs := s.vars[strings.ToLower(strings.Trim(strings.TrimPrefix(x, "$"), "{}%"))]
		if len(defs) == 0 || slices.Contains(defs, v) {
			break
		}
		if len(defs) > 1 || s.quoted(defs[0]) {
			return defs
		}
		v = defs[0]
		x = s.text[v.start:v.end]
	}
	return []span{v}
}

// standsFor says that a bare word is the name of a text written elsewhere in the script.
func (s *search) standsFor(v span) bool {
	defs := s.resolve(v)
	return len(defs) > 1 || defs[0] != v
}

// none says that the text holds no secret by itself: a word of the language, or the name of
// something that is filled in when the script runs.
func (s *search) none(v span) bool {
	x := s.text[v.start:v.end]
	if len(x) > longest {
		return false
	}
	if slices.Contains(notSecret, strings.ToLower(x)) {
		return !s.quoted(v) || x == "" || strings.EqualFold(x, "null") || strings.EqualFold(x, "none")
	}
	if strings.IndexFunc(x, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
		return !s.quoted(v) || len(x) < 4
	}
	// "$x" is a name in Bash and PowerShell, and only a text in Python and JavaScript.
	if s.quoted(v) && s.text[v.start-1] == '\'' || (s.lang == "Python" || s.lang == "JavaScript") && strings.HasPrefix(x, "$") && !strings.HasPrefix(x, "${") {
		return strings.HasPrefix(x, "{") && reference.MatchString(x)
	}
	return reference.MatchString(x)
}

func (s *search) secret(v span, kind string) { s.hide(v, kind, true) }

func (s *search) hide(v span, kind string, sure bool) {
	// What a name stands for is hidden once, however often the name is used.
	if name := s.text[v.start:v.end]; len(name) < 200 && len(s.vars[strings.ToLower(strings.Trim(strings.TrimPrefix(name, "$"), "{}%"))]) > 0 {
		key := kind + " " + strings.ToLower(name)
		if s.quoted(v) {
			key += " text"
		}
		if !s.quoted(v) || name[0] == '$' || name[0] == '%' {
			if s.resolved[key] {
				return
			}
			s.resolved[key] = true
		}
	}
	for _, d := range s.resolve(v) {
		if d.start >= d.end || s.none(d) || !s.quoted(d) && strings.HasPrefix(s.text[d.start:d.end], "$") {
			continue
		}
		if _, inside := s.region(d.start); d != v && !inside && s.code() && identifier.MatchString(s.text[d.start:d.end]) {
			continue // the name of something filled in when the script runs
		}
		s.mark(d.start, d.end, kind, sure, true)
	}
}

// chain hides a text and those joined to it, as in 'one' + 'two'.
func (s *search) chain(i int, kind string) {
	for i < len(s.text) {
		v, next := s.value(i)
		if name := strings.TrimRight(s.text[v.start:v.end], ",)]}"); v.start == i && identifier.MatchString(name) && !s.standsFor(span{v.start, v.start + len(name)}) {
			break
		}
		s.secret(v, kind)
		if v.start == v.end && next == i {
			break
		}
		join := chained.FindString(s.text[next:])
		rest := s.text[next+len(join):]
		if join == "" {
			rest = strings.TrimLeft(rest, " \t")
			// Two texts in a row are one text in Python.
			if s.lang != "Python" || rest == "" || strings.IndexByte("\"'", rest[0]) < 0 {
				break
			}
		}
		i = len(s.text) - len(rest)
	}
}

// expression is the rest of a statement from i on, over several lines while a bracket is open.
func (s *search) expression(i int) span {
	depth := 0
	t := s.text
	limit := min(len(t), i+stretch)
	for j := i; j < limit; j++ {
		switch c := t[j]; c {
		case '"', '\'', '\x60':
			if c == '\x60' && s.lang == "PowerShell" {
				j++
				continue
			}
			if _, next := s.value(j); next > j {
				j = next - 1
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth < 0 {
				return span{i, j}
			}
		case '\n', ';', ',':
			if depth == 0 {
				return span{i, j}
			}
		}
	}
	return span{i, limit}
}

// written hides the texts written out in an expression, such as password = str("...").
func (s *search) written(e span, kind string) {
	for i := e.start; i < e.end; i++ {
		if strings.IndexByte(quotes, s.text[i]) < 0 || s.text[i] == '\x60' && s.lang == "PowerShell" {
			continue
		}
		if end := s.read[i]; end > 0 {
			i = end - 1
			continue
		}
		v, next := s.value(i)
		s.read[i] = max(next, i+1)
		x := s.text[v.start:v.end]
		if len(x) > longest {
			s.hide(v, kind, false)
			break
		}
		if !asksFor.MatchString(s.text[max(e.start-1, i-60):i]) && !pathRE.MatchString(x) &&
			!(identifier.MatchString(x) && secretname.ClassOf(x) == secretname.Secret) && !named.MatchString(x) {
			s.hide(v, kind, false)
		}
		i = max(i, next-1)
	}
}

// given hides the value of a name that says it is secret.
func (s *search) given(i int, name string, class secretname.Class, op string) {
	t := s.text
	for i < len(t) && (t[i] == ' ' || t[i] == '\t') {
		i++
	}
	if i >= len(t) {
		return
	}
	if i < s.past {
		return // a part of a value that is hidden already
	}
	kind := secretname.KindOf(name)
	if t[i] == '\n' {
		// A value may be on the next line of a list of settings. Code after "if password:" is none.
		n := i + len(t[i:]) - len(strings.TrimLeft(t[i:], " \t\r\n"))
		if n >= len(t) || op == "=" || strings.IndexByte("\"'", t[n]) < 0 {
			return
		}
		i = n
	}
	if r, ok := s.region(i); ok && r.end == i+1 && r.start < i {
		return // "Password: " asks for one
	}
	v, next := s.value(i)
	x := t[v.start:v.end]
	if len(x) > longest {
		s.secret(v, kind)
		s.past = v.end
		return
	}
	if s.quoted(v) && v.start > i {
		if s.begun[v.start] {
			return
		}
		s.begun[v.start] = true
		if class == secretname.SignIn {
			lone := strings.EqualFold(name, "key") || strings.HasSuffix(strings.ToLower(name), "key")
			if lone && !suspicious(x) && len(x) < 16 || strings.ContainsAny(x, " ") && !strings.Contains(x, ":") {
				return
			}
			if scheme.MatchString(t[v.start-1 : v.end]) {
				return
			}
		}
		s.chain(i, kind)
		if x == "" && next < len(t) && t[next] == '.' {
			s.written(s.expression(i), kind)
		}
		return
	}
	r, inside := s.region(i)
	inside = inside && r.start < i
	if op == "=>" {
		return // an arrow function, or a name that is not written out
	}
	if class == secretname.SignIn {
		header := strings.HasPrefix(strings.ToLower(name), "auth") || strings.HasPrefix(strings.ToLower(name), "cookie")
		if inside && header && op == ":" {
			if !scheme.MatchString(" " + x + " ") {
				s.hide(v, kind, true)
			}
		} else if t[i] == '(' && !inside {
			s.arguments(i+1, true)
		}
		return
	}
	switch {
	case x == "" || x[0] == '-' && len(x) > 1 && unicode.IsLetter(rune(x[1])) && !inside && s.code() || strings.IndexByte("([{@$<", x[0]) >= 0 && !inside && (s.code() || x[0] == '(' || x[0] == '$'):
		if !inside {
			if x != "" && x[0] == '$' {
				s.secret(v, kind)
			}
			s.written(s.expression(i), kind)
		}
	case !inside && (strings.ContainsAny(x, "([") || next < len(t) && t[next] == '(' || cmdlet.MatchString(x) && s.lang == "PowerShell"),
		!inside && s.code() && identifier.MatchString(x) && (op != "=" || t[i-1] == ' ' || next < len(t) && strings.IndexByte(",)", t[next]) >= 0),
		!inside && s.code() && slices.Contains(notSecret, strings.ToLower(x)):
		if s.standsFor(v) {
			s.secret(v, kind)
		}
		s.written(s.expression(i), kind)
	case member.MatchString(x) && secretname.ClassOf(x[strings.LastIndexByte(x, '.')+1:]) == secretname.Secret:
	case strings.HasPrefix(x, "-") && op == "":
	default:
		s.secret(v, kind)
	}
}

// arguments reads what is given to a call that signs in: the last text is the password, and the
// others are the login or the server.
func (s *search) arguments(i int, sure bool) {
	type arg struct {
		value span
		text  bool
	}
	var args []arg
	apart := false // the password has a name of its own, as in login("me", password="...")
	for i < len(s.text) && len(args) < 20 {
		for i < len(s.text) && strings.IndexByte(" \t\r\n", s.text[i]) >= 0 {
			i++
		}
		e := s.expression(i)
		if e.start == e.end {
			break
		}
		if m := named.FindStringSubmatch(s.text[e.start:e.end]); m != nil {
			apart = apart || secretname.ClassOf(m[1]) == secretname.Secret
		} else {
			v, next := s.value(e.start)
			x := s.text[v.start:v.end]
			a := arg{value: v, text: v.start > e.start && s.quoted(v) && next <= e.end}
			if !a.text && identifier.MatchString(x) && v.end >= e.start+len(strings.TrimRight(s.text[e.start:e.end], " \t\r\n")) {
				for _, d := range s.resolve(v) {
					a.text = a.text || d != v && !cmdlet.MatchString(s.text[d.start:d.end])
				}
			}
			if a.text || !number.MatchString(x) && !strings.HasPrefix(x, "(") {
				args = append(args, a)
			}
		}
		i = e.end
		if i >= len(s.text) || s.text[i] != ',' {
			break
		}
		i++
	}
	for n, a := range args {
		if !a.text {
			continue
		}
		x := s.text[a.value.start:a.value.end]
		host := hostRE.FindString(x) == x || strings.EqualFold(x, "localhost") || strings.Contains(x, "://")
		switch {
		case !apart && n == len(args)-1 && (n > 0 || sure && !host):
			s.secret(a.value, "password")
		case host:
			if hostOnly.MatchString(x) && !strings.EqualFold(x, "localhost") {
				s.markHost(a.value)
			}
		case apart || (n > 0 || len(args) > 1) && (sure || args[len(args)-1].text):
			s.secret(a.value, "login")
		}
	}
}

func (s *search) unquote(a, b int) span {
	if b-a > 1 && strings.IndexByte("\"'", s.text[a]) >= 0 && s.text[b-1] == s.text[a] {
		return span{a + 1, b - 1}
	}
	return span{a, b}
}

func (s *search) assignments() {
	t := s.text
	matches := assignment.FindAllStringSubmatchIndex(t, -1)
	matches = slices.DeleteFunc(matches, func(m []int) bool {
		// "==" compares and "::" names a member.
		op := t[m[4]:m[5]]
		return m[1] < len(t) && (op == "=" && (t[m[1]] == '=' || t[m[1]] == '~') || op == ":" && t[m[1]] == ':') || promptFor.MatchString(t[max(0, m[0]-6):m[0]])
	})
	for _, m := range matches {
		if !strings.Contains(t[m[4]:m[5]], "=") {
			continue
		}
		name := strings.ToLower(t[m[2]:m[3]])
		i := m[1]
		for i < len(t) && (t[i] == ' ' || t[i] == '\t') {
			i++
		}
		for {
			v, next := s.value(i)
			x := t[v.start:v.end]
			if s.quoted(v) || x != "" && !strings.ContainsAny(x, "([{") && !(next < len(t) && t[next] == '(') && !(s.lang == "PowerShell" && cmdlet.MatchString(x)) {
				s.vars[name] = append(s.vars[name], v)
			}
			join := chained.FindString(t[next:])
			if join == "" || !s.quoted(v) {
				break
			}
			i = next + len(join)
		}
	}
	for _, m := range matches {
		name, op := t[m[2]:m[3]], t[m[4]:m[5]]
		if class := secretname.ClassOf(name); class != secretname.Plain {
			// "set PASS=two words" goes on to the end of the line.
			if class == secretname.Secret && op == "=" && setLine.MatchString(t[max(0, m[2]-40):m[2]]) {
				end := m[1] + len(t[m[1]:])
				if n := strings.IndexAny(t[m[1]:], "\r\n&"); n >= 0 {
					end = m[1] + n
				}
				x := strings.TrimRight(t[m[1]:end], " \t\"")
				s.secret(span{m[1], m[1] + len(x)}, secretname.KindOf(name))
				continue
			}
			s.given(m[1], name, class, op)
		}
		switch strings.ToLower(name) {
		case "server", "host", "hostname", "data_source":
			v, _ := s.value(m[1] + len(t[m[1]:]) - len(strings.TrimLeft(t[m[1]:], " \t")))
			if s.quoted(v) || !s.code() || strings.Contains(t[v.start:v.end], ".") {
				s.markHost(v)
			}
		}
	}
}

// signIns looks for passwords, keys and tokens in the raw text. The language only settles whether
// a bare word is a name or a text.
func (s *search) signIns() {
	t := s.text
	for _, d := range masking.SecretSpans(t) {
		s.mark(d[0], d[1], "key", true, true)
	}
	for _, d := range s.options() {
		name := t[d[2]:d[3]]
		if secretname.ClassOf(name) != secretname.Secret || d[1] >= len(t) {
			continue
		}
		v, _ := s.value(d[1])
		if v.start == d[1] && strings.IndexByte(quotes, t[d[3]]) >= 0 && !s.standsFor(v) {
			continue // a list of arguments in code: the next one is not a text
		}
		if v.start == d[1] && strings.HasPrefix(t[v.start:v.end], "-") {
			continue
		}
		if t[d[1]] == '(' {
			s.written(s.expression(d[1]), secretname.KindOf(name))
			continue
		}
		s.secret(v, secretname.KindOf(name))
	}
	for _, m := range compared.FindAllStringSubmatchIndex(t, -1) {
		if name := t[m[2]:m[3]]; secretname.ClassOf(name) == secretname.Secret && m[1] < len(t) {
			if v, _ := s.value(m[1]); s.quoted(v) && v.start > m[1] || strings.HasSuffix(strings.TrimSpace(t[m[0]:m[1]]), "<<<") {
				s.secret(v, secretname.KindOf(name))
			}
		}
	}
	for _, m := range inComment.FindAllStringSubmatchIndex(t, -1) {
		if _, inside := s.region(m[0]); inside && secretname.ClassOf(t[m[2]:m[3]]) == secretname.Secret {
			v, _ := s.value(m[1])
			s.secret(v, secretname.KindOf(t[m[2]:m[3]]))
		}
	}
	for _, m := range keyValue.FindAllStringSubmatchIndex(t, -1) {
		if name := t[m[2]:m[3]]; secretname.ClassOf(name) != secretname.Plain && !strings.HasPrefix(name, "-") && m[1] < len(t) {
			if v, _ := s.value(m[1]); s.quoted(v) && v.start > m[1] && !scheme.MatchString(t[v.start-1:v.end]) && !strings.Contains(t[v.start:v.end], " ") {
				s.secret(v, secretname.KindOf(name))
			}
		}
	}
	for _, rule := range []*regexp.Regexp{element, attributes, parameter, defaulted} {
		for _, m := range rule.FindAllStringSubmatchIndex(t, -1) {
			if name := t[m[2]:m[3]]; secretname.ClassOf(name) == secretname.Secret || rule == parameter && secretname.ClassOf(name) == secretname.SignIn && !strings.HasSuffix(strings.ToLower(name), "key") {
				s.secret(span{m[4], m[5]}, secretname.KindOf(name))
			}
		}
	}
	for _, m := range scheme.FindAllStringSubmatchIndex(t, -1) {
		word := strings.ToLower(t[m[4]:m[5]])
		if _, inside := s.region(m[4]); word != "bearer" && (m[2] == m[3] || strings.TrimSpace(t[m[2]:m[3]]) == "" || !inside) {
			continue // "the token has expired"
		}
		if v, _ := s.value(m[1]); m[1] < len(t) {
			if strings.IndexByte(quotes, t[m[1]]) >= 0 {
				// "Bearer " + "..."
				if join := chained.FindString(t[m[1]+1:]); join != "" {
					s.chain(m[1]+1+len(join), "key")
				}
				continue
			}
			s.secret(v, "key")
		}
	}
	for _, m := range sqlSecret.FindAllStringIndex(t, -1) {
		if r, ok := s.region(m[1] - 1); ok && r.end == m[1] {
			continue // the quote ends the word "password"
		}
		if v, _ := s.value(m[1] - 1); v.end > v.start && !asksFor.MatchString(t[max(0, m[0]-20):m[1]-1]) && v.end-v.start < 200 {
			s.secret(v, "password")
		}
	}
	for _, m := range inserted.FindAllStringSubmatchIndex(t, -1) {
		if slices.ContainsFunc(strings.Split(t[m[2]:m[3]], ","), func(c string) bool { return secretname.ClassOf(c) == secretname.Secret }) {
			end := min(len(t), m[1]+longest)
			if n := strings.IndexByte(t[m[1]:end], ';'); n >= 0 {
				end = m[1] + n
			}
			for _, d := range literal.FindAllStringIndex(t[m[1]:end], -1) {
				s.hide(span{m[1] + d[0] + 1, m[1] + d[1] - 1}, "password", false)
			}
		}
	}
	for _, m := range secure.FindAllStringIndex(t, -1) {
		if m[1] < len(t) && strings.IndexByte("|)-\r\n", t[m[1]]) < 0 {
			s.chain(m[1], "password")
			if v, _ := s.value(m[1]); v.start == m[1] {
				s.secret(v, "password")
			}
		}
	}
	for _, m := range piped.FindAllStringSubmatchIndex(t, -1) {
		s.secret(s.unquote(m[2], m[3]), "password")
	}
	for _, rule := range []*regexp.Regexp{urlUserPass, userPass, smbUser, changeUser} {
		for _, m := range rule.FindAllStringSubmatchIndex(t, -1) {
			for i := 2; i < len(m); i += 4 {
				if m[i] >= 0 {
					s.secret(span{m[i], m[i+1]}, "login")
					s.secret(span{m[i+2], m[i+3]}, "password")
				}
			}
		}
	}
	for _, rule := range commands {
		for _, m := range rule.FindAllStringSubmatchIndex(t, -1) {
			if v := s.unquote(m[2], m[3]); !s.quoted(v) || t[m[2]] == '"' || t[m[2]] == '\'' || t[m[2]-1] == '"' {
				s.secret(v, "password")
			}
		}
	}
	for _, m := range runAs.FindAllStringSubmatchIndex(t, -1) {
		s.secret(s.unquote(m[2], m[3]), "login")
	}
	for _, m := range call.FindAllStringSubmatchIndex(t, -1) {
		before := strings.TrimRight(t[max(0, m[0]-10):m[0]], " ")
		if strings.HasSuffix(before, "def") || strings.HasSuffix(before, "function") {
			continue
		}
		if m[2] < m[3] && strings.IndexByte(".:]", t[m[3]-1]) < 0 {
			continue // "disconnect(", "author("
		}
		name := strings.ToLower(t[m[4]:m[5]])
		weak := strings.HasPrefix(name, "connect") || strings.HasPrefix(name, "bind") || strings.HasPrefix(name, "credential") || name == "directoryentry"
		s.arguments(m[1], !weak)
	}
	for _, m := range newObject.FindAllStringSubmatchIndex(t, -1) {
		s.arguments(m[2], true)
	}
}

// logins hides who signs in, where that is written beside a password.
func (s *search) logins() {
	near := map[int]bool{}
	for _, h := range s.hits {
		if h.signin && h.sure {
			for n := range 7 {
				near[s.line(h.start)+n-3] = true
			}
		}
	}
	for _, m := range assignment.FindAllStringSubmatchIndex(s.text, -1) {
		if !loginName.MatchString(s.text[m[2]:m[3]]) || !near[s.line(m[2])] {
			continue
		}
		i := m[1]
		for i < len(s.text) && (s.text[i] == ' ' || s.text[i] == '\t') {
			i++
		}
		if v, _ := s.value(i); i < len(s.text) && (s.quoted(v) && v.start > i || !s.code()) && v.end-v.start < 200 && !strings.Contains(s.text[v.start:v.end], " ") {
			s.secret(v, "login")
		}
	}
}

func (s *search) find() {
	t := s.text
	s.signIns()
	s.logins()
	for _, d := range guid.FindAllStringIndex(t, -1) {
		s.mark(d[0], d[1], "number", true, false)
	}
	for _, d := range dn.FindAllStringIndex(t, -1) {
		s.mark(d[0], d[1], "folder", true, false)
	}
	for _, d := range pathRE.FindAllStringSubmatchIndex(t, -1) {
		n := 2
		for d[n] < 0 {
			n += 2
		}
		a, b := d[n], d[n+1]
		x := t[a:b]
		if strings.HasPrefix(x, "//") && strings.IndexByte(x[2:], '/') < 1 || b < len(t) && t[b] == '(' {
			continue
		}
		if a == 0 || strings.IndexByte("'\"", t[a-1]) < 0 {
			// "/user:me", "/add" and "/p" are switches of a command in Windows.
			if x[0] == '/' && strings.Count(x, "/") == 1 && (s.lang == "Batch" || s.lang == "PowerShell" || len(x) < 3) {
				continue
			}
			if _, inside := s.region(a); !inside && (s.lang == "Python" || s.lang == "JavaScript" || s.lang == "SQL") {
				continue
			}
		} else if x[0] == '/' && strings.HasSuffix(strings.TrimRight(t[max(0, a-10):a-1], " \t"), "+") {
			continue // the end of a web address, as in url + "/users"
		}
		if len(strings.Trim(x, "./\\~")) == 0 {
			continue
		}
		k := "file"
		if !strings.Contains(x, ".") {
			k = "folder"
		}
		s.mark(a, b, k, true, false)
	}
	for _, d := range hostRE.FindAllStringSubmatchIndex(t, -1) {
		x := t[d[2]:d[3]]
		if d[3] < len(t) && t[d[3]] == '(' || pathRE.MatchString(x) || strings.HasPrefix(x, "127.") || x == "0.0.0.0" {
			continue
		}
		if _, inside := s.region(d[2]); !inside && s.code() && (s.lang != "PowerShell" || x != strings.ToLower(x)) {
			continue // "self.server.entries" is code
		}
		s.markHost(span{d[2], d[3]})
	}
	s.Scanner.Places(t, func(a, b int, k string) {
		if k == "person" {
			if _, inside := s.region(a); !inside {
				return
			}
		}
		s.mark(a, b, k, true, false)
	})
	for _, d := range suspect.FindAllStringIndex(t, -1) {
		x := t[d[0]:d[1]]
		_, inside := s.region(d[0])
		if inside && suspicious(x) || random(strings.Trim(x, ",;()[]{}=")) {
			s.mark(d[0], d[1], "key", false, true)
			continue
		}
		// An address can carry its secret as a part of the path.
		for i := 0; i < len(x); {
			n := strings.IndexAny(x[i:], "/?&=:;,()[]{}<>|")
			if n < 0 {
				n = len(x) - i
			}
			if random(x[i : i+n]) {
				s.mark(d[0]+i, d[0]+i+n, "key", false, true)
			}
			i += n + 1
		}
	}
}

// random says that a word looks drawn by a machine, wherever it stands.
func random(x string) bool {
	if hexString.MatchString(x) && strings.ContainsFunc(x, unicode.IsDigit) && !guid.MatchString(x) {
		return strings.Trim(x, "0") != ""
	}
	if !encoded.MatchString(x) {
		return false
	}
	digits, lower, upper := 0, 0, 0
	for _, r := range x {
		switch {
		case unicode.IsDigit(r):
			digits++
		case unicode.IsLower(r):
			lower++
		case unicode.IsUpper(r):
			upper++
		}
	}
	return digits >= 2 && upper >= 2 && (lower >= 2 || digits >= 4) && !strings.Contains(x, "//")
}

// suspicious says that a word of a string or a comment may be a password.
func suspicious(x string) bool {
	if hexString.MatchString(x) || encoded.MatchString(x) && (strings.ContainsAny(x, "+=") || strings.ContainsFunc(x, unicode.IsDigit)) && !strings.ContainsAny(x, "/_-") {
		return true
	}
	if strings.HasSuffix(x, ":") || strings.ContainsAny(x, "(){}\\/<>|") || strings.HasPrefix(x, "$") || mailAddress.MatchString(x) || dn.MatchString(x) || guid.MatchString(x) ||
		pathRE.MatchString(x) || strings.Count(x, ".") >= 2 || strings.EqualFold(x, "ctrl+c") || strings.Contains(x, "*:") || dated.MatchString(x) || standard.MatchString(x) || strings.HasPrefix(x, "--") {
		return false
	}
	digits, letter, symbol := 0, false, false
	first, _ := utf8.DecodeRuneInString(x)
	for i, r := range x {
		switch {
		case unicode.IsDigit(r):
			digits++
		case unicode.IsLetter(r):
			letter = true
		case strings.ContainsRune("!@#$%^*~?", r):
			// "Done!" and "#sales" are words.
			symbol = symbol || i+1 < len(x) && i > 0
		}
	}
	end := x[len(x)-1]
	return letter && (digits >= 3 || symbol || digits > 0 && (strings.IndexByte("!@#$%^*~?", end) >= 0 || strings.ContainsRune("!@#$%^*~?", first)))
}
