// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/ready"
)

// A string literal, in JavaScript or Go double quotes.
const lit = `("(?:[^"\\]|\\.)*")`

var (
	jsOne    = regexp.MustCompile(`\b(?:t|tx|N_)\(\s*` + lit)
	jsPlural = regexp.MustCompile(`\btn\([^"]*?,\s*` + lit + `\s*,\s*` + lit)
	goOne    = regexp.MustCompile(`\bi18n\.Tc?\([^",]+,\s*` + lit)
	goPlural = regexp.MustCompile(`\bi18n\.Nc?\([^",]+,[^",]+,\s*` + lit + `\s*,\s*` + lit)
	goPMsg   = regexp.MustCompile(`\bi18n\.P\([^",]+,\s*` + lit + `\s*,\s*` + lit)
	goProb   = regexp.MustCompile(`\bProblemf\([^",]+,\s*` + lit)
	goFail   = regexp.MustCompile(`\bfail(?:Detail)?\(w,\s*[^",]+,\s*` + lit)
	goMsg    = regexp.MustCompile(`\b(?:i18n\.F|bad)\(\s*` + lit)
	goForm   = regexp.MustCompile(`\br\.problem\((?:fmt\.Sprintf\([^)]*\)|[^,]+),\s*` + lit)
	goSignIn = regexp.MustCompile(`\b(?:failf|byHandf)\(\s*` + lit)

	jsHole = regexp.MustCompile(`\{\w+\}`)
	goVerb = regexp.MustCompile(`%(?:\[\d+\])?[-+# 0]*\d*(?:\.\d+)?[a-zA-Z]`)
)

func unquote(t *testing.T, s string) string {
	t.Helper()
	v, err := strconv.Unquote(strings.ReplaceAll(s, `\'`, `'`))
	if err != nil {
		t.Fatalf("can't read the literal %s: %v", s, err)
	}
	return v
}

// textKeys are the texts the Client shows that a translation must cover, by the file that uses
// each one.
func textKeys(t *testing.T) map[string]string {
	t.Helper()
	keys := map[string]string{}
	sources := uiSources(t)
	for name, text := range webText(t) {
		// web/app is what ui/src becomes, with its names shortened.
		if path.Ext(name) == ".js" && !strings.HasPrefix(name, "web/app/") {
			sources[name] = text
		}
	}
	for name, src := range sources {
		for _, m := range jsOne.FindAllStringSubmatch(src, -1) {
			keys[unquote(t, m[1])] = name
		}
		for _, m := range jsPlural.FindAllStringSubmatch(src, -1) {
			keys[unquote(t, m[2])] = name
		}
	}
	for _, dir := range []string{"../../cmd/incentru", "../../cmd/incentru-tray", ".", "../doing", "../health", "../advice", "../masking", "../aitools", "../agent", "../preview", "../connector", "../tasks", "../offers", "../routines", "../extras", "../mcp", "../checkup", "../when", "../signin", "../recognise", "../mailfind", "../scripts", "../index"} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			src := string(b)
			for _, re := range []*regexp.Regexp{goOne, goProb, goFail, goMsg, goForm, goSignIn} {
				for _, m := range re.FindAllStringSubmatch(src, -1) {
					if k := unquote(t, m[1]); strings.TrimSpace(goVerb.ReplaceAllString(k, "")) != "" {
						keys[k] = f
					}
				}
			}
			for _, re := range []*regexp.Regexp{goPlural, goPMsg} {
				for _, m := range re.FindAllStringSubmatch(src, -1) {
					keys[unquote(t, m[2])] = f
				}
			}
		}
	}
	// So are the texts of the ready-made tasks and of the words.
	set := ready.Bundled()
	own := func(from string, texts ...string) {
		for _, k := range texts {
			if k != "" {
				keys[k] = from
			}
		}
	}
	for _, r := range contract.Recipes() {
		if contract.BuiltIn(r.Key) {
			own("contract/recipes.json", r.Title, r.Description)
			for _, in := range r.Inputs {
				own("contract/recipes.json", in.Label, in.Help)
			}
		}
	}
	for _, k := range set.Keys() {
		if t := set.Task(k); t != nil {
			own("internal/ready/tasks/"+k, t.File.Name, t.File.Description)
			for _, in := range t.File.Inputs {
				own("internal/ready/tasks/"+k, in.Label, in.Help)
			}
		}
	}
	for _, w := range set.Words.Tasks {
		own("contract/words.json", w.Title, w.Description)
		for _, in := range w.Inputs {
			own("contract/words.json", in.Label, in.Help)
		}
	}
	for _, w := range slices.Concat(set.Words.Work, set.Words.Watches) {
		own("contract/words.json", w.Title)
	}
	// So are the ready-made routines.
	for _, r := range set.Routines() {
		for _, k := range []string{r.Name, r.Description} {
			keys[k] = "contract/routines.json"
		}
		for _, in := range r.Inputs {
			for _, k := range []string{in.Label, in.Help} {
				if k != "" {
					keys[k] = "contract/routines.json"
				}
			}
		}
	}
	return keys
}

// holes are a text's placeholders, sorted: {name}s and fmt verbs.
func holes(s string) []string {
	h := jsHole.FindAllString(s, -1)
	for _, v := range goVerb.FindAllString(s, -1) {
		h = append(h, "%"+v[len(v)-1:])
	}
	slices.Sort(h)
	return h
}

func TestEveryTextHasRomanian(t *testing.T) {
	b, ok := i18n.Catalog("ro")
	if !ok {
		t.Fatal("no Romanian catalog")
	}
	var cat map[string]json.RawMessage
	if err := json.Unmarshal(b, &cat); err != nil {
		t.Fatalf("ro.json: %v", err)
	}
	keys := textKeys(t)
	for k, where := range keys {
		if _, ok := cat[k]; !ok {
			t.Errorf("%s: no Romanian for %q", where, k)
		}
	}
	cedilla := regexp.MustCompile(`[şţŞŢ]`)
	for k, raw := range cat {
		if _, ok := keys[k]; !ok {
			t.Errorf("ro.json: %q is not used any more", k)
			continue
		}
		var forms map[string]string
		if err := json.Unmarshal(raw, &forms); err != nil {
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				t.Errorf("ro.json: %q is neither a text nor plural forms", k)
				continue
			}
			forms = map[string]string{"other": s}
		} else {
			for _, f := range []string{"one", "few", "other"} {
				if forms[f] == "" {
					t.Errorf("ro.json: %q has no %q form", k, f)
				}
			}
		}
		for f, v := range forms {
			if !slices.Equal(holes(v), holes(k)) && !(f == "one" && slices.Equal(holes(v), slices.DeleteFunc(holes(k), func(h string) bool { return h == "{n}" }))) {
				t.Errorf("ro.json: %q (%s) has placeholders %v, the English has %v", k, f, holes(v), holes(k))
			}
			if cedilla.MatchString(v) {
				t.Errorf("ro.json: %q uses ş or ţ with a cedilla; Romanian writes ș and ț", k)
			}
			if internalWords.MatchString(v) {
				t.Errorf("ro.json: %q: %q uses a word the Client avoids", k, v)
			}
		}
	}
}

// bareText finds a JavaScript string that reads like a sentence for a person: a capital, a
// word, and more words after it.
var bareText = regexp.MustCompile(`"[A-Z][a-z']+[ ,][^"]*[a-z.?!:…]"`)

// notShown are sentence-like strings in the page code that a person never reads as Client text.
var notShown = []string{`"Home Assistant"`, `"Bearer "`, `"Content-Type"`, `"Accept-Language"`}

func TestPageHasNoBareText(t *testing.T) {
	sources := uiSources(t)
	for name, text := range webText(t) {
		if path.Ext(name) == ".js" && !strings.HasPrefix(name, "web/app/") {
			sources[name] = text
		}
	}
	for name, text := range sources {
		for i, line := range strings.Split(text, "\n") {
			s := strings.TrimSpace(line)
			if strings.HasPrefix(s, "//") || strings.HasPrefix(s, "*") || strings.HasPrefix(s, "/*") {
				continue
			}
			s = jsPlural.ReplaceAllString(s, "")
			s = jsOne.ReplaceAllString(s, "")
			for _, m := range bareText.FindAllString(s, -1) {
				if !slices.Contains(notShown, m) {
					t.Errorf("%s:%d: %s is not translated: wrap it in t()", name, i+1, m)
				}
			}
		}
		if strings.HasSuffix(name, ".svelte") {
			for _, m := range bareMarkup(text) {
				t.Errorf("%s: %q in the markup is not translated: write {t(\"…\")}", name, m)
			}
		}
	}
}

var (
	svelteCode   = regexp.MustCompile(`(?s)<script.*?</script>|<style.*?</style>|<!--.*?-->`)
	readOutAttr  = regexp.MustCompile(`\s(?:aria-label|placeholder|title|alt|label|line)="([^"{]*[A-Za-z][^"{]*)"`)
	svelteTag    = regexp.MustCompile(`(?s)<[^<>]*>`)
	twoLetters   = regexp.MustCompile(`\pL{2,}`)
	stringInCode = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
)

// bareMarkup finds the words a component's markup shows that do not go through t(): text outside
// {…}, and the attributes that are shown or read out.
func bareMarkup(src string) []string {
	src = svelteCode.ReplaceAllString(src, "")
	var out []string
	for _, m := range readOutAttr.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	// What is in {…} is code, with braces of its own.
	src = stringInCode.ReplaceAllString(src, `""`)
	var text strings.Builder
	depth := 0
	for _, r := range src {
		switch {
		case r == '{':
			depth++
		case r == '}':
			depth--
		case depth == 0:
			text.WriteRune(r)
		}
	}
	for _, s := range strings.Split(svelteTag.ReplaceAllString(text.String(), "\n"), "\n") {
		if twoLetters.MatchString(s) {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func TestBareMarkupIsFound(t *testing.T) {
	src := `<script>const a = "x";</script><p class="y" title="Read me">Hello {t("there")} {#if a > 1}<b>{"ok"}</b>{/if}</p>`
	if got := bareMarkup(src); !slices.Equal(got, []string{"Read me", "Hello"}) {
		t.Fatalf("found %q", got)
	}
}

func languageHarness(t *testing.T) *harness {
	h := &harness{t: t, now: time.Now()}
	s, err := Start(Config{Ops: &languageOps{}, Now: func() time.Time { return h.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	h.s, h.host = s, fmt.Sprintf("127.0.0.1:%d", s.port)
	return h
}

func TestLanguageSetting(t *testing.T) {
	h := languageHarness(t)
	auth := bearer(h.session())
	if w := h.do("PUT", "/api/settings/language", `{"language":"ro"}`, auth); w.Code != http.StatusOK {
		t.Fatalf("saving Romanian: %d %s", w.Code, w.Body)
	}
	var me MeView
	json.Unmarshal(h.do("GET", "/api/me", "", auth).Body.Bytes(), &me)
	if me.Language != "ro" {
		t.Fatalf("the language read back is %q", me.Language)
	}
	auth["Accept-Language"] = "ro"
	w := h.do("PUT", "/api/settings/language", `{"language":"xx"}`, auth)
	if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "can't show") {
		t.Fatalf("an unknown language, asked in Romanian: %d %s", w.Code, w.Body)
	}
}

func TestErrorsAreWrittenInTheRequestLanguage(t *testing.T) {
	rec := httptest.NewRecorder()
	failDetail(&langWriter{ResponseWriter: rec, lang: "ro"}, http.StatusBadRequest, "Something went wrong. Try again.", "")
	if !strings.Contains(rec.Body.String(), "Încearcă din nou") {
		t.Fatalf("the error was not translated: %s", rec.Body.String())
	}
	p := Problemf(http.StatusBadRequest, "Something went wrong. Try again.")
	if p.In("ro") == p.Message || p.In("en") != p.Message {
		t.Fatalf("Problem.In: %q / %q", p.In("ro"), p.In("en"))
	}
}

func TestCatalogNeedsNoSession(t *testing.T) {
	h := languageHarness(t)
	if w := h.do("GET", "/i18n/ro.json", "", nil); w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) {
		t.Fatalf("GET /i18n/ro.json: %d", w.Code)
	}
	if w := h.do("GET", "/i18n/xx.json", "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown language: %d", w.Code)
	}
}

type languageOps struct {
	fakeOps
	lang string
}

func (o *languageOps) Language(context.Context) string { return o.lang }
func (o *languageOps) SetLanguage(_ context.Context, l string) error {
	o.lang = l
	return nil
}
