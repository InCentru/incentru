// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// The transforms are a fixed, named set of pure string functions, applied left to right to a
// resolved value. They are the only sanctioned way to reshape a value, so the escaping ones exist
// to keep a flow from building an LDAP filter, a DN, markup or a shell argument by concatenation.
// Each mirrors the Python function of the same name, including its Unicode behaviour.

var bareTransforms = map[string]func(string) string{
	"lower":          pyLower,
	"upper":          pyUpper,
	"capitalize":     pyCapitalize,
	"title":          pyTitle,
	"trim":           pyStrip,
	"first_word":     firstWord,
	"ascii_fold":     asciiFold,
	"format_word":    formatWord,
	"remove_special": removeSpecial,
	"ldap_escape":    ldapEscape,
	"dn_escape":      dnEscape,
	"html_escape":    htmlEscape,
	"shell_escape":   shellQuote,
}

var paramTransforms = map[string]struct {
	check func(args []string) error
	apply func(v string, args []string) string
}{
	"truncate": {
		check: func(args []string) error { _, err := truncateArgs(args); return err },
		apply: func(v string, args []string) string {
			n, _ := truncateArgs(args)
			r := []rune(v)
			if n < len(r) {
				r = r[:n]
			}
			return string(r)
		},
	},
	"substring": {
		check: func(args []string) error { _, _, err := substringArgs(args); return err },
		apply: func(v string, args []string) string {
			start, end, _ := substringArgs(args)
			r := []rune(v)
			if start > len(r) {
				start = len(r)
			}
			if end > len(r) {
				end = len(r)
			}
			return string(r[start:end])
		},
	},
}

// TransformNames lists every transform name, bare and parameterized, sorted. It equals
// `transforms` in contracts/flow_format/transforms.json.
func TransformNames() []string {
	names := make([]string, 0, len(bareTransforms)+len(paramTransforms))
	for n := range bareTransforms {
		names = append(names, n)
	}
	for n := range paramTransforms {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// IsTransform reports whether token is a bare transform name, or a parameterized one whose
// arguments ApplyTransforms would accept.
func IsTransform(token string) bool {
	name, argstr, sep := strings.Cut(token, ":")
	if p, ok := paramTransforms[name]; ok {
		return p.check(paramArgs(sep, argstr)) == nil
	}
	_, ok := bareTransforms[name]
	return !sep && ok
}

// ApplyTransforms applies the named transforms left to right.
func ApplyTransforms(value string, names []string) (string, error) {
	for _, token := range names {
		name, argstr, sep := strings.Cut(token, ":")
		if p, ok := paramTransforms[name]; ok {
			args := paramArgs(sep, argstr)
			if err := p.check(args); err != nil {
				return "", err
			}
			value = p.apply(value, args)
			continue
		}
		f, ok := bareTransforms[name]
		if sep || !ok {
			return "", errorf("unknown transform %s (allowed: %s)", pyRepr(token),
				strings.Join(TransformNames(), ", "))
		}
		value = f(value)
	}
	return value, nil
}

func paramArgs(sep bool, argstr string) []string {
	if !sep {
		return nil
	}
	return strings.Split(argstr, ":")
}

func truncateArgs(args []string) (int, error) {
	if len(args) != 1 {
		return 0, errorf("truncate takes one argument, e.g. truncate:20")
	}
	n, ok := pyInt(args[0])
	if !ok {
		return 0, errorf("truncate length must be an integer, got %s", pyRepr(args[0]))
	}
	if n < 0 {
		return 0, errorf("truncate length must be >= 0")
	}
	return n, nil
}

func substringArgs(args []string) (int, int, error) {
	if len(args) != 2 {
		return 0, 0, errorf("substring takes two arguments, e.g. substring:0:8")
	}
	start, ok1 := pyInt(args[0])
	end, ok2 := pyInt(args[1])
	if !ok1 || !ok2 {
		return 0, 0, errorf("substring start/end must be integers, e.g. substring:0:8")
	}
	if start < 0 || end < 0 || start > end {
		return 0, 0, errorf("substring requires 0 <= start <= end")
	}
	return start, end, nil
}

// pyInt is Python's int(s) for a decimal string: surrounding whitespace, an optional sign, and
// digits with single underscores between them.
func pyInt(s string) (int, bool) {
	s = pyStrip(s)
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	if s == "" || strings.HasPrefix(s, "_") || strings.HasSuffix(s, "_") || strings.Contains(s, "__") {
		return 0, false
	}
	var digits strings.Builder
	for _, r := range s {
		switch {
		case r == '_':
		case unicode.Is(unicode.Nd, r):
			digits.WriteByte(byte('0' + digitValue(r)))
		default:
			return 0, false
		}
	}
	n, err := strconv.Atoi(digits.String())
	if err != nil {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}

// digitValue is the value of a Unicode decimal digit. Nd digits come in contiguous runs made of
// whole 0-9 sequences, so the offset from the start of the run, modulo ten, is the value.
func digitValue(r rune) int {
	start := r
	for unicode.Is(unicode.Nd, start-1) {
		start--
	}
	return int(r-start) % 10
}

// pyIsSpace is Python's str.isspace for one character.
func pyIsSpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

func pyStrip(s string) string { return strings.TrimFunc(s, pyIsSpace) }

func pySplit(s string) []string { return strings.FieldsFunc(s, pyIsSpace) }

// A cases.Caser keeps state, so each call makes its own.
func pyLower(s string) string { return cases.Lower(language.Und).String(s) }
func pyUpper(s string) string { return cases.Upper(language.Und).String(s) }

// pyTitleRune is Python's title-casing of one character, which may expand (ß → Ss, ﬁ → Fi).
func pyTitleRune(r rune) string {
	return cases.Title(language.Und, cases.NoLower).String(string(r))
}

func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r)
}

func pyCapitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return pyTitleRune(r[0]) + pyLower(string(r[1:]))
}

func pyTitle(s string) string {
	var b strings.Builder
	prevCased := false
	for i, r := range s {
		switch {
		case !isCased(r):
			b.WriteRune(r)
			prevCased = false
		case prevCased && r == 'Σ' && !isCased(next(s, i)):
			b.WriteRune('ς') // final sigma
		case prevCased:
			b.WriteString(pyLower(string(r)))
		default:
			b.WriteString(pyTitleRune(r))
			prevCased = true
		}
	}
	return b.String()
}

// next is the character after the one at byte offset i, or 0.
func next(s string, i int) rune {
	_, size := utf8.DecodeRuneInString(s[i:])
	r, _ := utf8.DecodeRuneInString(s[i+size:])
	if r == utf8.RuneError {
		return 0
	}
	return r
}

func firstWord(s string) string {
	parts := pySplit(s)
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}

// stripCombining decomposes s with form and drops combining marks.
func stripCombining(s string, form norm.Form) string {
	var b strings.Builder
	for _, r := range form.String(s) {
		if norm.NFD.PropertiesString(string(r)).CCC() == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func formatWord(s string) string {
	return pyCapitalize(firstWord(stripCombining(s, norm.NFD)))
}

func removeSpecial(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func ldapEscape(s string) string {
	return strings.NewReplacer(`\`, `\5c`, `*`, `\2a`, `(`, `\28`, `)`, `\29`, "\x00", `\00`).Replace(s)
}

func dnEscape(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0:
			b.WriteString(`\00`)
		case strings.ContainsRune(`"+,;<>\`, r):
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	out := b.String()
	if out[0] == '#' || out[0] == ' ' {
		out = `\` + out
	}
	if strings.HasSuffix(out, " ") {
		out = out[:len(out)-1] + `\ `
	}
	return out
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;").Replace(s)
}

// shellQuote is Python's shlex.quote.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		if !(r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_@%+=:,./-", r))) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

var asciiFoldMap = map[rune]string{
	'Æ': "AE", 'æ': "ae", 'Œ': "OE", 'œ': "oe", 'ß': "ss", 'ẞ': "SS", 'Ø': "O", 'ø': "o",
	'Đ': "D", 'đ': "d", 'Ð': "D", 'ð': "d", 'Þ': "TH", 'þ': "th", 'Ł': "L", 'ł': "l",
	'Ħ': "H", 'ħ': "h", 'Ŋ': "N", 'ŋ': "n", 'Ŧ': "T", 'ŧ': "t", 'ı': "i", 'İ': "I",
	'Ŀ': "L", 'ŀ': "l", 'Ə': "E", 'ə': "e", 'Ʒ': "Z", 'ʒ': "z", 'ƒ': "f",
	'’': "'", '‘': "'", '“': `"`, '”': `"`, '–': "-", '—': "-",
	'‑': "-", '…': "...",
}

// ASCIIFold writes s in the closest ASCII letters, such as "Stefan" for "Ștefan". A character
// with no close ASCII letter stays as it is.
func ASCIIFold(s string) string { return asciiFold(s) }

// asciiFold transliterates to the closest ASCII, replacing rather than deleting: the letters
// decomposition cannot fold come from the map, the rest lose their combining marks under NFKD.
// Characters with no reasonable ASCII equivalent are left as they are.
func asciiFold(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		repl, ok := asciiFoldMap[r]
		if !ok {
			b.WriteRune(r)
			continue
		}
		if len(repl) > 1 && unicode.IsUpper(r) {
			var next rune
			for _, c := range runes[i+1:] {
				if unicode.IsLetter(c) {
					next = c
					break
				}
			}
			if next == 0 || !unicode.IsUpper(next) {
				repl = pyCapitalize(repl)
			}
		}
		b.WriteString(repl)
	}
	return stripCombining(b.String(), norm.NFKD)
}

// ResolutionError is a value that did not resolve: a missing input, variable or step, a bad path,
// a transform on a non-string, an expression error. Its message names references, keys, paths
// and expressions from the configuration, never a value from the run.
type ResolutionError struct{ Msg string }

func (e *ResolutionError) Error() string { return e.Msg }

func errorf(format string, args ...any) error {
	return &ResolutionError{Msg: fmt.Sprintf(format, args...)}
}
