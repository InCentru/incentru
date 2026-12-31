// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"strings"
)

// Rights are what the person behind a request may do in the app, by the rules about who may do what
// (package rules).
type Rights struct {
	// Rules says there are such rules. Without them everybody the app lets in may do everything.
	Rules bool
	// Broken says the rules can't be read, and so nobody may do anything.
	Broken bool
	// Person is the id the rules give the person, or "" for somebody they don't name, and Name is
	// what they call them.
	Person, Name string
	// Manages says the person may change what this machine has: its systems, locks and settings.
	Manages bool
	// Here says this is the person's own computer.
	Here bool
}

// Ruler tells who is behind a request.
type Ruler interface {
	// Who returns ctx for the work of the person behind the request, and what they may do.
	Who(ctx context.Context) (context.Context, Rights)
}

// What a route needs under rules.
const (
	// forAll holds nothing of a system, or keeps to a key of its own.
	forAll = "all"
	// forPerson gives and does only what the person may: the method behind it asks the rules.
	forPerson = "person"
	// forManager changes the machine, or gives what belongs to nobody in particular.
	forManager = "manager"
	// forOwner is for what somebody keeps on their own computer. On a server, where it isn't known
	// whose it is, it is for who manages it.
	forOwner = "owner"
	// forHere is for the person of this computer and nobody else.
	forHere = "here"
	forOwn  = "own"
)

// routeNeeds is what each API route needs under rules. One that isn't here is refused then.
var routeNeeds = map[string]string{
	"GET /api/ai-address": forPerson, "POST /api/ai-address/code": forPerson, "DELETE /api/ai-address/tools/{id}": forPerson,
	"GET /api/doing": forManager, "POST /api/doing/stop": forManager,
	// The app itself.
	"POST /api/session": forAll, "POST /api/link": forAll, "POST /api/stop": forAll,
	"GET /api/app": forAll, "POST /api/app/approve": forPerson, "POST /api/app/shortcuts": forAll,
	"GET /api/me": forAll, "PUT /api/settings/language": forAll, "PUT /api/first-run": forPerson,
	"GET /api/connectors": forAll, "GET /api/connectors/{key}/logo.svg": forAll,
	"GET /api/integrations/{key}/logo": forAll, "GET /api/guides": forAll,

	// This machine as a server, which its own commands ask with the launch key.
	"POST /api/server/pair-code": forAll, "GET /api/server/apps": forAll, "POST /api/server/unpair": forAll,
	"GET /api/server/relay": forAll, "POST /api/server/relay": forAll, "DELETE /api/server/relay": forAll,
	"POST /api/server/rights": forAll, "GET /api/server/routines": forAll,

	// Other servers, which keep to their own rules.
	"GET /api/servers": forAll, "GET /api/servers/nearby": forAll, "POST /api/servers/pair": forAll,
	"DELETE /api/servers/{id}": forAll, "GET /api/servers/set-up": forAll,
	"GET /api/servers/my-setup": forManager, "POST /api/servers/{id}/copy-setup": forManager,

	// Systems and what is known of them.
	"GET /api/overview": forPerson, "GET /api/connections": forPerson, "GET /api/connections/{name}": forPerson,
	"POST /api/connections/{name}/test": forPerson, "POST /api/connections/{name}/sample": forPerson,
	"POST /api/connections": forManager, "PUT /api/connections/{name}": forManager, "DELETE /api/connections/{name}": forManager,
	"GET /api/own-actions": forManager, "POST /api/own-actions": forManager, "POST /api/own-actions/check": forManager, "POST /api/own-actions/save": forManager,
	"DELETE /api/own-actions/{integration}/{key}": forManager, "DELETE /api/own-actions/missing/{id}": forManager,
	"POST /api/own-actions/try": forManager, "POST /api/own-actions/try/{id}/preview": forManager,
	"POST /api/own-actions/try/{id}/run": forManager,
	"POST /api/connections/test":         forManager, "POST /api/sign-in/start": forManager, "POST /api/sign-in/finish": forManager,
	"GET /api/sign-in/{state}": forManager, "POST /api/imports": forManager, "POST /api/recognise": forManager,
	"POST /api/openapi/summary": forManager, "POST /api/email/find": forManager, "POST /api/email/add": forManager,
	"POST /api/sites/read": forManager, "POST /api/sites": forManager,
	"GET /api/integrations": forManager, "POST /api/integrations/install": forManager, "DELETE /api/integrations/{key}": forManager,
	"GET /api/integrations/updates": forManager, "POST /api/integrations/updates": forManager,
	"GET /api/integrations/updates/run": forManager, "DELETE /api/integrations/updates/run": forManager,
	"GET /api/find": forPerson, "GET /api/find/start": forPerson,
	"POST /api/find/ask": forPerson, "GET /api/find/ask/{id}": forPerson, "POST /api/find/ask/{id}/stop": forPerson,
	"GET /api/compare/person/{id}": forPerson, "GET /api/compare/thing/{ref}": forPerson, "POST /api/compare/pairs": forOwner,
	"GET /api/people/{id}": forPerson, "GET /api/things/{ref}": forPerson,
	"POST /api/people/{id}/split": forOwner, "POST /api/people/{id}/same": forOwner,
	"GET /api/index": forPerson, "GET /api/noticed": forPerson,
	"POST /api/index/refresh": forManager, "PUT /api/index/{system}": forManager,
	"GET /api/clients": forPerson, "POST /api/clients": forManager, "PUT /api/clients/{id}": forManager,
	"DELETE /api/clients/{id}": forManager, "PUT /api/clients/{id}/systems": forManager,

	// Tasks, runs and what waits for an OK.
	"GET /api/ready-tasks/{key}": forPerson, "GET /api/tasks": forPerson, "GET /api/actions": forPerson, "GET /api/tasks/{id}": forPerson,
	"GET /api/connections/{name}/actions/{action}": forPerson, "POST /api/tasks/{id}/preview": forPerson,
	"POST /api/tasks/{id}/suggest": forPerson, "POST /api/tasks/{id}/within": forPerson, "POST /api/tasks/run": forPerson,
	"GET /api/task-list": forPerson, "POST /api/routines/{id}/check": forPerson,
	"POST /api/tables/read": forPerson, "POST /api/tasks/leave-out": forPerson, "GET /api/tasks/{id}/brake": forPerson,
	"GET /api/runs": forPerson, "GET /api/runs/{id}": forPerson, "POST /api/runs/{id}/undo": forPerson,
	"DELETE /api/runs/{id}": forPerson, "POST /api/runs/{id}/stop": forPerson, "POST /api/runs/{id}/go-on": forPerson,
	"POST /api/runs/{id}/passwords": forPerson, "GET /api/checks/{key}": forPerson,
	"GET /api/run-things/{id}": forPerson, "GET /api/run-things/{id}/{n}": forPerson, "POST /api/run-things/{id}/result": forPerson,
	"POST /api/lists/read": forPerson, "POST /api/lists": forPerson, "GET /api/lists/{id}": forPerson,
	"POST /api/lists/{id}/run": forPerson, "POST /api/lists/{id}/stop": forPerson, "POST /api/lists/{id}/undo": forPerson,
	"POST /api/lists/{id}/result": forPerson,
	"GET /api/approvals":          forPerson, "GET /api/approvals/{id}": forPerson, "POST /api/approvals/{id}": forPerson,
	"POST /api/approvals/decide": forPerson, "GET /api/approvals/{id}/things/{list}": forPerson,
	"GET /api/approvals/{id}/things/{list}/{n}": forPerson,

	// Tasks people make are files of the machine.
	"GET /api/own-tasks/{id}": forOwner, "POST /api/own-tasks": forOwner, "DELETE /api/own-tasks/{id}": forOwner,
	"POST /api/own-tasks/from-runs": forOwner, "POST /api/own-tasks/{id}/share": forOwner,
	"POST /api/own-tasks/sample": forOwner, "POST /api/own-tasks/open": forOwner,
	"POST /api/own-tasks/draft": forOwner, "POST /api/own-tasks/examples": forOwner, "POST /api/own-tasks/answers": forOwner,
	"POST /api/own-tasks/words": forOwner, "GET /api/own-tasks/words/{id}": forOwner,
	"PUT /api/own-tasks/{id}/messages/{key}": forOwner, "GET /api/own-tasks/{id}/messages/{key}/versions": forOwner,
	"POST /api/own-tasks/{id}/messages/{key}/restore": forOwner,
	"POST /api/messages/look":                         forOwner, "POST /api/messages/test": forOwner,
	"GET /api/messages/waiting": forOwner, "POST /api/messages/waiting/send": forOwner, "POST /api/messages/waiting/drop": forOwner,
	"POST /api/offers":       forOwner,
	"GET /api/written-tasks": forOwner, "GET /api/written-tasks/{id}": forOwner, "DELETE /api/written-tasks/{id}": forOwner,

	// A task beside the script it replaces: its values are kept on the machine.
	"PUT /api/tasks/{id}/beside/night": forOwner, "DELETE /api/tasks/{id}/beside/night": forOwner,
	"GET /api/tasks/{id}/beside": forOwner, "POST /api/tasks/{id}/beside/read": forOwner,
	"POST /api/tasks/{id}/beside/file": forOwner, "POST /api/tasks/{id}/beside/before": forOwner,
	"GET /api/beside/{id}": forOwner, "POST /api/beside/{id}/after": forOwner, "POST /api/beside/{id}/again": forOwner,
	"POST /api/beside/{id}/stop": forOwner, "GET /api/beside/{id}/rows": forOwner, "POST /api/beside/{id}/choice": forOwner,
	"POST /api/beside/{id}/save": forOwner, "DELETE /api/beside/{id}": forOwner,

	// Routines.
	"GET /api/routines": forPerson, "GET /api/routines/ready": forPerson, "GET /api/routines/{id}": forPerson,
	"POST /api/routines": forPerson, "PUT /api/routines/{id}/on": forPerson, "POST /api/routines/{id}/run": forPerson,
	"GET /api/routines/{id}/runs": forPerson, "DELETE /api/routines/{id}": forPerson,
	"GET /api/routine-runs": forPerson, "GET /api/routine-runs/{run}": forPerson, "GET /api/routine-findings": forPerson,
	"POST /api/routine-runs/{run}/seen": forPerson, "POST /api/routine-runs/{run}/reports/{client}/send": forPerson,
	"GET /api/routine-lists/{name}": forOwner, "GET /api/watches": forPerson,
	"GET /api/connections/{name}/watches": forPerson, "PUT /api/connections/{name}/watches/{key}": forManager,
	"GET /api/settings/reach": forManager, "PUT /api/settings/reach": forManager,
	"POST /api/settings/reach/test": forManager, "POST /api/settings/reach/phone": forManager,

	// Who has access, check-ups and copies.
	"POST /api/access": forPerson, "PUT /api/access/main": forManager, "POST /api/access/fine": forManager,
	"GET /api/access/reviews": forOwner, "POST /api/access/reviews": forOwner, "POST /api/access/reviews/{id}": forOwner,
	"PUT /api/access/reviews/{id}/marks": forOwner, "POST /api/access/reviews/{id}/finish": forOwner,
	"PUT /api/access/reviews/{id}/hand": forOwner, "DELETE /api/access/reviews/{id}": forOwner,
	"GET /api/check-ups": forOwner, "POST /api/check-ups": forOwner, "GET /api/check-ups/{id}": forOwner,
	"DELETE /api/check-ups/{id}": forOwner,
	"POST /api/scripts/read":     forOwner, "POST /api/scripts": forOwner, "GET /api/scripts/{id}": forOwner, "DELETE /api/scripts/{id}": forOwner,
	"GET /api/files": forOwner, "POST /api/files": forOwner, "DELETE /api/files/{id}": forOwner,
	"POST /api/files/{id}/column": forOwner, "POST /api/files/{id}/flow": forOwner, "POST /api/files/{id}/save": forOwner,
	"GET /api/copies": forOwner, "POST /api/copies": forOwner, "POST /api/copies/preview": forOwner, "DELETE /api/copies/{id}": forOwner,
	"POST /api/copies/text": forOwner, "POST /api/copies/names-back": forOwner, "POST /api/copies/open": forOwner,
	"GET /api/copies/words": forOwner, "PUT /api/copies/words": forManager,
	"POST /api/app/copy-safe": forOwner, "POST /api/app/names-back": forOwner,

	// AI tools: what was said in a session, with its real values, is for who had it.
	"GET /api/sessions": forOwn, "DELETE /api/sessions": forOwn, "GET /api/sessions/{id}": forOwn,
	"GET /api/sessions/{id}/fields": forOwn, "GET /api/sessions/{id}/chat": forHere, "POST /api/sessions/{id}/text": forOwn,
	"DELETE /api/sessions/{id}": forOwn, "GET /api/ai-job-offer": forHere, "PUT /api/ai-job-offer": forHere,
	"GET /api/oversight": forOwn, "POST /api/oversight/shown": forOwn,
	"GET /api/ai-usage": forOwner, "GET /api/activity": forPerson, "POST /api/activity/new": forManager,
	"PUT /api/reveal": forManager, "PUT /api/reveal/chats": forManager,
	"GET /api/mcp": forOwner, "POST /api/mcp/setup": forManager,

	// Settings and the machine.
	"GET /api/suggestions": forManager, "POST /api/suggestions": forManager, "GET /api/masking": forManager,
	"PUT /api/masking": forManager, "POST /api/masking/preview": forManager, "POST /api/masking/field": forManager,
	"POST /api/masking/each-system": forManager, "GET /api/locks": forManager, "PUT /api/locks": forManager,
	"POST /api/locks/try": forManager, "GET /api/locks/trial": forManager, "PUT /api/locks/trial": forManager,
	"DELETE /api/locks/trial": forManager, "POST /api/locks/trial/turn-on": forManager,
	"GET /api/recommendations": forManager, "PUT /api/recommendations/dismiss": forManager,
	"GET /api/workflows": forManager, "PUT /api/workflows": forManager, "DELETE /api/workflows": forManager,
	"GET /api/local-model": forManager, "PUT /api/local-model": forManager, "GET /api/local-model/setup": forManager,
	"POST /api/local-model/setup": forManager, "DELETE /api/local-model/setup": forManager,
	"POST /api/join": forManager, "POST /api/leave": forManager, "POST /api/recover": forManager, "POST /api/trust": forManager,
	"POST /api/preflight": forManager, "GET /api/node": forManager, "PUT /api/node": forManager, "PUT /api/node/systems": forManager,
	"GET /api/demo": forManager, "POST /api/demo/start": forManager, "POST /api/demo/stop": forManager, "DELETE /api/demo": forManager,
	"GET /api/machine": forManager, "POST /api/machine/check-update": forManager, "PUT /api/machine/update-check": forManager,
	"POST /api/machine/update": forManager, "PUT /api/settings/history": forManager, "PUT /api/pause": forManager,
	"PUT /api/machine/background": forManager, "PUT /api/machine/address": forManager, "GET /api/machine/addresses": forManager,
	"POST /api/machine/address/link": forManager, "DELETE /api/machine/address/sessions": forManager,
	"GET /api/machine/shortcuts": forOwner, "PUT /api/machine/shortcuts": forOwner,
	"GET /api/health": forManager, "POST /api/health/check": forManager, "POST /api/health/fix": forManager,
	"GET /api/health/diagnostics": forManager,
	"GET /api/data":               forManager, "POST /api/data/export": forManager, "POST /api/data/import": forManager,
	"POST /api/data/delete": forManager, "GET /api/data/activity": forManager,
}

// needs returns what the request method path needs under rules, or "" for a route it doesn't know. Of
// two routes that fit, the one with more fixed words counts, as in the server's own choice.
func needs(method, path string) string {
	if strings.HasPrefix(path, "/api/servers/") && innerPath(path) != path {
		return forAll // that server asks its own rules
	}
	got := strings.Split(strings.TrimPrefix(path, "/"), "/")
	need, best := "", -1
	for route, n := range routeNeeds {
		m, pattern, _ := strings.Cut(route, " ")
		if m != method {
			continue
		}
		want := strings.Split(strings.TrimPrefix(pattern, "/"), "/")
		if len(want) != len(got) {
			continue
		}
		fixed := 0
		for i, w := range want {
			switch {
			case w == got[i]:
				fixed++
			case !strings.HasPrefix(w, "{") || got[i] == "" || got[i] == "." || got[i] == "..":
				fixed = -1
			}
			if fixed < 0 {
				break
			}
		}
		if fixed > best {
			need, best = n, fixed
		}
	}
	return need
}

// may reports whether somebody with these rights may use a route with this need.
func (r Rights) may(need string) bool {
	if !r.Rules {
		return true
	}
	switch need {
	case forAll:
		return true
	case forPerson:
		return r.Person != "" || r.Manages
	case forManager:
		return r.Manages
	case forOwner:
		return r.Here || r.Manages
	case forOwn:
		return r.Person != ""
	case forHere:
		return r.Here
	}
	return false
}

type rightsKey struct{}

// rightsOf are the rights of the person behind r.
func rightsOf(r *http.Request) Rights {
	v, _ := r.Context().Value(rightsKey{}).(Rights)
	return v
}

// ruled puts who asks in r's context, and answers r itself when the rules don't let them.
func (s *Server) ruled(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	ruler, ok := s.ops.(Ruler)
	if !ok {
		return r, true
	}
	ctx, rights := ruler.Who(r.Context())
	r = r.WithContext(context.WithValue(ctx, rightsKey{}, rights))
	switch {
	case !isAPI(r.URL.Path) || rights.may(needs(r.Method, r.URL.Path)):
		return r, true
	case rights.Broken:
		fail(w, http.StatusForbidden, "The rules about who may do what can't be read on this machine, so nothing is allowed here until they can.")
	case rights.Person == "":
		fail(w, http.StatusForbidden, "The people who look after incentru have not given you access here yet.")
	default:
		fail(w, http.StatusForbidden, "Only the people who look after incentru can do this.")
	}
	return r, false
}
