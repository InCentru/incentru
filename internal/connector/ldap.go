// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// LDAP runs directory operations against LDAP and Active Directory. Each call opens a connection,
// binds with the connection's credentials, does one operation and closes.
//
// TLS is verified unless the connection sets tls_validate to "none"; ca_cert trusts a private CA.
// Every DN a write touches must parse and, when the connection has a base_dn, lie at or under it.
// search takes a complete filter: values in it are escaped by the flow (the ldap_escape
// transform), never here.
type LDAP struct {
	// Dial opens a connection; nil uses the network.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// inputOnly stops each action where it would open a connection, after it has checked its
	// input (Precheck).
	inputOnly bool
}

// errInputChecked is what open returns for an inputOnly connector.
var errInputChecked = errors.New("the input is valid")

// NewLDAP returns the LDAP connector with the guarded dialer.
func NewLDAP() LDAP {
	return LDAP{Dial: GuardedDial}
}

func (LDAP) Manifest() Manifest {
	m := ManifestOf(builtinModule("ldap"))
	// The attribute, and the input of add that sets it.
	m.Structure = []string{"objectclass", "object_class"}
	return m
}

// Module is the ldap module.
func (LDAP) Module() *Module { return builtinModule("ldap") }

const (
	// Active Directory userAccountControl ACCOUNTDISABLE.
	uacAccountDisable = 0x2
	// The OpenLDAP ppolicy value that locks an account.
	ppolicyLocked = "000001010000Z"
	discoveryMax  = 2000
)

// cloneSkip are never copied by clone: naming, credentials, server-managed attributes and
// membership back-links. Lower case.
var cloneSkip = map[string]bool{}

func init() {
	for _, a := range strings.Fields(`objectclass dn distinguishedname userpassword unicodepwd
		pwdhistory pwdlastset objectguid objectsid entryuuid entrydn entrycsn creatorsname
		modifiersname createtimestamp modifytimestamp whencreated whenchanged pwdchangedtime
		pwdaccountlockedtime useraccountcontrol badpasswordtime badpwdcount lastlogon logoncount
		memberof primarygroupid`) {
		cloneSkip[a] = true
	}
	for _, a := range strings.Fields(`instancetype objectcategory samaccounttype name usncreated
		usnchanged dscorepropagationdata lastlogoff lastlogontimestamp lockouttime
		iscriticalsystemobject admincount`) {
		cloneSkipAD[a] = true
	}
}

// cloneSkipAD are also never copied on Active Directory: attributes the directory sets itself and
// refuses on an add. Lower case.
var cloneSkipAD = map[string]bool{}

var (
	identityAttrs = set("mail", "sn", "givenname", "cn", "displayname", "samaccountname", "uid",
		"userprincipalname", "useraccountcontrol")
	commonAttrs = set("mail", "sn", "givenname", "cn", "displayname", "samaccountname", "uid",
		"userprincipalname", "useraccountcontrol", "telephonenumber", "mobile", "title",
		"department", "company", "manager", "description", "member", "memberof", "objectclass",
		"ou", "o")
	attrName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)
	scopes   = map[string]int{"base": ldap.ScopeBaseObject, "level": ldap.ScopeSingleLevel,
		"subtree": ldap.ScopeWholeSubtree}
)

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func (l LDAP) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	if err := adRefusal(adPrecheck(call)); err != nil {
		return nil, err
	}
	return l.run(ctx, call)
}

// Precheck finds, without contacting the directory, input a run is refused for: input in the
// wrong shape, a DN outside the write boundary, and values Active Directory does not allow. Each
// action checks its own input, so a dry run and a run refuse the same input in the same words.
func (LDAP) Precheck(call Call) []string {
	_, err := LDAP{inputOnly: true}.run(context.Background(), call)
	if err != nil && !errors.Is(err, errInputChecked) {
		return []string{err.Error()}
	}
	return adPrecheck(call)
}

// run checks call's input and runs it.
func (l LDAP) run(ctx context.Context, call Call) (map[string]any, error) {
	in, conn := call.Input, call.Connection
	switch call.Action {
	case "search":
		return l.search(ctx, conn, in)
	case "add":
		return l.add(ctx, conn, in)
	case "modify":
		return l.modify(ctx, conn, in)
	case "restore":
		return l.restore(ctx, conn, in)
	case "delete":
		return l.del(ctx, conn, in)
	case "move":
		return l.move(ctx, conn, in)
	case "set_password":
		return l.setPassword(ctx, conn, in)
	case "unlock":
		return l.unlock(ctx, conn, in)
	case "enable", "disable":
		return l.setEnabled(ctx, conn, in, call.Action == "enable")
	case "group_add_member", "group_remove_member":
		return l.groupChange(ctx, conn, in, call.Action == "group_add_member")
	case "list_group_members":
		return l.listMembers(ctx, conn, in)
	case "list_user_groups":
		return l.listGroupsOf(ctx, conn, in)
	case "compare_group_members":
		return l.compareMembers(ctx, conn, in)
	case "set_group_members", "change_group_members":
		return l.changeMembers(ctx, conn, in, call.Action == "set_group_members")
	case "restore_group_members":
		return l.restoreMembers(ctx, conn, in)
	case "list_unused_accounts":
		return l.unusedAccounts(ctx, conn, in)
	case "list_passwords_ending":
		return l.passwordsEnding(ctx, conn, in)
	case "list_locked_accounts":
		return l.lockedAccounts(ctx, conn, in)
	case "list_deleted":
		return l.listDeleted(ctx, conn, in)
	case "restore_deleted":
		return l.restoreDeleted(ctx, conn, in)
	case "create_group":
		return l.createGroup(ctx, conn, in)
	case "update_group":
		return l.updateGroup(ctx, conn, in)
	case "delete_group":
		return l.deleteEntry(ctx, conn, in, "group_dn")
	case "create_folder":
		return l.createFolder(ctx, conn, in)
	case "rename_folder", "rename_folder_back":
		return l.renameFolder(ctx, conn, in)
	case "delete_folder":
		return l.deleteEntry(ctx, conn, in, "dn")
	case "put_back":
		return l.putBack(ctx, conn, in)
	case "find_available":
		return l.findAvailable(ctx, conn, in)
	case "clone":
		return l.clone(ctx, conn, in)
	case "create_person":
		return l.createPerson(ctx, conn, in)
	}
	return nil, invalidf("unknown action %q", call.Action)
}

func invalidf(format string, args ...any) *Error {
	e := Errorf(agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, format, args...)
	e.NoSideEffects = true
	return e
}

// --- connection ---------------------------------------------------------------------------------

func ldapAddress(conn map[string]any) (string, bool, error) {
	raw := strings.TrimSpace(str(conn["uri"]))
	useSSL, _ := conn["use_ssl"].(bool)
	if raw == "" {
		return "", false, invalidf("the LDAP connection needs a uri")
	}
	if !strings.Contains(raw, "://") {
		raw = "ldap://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "ldap" && u.Scheme != "ldaps") {
		return "", false, invalidf("the LDAP uri must look like ldap://host:389 or ldaps://host:636")
	}
	secure := useSSL || u.Scheme == "ldaps"
	port := u.Port()
	if port == "" {
		port = "389"
		if secure {
			port = "636"
		}
	}
	return net.JoinHostPort(u.Hostname(), port), secure, nil
}

func ldapTLS(conn map[string]any, host string) (*tls.Config, error) {
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if str(conn["tls_validate"]) == "none" {
		cfg.InsecureSkipVerify = true // an operator's explicit choice, for closed test directories
		return cfg, nil
	}
	if pem := str(conn["ca_cert"]); pem != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(pem)) {
			return nil, invalidf("the connection's ca_cert holds no PEM certificate")
		}
		cfg.RootCAs = pool
	}
	return cfg, nil
}

// open connects and binds.
func (l LDAP) open(ctx context.Context, conn map[string]any) (*ldap.Conn, error) {
	if l.inputOnly {
		return nil, errInputChecked
	}
	bindDN, password := str(conn["bind_dn"]), str(conn["bind_password"])
	if bindDN == "" || password == "" {
		return nil, invalidf("the LDAP connection needs bind_dn and bind_password")
	}
	address, secure, err := ldapAddress(conn)
	if err != nil {
		return nil, err
	}
	host, _, _ := net.SplitHostPort(address)
	tlsConfig, err := ldapTLS(conn, host)
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(num(conn["connect_timeout_s"], 10)) * time.Second
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dial := l.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	raw, err := dial(dctx, "tcp", address)
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE,
			Message: "cannot reach the directory: " + err.Error(), NoSideEffects: true}
	}
	if secure {
		tc := tls.Client(raw, tlsConfig)
		if err := tc.HandshakeContext(dctx); err != nil {
			_ = raw.Close()
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE,
				Message: "TLS with the directory failed: " + err.Error(), NoSideEffects: true}
		}
		raw = tc
	}
	c := ldap.NewConn(raw, secure)
	c.Start()
	c.SetTimeout(ldapTimeout(ctx))
	if on, _ := conn["start_tls"].(bool); on && !secure {
		if err := c.StartTLS(tlsConfig); err != nil {
			_ = c.Close()
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE,
				Message: "StartTLS with the directory failed: " + err.Error(), NoSideEffects: true}
		}
	}
	if err := c.Bind(bindDN, password); err != nil {
		_ = c.Close()
		e := ldapError("bind", err)
		e.NoSideEffects = true
		return nil, e
	}
	return c, nil
}

// ldapError types a directory failure.
func ldapError(what string, err error) *Error {
	code := agentv2.ErrorCode_ERROR_CODE_PERMANENT
	var le *ldap.Error
	if errors.As(err, &le) {
		switch le.ResultCode {
		case ldap.LDAPResultInvalidCredentials, ldap.LDAPResultInsufficientAccessRights,
			ldap.LDAPResultInappropriateAuthentication:
			code = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
		case ldap.LDAPResultConfidentialityRequired, ldap.LDAPResultStrongAuthRequired:
			return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
				Message: fmt.Sprintf("LDAP %s failed: the directory accepts this only over an encrypted "+
					"connection; use an ldaps:// uri or set start_tls", what), Detail: ldapDetail(le)}
		case ldap.LDAPResultConstraintViolation:
			if passwordPolicy(le) {
				return &Error{Code: agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT, NoSideEffects: true,
					Message: fmt.Sprintf("LDAP %s failed: the password does not meet the directory's "+
						"password policy (length, complexity or history)", what), Detail: ldapDetail(le)}
			}
			code = agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT
		case ldap.LDAPResultNoSuchObject:
			code = agentv2.ErrorCode_ERROR_CODE_NOT_FOUND
		case ldap.LDAPResultEntryAlreadyExists, ldap.LDAPResultAttributeOrValueExists:
			code = agentv2.ErrorCode_ERROR_CODE_CONFLICT
		case ldap.LDAPResultBusy, ldap.LDAPResultUnavailable, ldap.LDAPResultServerDown,
			ldap.LDAPResultTimeLimitExceeded, ldap.ErrorNetwork:
			code = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
		case ldap.LDAPResultTimeout:
			code = agentv2.ErrorCode_ERROR_CODE_TIMEOUT
		}
	}
	if le != nil {
		// The result code is the protocol's; the diagnostic and matched DN are the server's text.
		return &Error{Code: code, Message: fmt.Sprintf("LDAP %s failed: LDAP Result Code %d %q", what,
			le.ResultCode, ldap.LDAPResultCodeMap[le.ResultCode]), Detail: ldapDetail(le),
			NoSideEffects: code == agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT}
	}
	return &Error{Code: code, Message: fmt.Sprintf("LDAP %s failed: %v", what, err)}
}

// ldapDetail is the server's diagnostic text and matched DN.
func ldapDetail(le *ldap.Error) string {
	detail := ""
	if le.Err != nil {
		detail = le.Err.Error()
	}
	if le.MatchedDN != "" {
		detail = strings.TrimSpace(detail + "\nmatched DN: " + le.MatchedDN)
	}
	return KeepDetail(detail)
}

// passwordPolicy says whether a constraint violation is a password the directory's policy refuses:
// Active Directory's ERROR_PASSWORD_RESTRICTION (0x52D), or a password policy's own wording.
func passwordPolicy(le *ldap.Error) bool {
	if le.Err == nil {
		return false
	}
	d := strings.ToLower(le.Err.Error())
	return strings.Contains(d, "0000052d") || strings.Contains(d, "check_password_restrictions") ||
		strings.Contains(d, "password")
}

// usable says whether a search returned entries to use: it succeeded, or stopped at a size limit.
func usable(res *ldap.SearchResult, err error) bool {
	if err == nil {
		return res != nil
	}
	return res != nil && (errors.Is(err, ldap.ErrSizeLimitExceeded) ||
		ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded))
}

func isAD(conn map[string]any) bool { return str(conn["directory_type"]) == "active_directory" }

// --- DNs ----------------------------------------------------------------------------------------

func requireDN(in map[string]any, key string) (string, error) {
	dn := str(in[key])
	if dn == "" {
		return "", invalidf("%q is required and must be a non-empty string", key)
	}
	return dn, nil
}

// boundary checks that dn parses and, when the connection has a base_dn, lies at or under it.
func boundary(conn map[string]any, dn, what string) error {
	target, err := ldap.ParseDN(dn)
	if err != nil {
		return invalidf("%s %q is not a valid DN: %v", what, dn, err)
	}
	baseDN := str(conn["base_dn"])
	if baseDN == "" {
		return nil
	}
	base, err := ldap.ParseDN(baseDN)
	if err != nil {
		return invalidf("the connection's base_dn %q is not a valid DN", baseDN)
	}
	if !base.EqualFold(target) && !base.AncestorOfFold(target) {
		return invalidf("%s %q is outside this connection's write boundary (base_dn %q)", what, dn, baseDN)
	}
	return nil
}

func writeDN(conn, in map[string]any, key string) (string, error) {
	dn, err := requireDN(in, key)
	if err != nil {
		return "", err
	}
	return dn, boundary(conn, dn, key)
}

// --- values -------------------------------------------------------------------------------------

func num(v any, def int) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		if n, err := strconv.Atoi(x); err == nil {
			return n
		}
	}
	return def
}

func strings_(v any) ([]string, bool) {
	switch x := v.(type) {
	case nil:
		return nil, true
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
		return out, true
	case []string:
		return x, true
	case string:
		return []string{x}, true
	case float64, bool:
		return []string{fmt.Sprint(x)}, true
	}
	return nil, false
}

// value is an attribute value as JSON: text, or base64 for binary values.
func value(raw []byte) any {
	if utf8.Valid(raw) {
		return string(raw)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// credentialAttrs are never read out of the directory, whatever a search asks for: password hashes
// and their history would otherwise reach the control plane in a step's output. Lower case.
var credentialAttrs = set("userpassword", "2.5.4.35", "unicodepwd", "authpassword", "pwdhistory",
	"ntpwdhistory", "lmpwdhistory", "supplementalcredentials", "dbcspwd", "sambantpassword",
	"sambalmpassword")

// LDAPCredential reports whether an attribute holds a password or its history.
// Options such as ";binary" do not change the type of the attribute.
func LDAPCredential(name string) bool {
	base, _, _ := strings.Cut(name, ";")
	return credentialAttrs[strings.ToLower(base)]
}

func entryJSON(e *ldap.Entry) (map[string]any, map[string]any) {
	attrs := map[string]any{}
	row := map[string]any{"dn": e.DN}
	for _, a := range e.Attributes {
		if LDAPCredential(a.Name) {
			continue
		}
		vals := make([]any, len(a.ByteValues))
		for i, raw := range a.ByteValues {
			vals[i] = value(raw)
		}
		attrs[a.Name] = vals
		if len(vals) == 1 {
			row[a.Name] = vals[0]
		} else {
			row[a.Name] = vals
		}
	}
	return attrs, row
}

func scopeOf(in map[string]any) (int, error) {
	s := str(in["scope"])
	if s == "" {
		s = "subtree"
	}
	scope, ok := scopes[s]
	if !ok {
		return 0, invalidf("invalid scope %q", s)
	}
	return scope, nil
}

// --- actions ------------------------------------------------------------------------------------

func (l LDAP) add(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	classes, ok := strings_(in["object_class"])
	if !ok || len(classes) == 0 {
		return nil, invalidf("'object_class' is required and must be a non-empty list")
	}
	attrs, ok := in["attributes"].(map[string]any)
	if !ok && in["attributes"] != nil {
		return nil, invalidf(`'attributes' must be an object of attribute name to a value or a list of values, such as {"givenName": "Ann", "mail": ["ann@example.org"]}`)
	}
	req := ldap.NewAddRequest(dn, nil)
	req.Attribute("objectClass", classes)
	for _, name := range sortedKeys(attrs) {
		vals, ok := strings_(attrs[name])
		if !ok {
			return nil, invalidf("the value of %q must be text or a list", name)
		}
		if len(vals) > 0 {
			req.Attribute(name, vals)
		}
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err := c.Add(req); err != nil {
		return nil, ldapError("add", err)
	}
	out := map[string]any{"dn": dn, "created": true}
	recordEntry(c, dn, out)
	return out, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// modifyShape says what modify's changes look like.
const modifyShape = `'changes' is required: an object of attribute name to {"op": "replace", "add" or "delete", "values": [...]}, such as {"title": {"op": "replace", "values": ["Engineer"]}}`

func (l LDAP) modify(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	changes, _ := in["changes"].(map[string]any)
	if len(changes) == 0 {
		return nil, invalidf("%s", modifyShape)
	}
	req := ldap.NewModifyRequest(dn, nil)
	names := sortedKeys(changes)
	for _, name := range names {
		spec, _ := changes[name].(map[string]any)
		if spec == nil || spec["op"] == nil {
			return nil, invalidf("the change for %q must be an object with an 'op'. %s", name, modifyShape)
		}
		vals, ok := strings_(spec["values"])
		if !ok {
			return nil, invalidf("'values' for %q must be a list. %s", name, modifyShape)
		}
		switch str(spec["op"]) {
		case "replace":
			req.Replace(name, vals)
		case "add":
			req.Add(name, vals)
		case "delete":
			req.Delete(name, vals)
		default:
			return nil, invalidf("invalid modify op %v for %q: use replace, add or delete", spec["op"], name)
		}
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	before, restorable := readBefore(c, dn, names)
	if err := c.Modify(req); err != nil {
		return nil, ldapError("modify", err)
	}
	out := map[string]any{"dn": dn, "modified": true}
	if before != nil {
		out["before"] = before
		if restorable {
			recordEntry(c, dn, out)
		}
	}
	return out, nil
}

// readBefore reads the attributes a modify changes from the entry, so the answer can show the
// values before the change. Credential attributes are never read. An attribute the entry lacks is
// an empty list. It returns nil when the entry cannot be read; the change goes ahead without it.
func readBefore(c *ldap.Conn, dn string, names []string) (map[string]any, bool) {
	attrs := slices.DeleteFunc(slices.Clone(names), LDAPCredential)
	if len(attrs) == 0 {
		return nil, false
	}
	e := completeEntry(c, dn, attrs...)
	if e == nil {
		return nil, false
	}
	// Binary values are shown as base64. Sending that text back would corrupt them.
	restorable := true
	for _, a := range e.Attributes {
		for _, raw := range a.ByteValues {
			if !utf8.Valid(raw) {
				restorable = false
			}
		}
	}
	got, _ := entryJSON(e)
	out := map[string]any{}
	for _, n := range attrs {
		out[n] = []any{}
		for k, v := range got {
			if strings.EqualFold(k, n) {
				out[n] = v
			}
		}
	}
	return out, restorable
}

func (l LDAP) del(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	var c *ldap.Conn
	if expected, guarded := in["if_unchanged"]; guarded {
		c, err = l.openForUndo(ctx, conn, dn, expected)
	} else {
		c, err = l.open(ctx, conn)
	}
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err := c.Del(ldap.NewDelRequest(dn, nil)); err != nil {
		return nil, ldapError("delete", err)
	}
	return map[string]any{"dn": dn, "deleted": true}, nil
}

// rdnOf is the first RDN of dn, as written.
func rdnOf(dn string) string {
	for i := 0; i < len(dn); i++ {
		switch dn[i] {
		case '\\':
			i++
		case ',':
			return dn[:i]
		}
	}
	return dn
}

func (l LDAP) move(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	parent := strings.TrimSpace(str(in["new_parent_dn"]))
	if parent == "" {
		return nil, invalidf("move requires a new_parent_dn (target container)")
	}
	rdn := rdnOf(dn)
	newDN := rdn + "," + parent
	if err := boundary(conn, newDN, "new_parent_dn"); err != nil {
		return nil, err
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err := c.ModifyDN(ldap.NewModifyDNRequest(dn, rdn, true, parent)); err != nil {
		return nil, ldapError("move", err)
	}
	return map[string]any{"dn": dn, "new_dn": newDN, "moved": true}, nil
}

// adPassword is a password as Active Directory's unicodePwd takes it: quoted, UTF-16LE.
func adPassword(pw string) string {
	units := utf16.Encode([]rune(`"` + pw + `"`))
	b := make([]byte, 2*len(units))
	for i, u := range units {
		b[2*i], b[2*i+1] = byte(u), byte(u>>8)
	}
	return string(b)
}

func (l LDAP) setPassword(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	pw := str(in["password"])
	if pw == "" {
		return nil, invalidf("'password' is required and must be a non-empty string")
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err := setEntryPassword(c, conn, dn, pw); err != nil {
		return nil, err
	}
	return map[string]any{"dn": dn, "ok": true}, nil
}

// setEntryPassword sets the password of the entry dn on an open connection.
func setEntryPassword(c *ldap.Conn, conn map[string]any, dn, pw string) error {
	if isAD(conn) {
		req := ldap.NewModifyRequest(dn, nil)
		req.Replace("unicodePwd", []string{adPassword(pw)})
		if err := c.Modify(req); err != nil {
			e := ldapError("set_password", err)
			// AD sets a password only over an encrypted connection and otherwise answers
			// "unwilling to perform".
			_, secure, _ := ldapAddress(conn)
			startTLS, _ := conn["start_tls"].(bool)
			if ldap.IsErrorWithCode(err, ldap.LDAPResultUnwillingToPerform) && !secure && !startTLS {
				e.Message = "LDAP set_password failed: Active Directory sets passwords only over an " +
					"encrypted connection; use an ldaps:// uri or set start_tls"
				e.NoSideEffects = true
			}
			return e
		}
	} else if _, err := c.PasswordModify(ldap.NewPasswordModifyRequest(dn, "", pw)); err != nil {
		// The password-modify operation honours password policy; without it, replace userPassword.
		req := ldap.NewModifyRequest(dn, nil)
		req.Replace("userPassword", []string{pw})
		if err := c.Modify(req); err != nil {
			return ldapError("set_password", err)
		}
	}
	return nil
}

// LDAPUnlockAttributes are the attributes that show how a directory locks an account, and whether
// it is locked.
func LDAPUnlockAttributes() []string {
	return append(slices.Clone(ipaMarks), dsMark, "krbLoginFailedCount", "accountUnlockTime",
		"passwordRetryCount", "lockoutTime", "pwdAccountLockedTime")
}

func (l LDAP) unlock(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	req := ldap.NewModifyRequest(dn, nil)
	if isAD(conn) {
		req.Replace("lockoutTime", []string{"0"})
	} else {
		e, err := readOne(c, dn, LDAPUnlockAttributes()...)
		if err != nil {
			return nil, err
		}
		has := func(attr string) bool { return e.GetEqualFoldAttributeValue(attr) != "" }
		kerberos := LDAPKerberosAccount(e)
		if kerberos {
			// Every server counts failed sign-ins for itself. The time of the unlock is copied to the
			// others, and they then ignore the failures from before it.
			req.Replace("krbLastAdminUnlock", []string{time.Now().UTC().Format("20060102150405Z")})
			req.Replace("krbLoginFailedCount", []string{"0"})
		}
		switch {
		case has("accountUnlockTime") || has("passwordRetryCount") || !kerberos && (has(dsMark) || saysIs389(c)):
			// A replace without values also succeeds when the attribute isn't there. A delete would
			// fail, and the other one would then stay too.
			req.Replace("accountUnlockTime", nil)
			req.Replace("passwordRetryCount", nil)
		case has("pwdAccountLockedTime") || !kerberos:
			req.Delete("pwdAccountLockedTime", nil)
		}
	}
	if err := c.Modify(req); err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchAttribute) {
		return nil, ldapError("unlock", err)
	}
	return map[string]any{"dn": dn, "ok": true}, nil
}

func (l LDAP) setEnabled(ctx context.Context, conn, in map[string]any, enabled bool) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if isAD(conn) {
		err = setEnabledAD(c, dn, enabled)
	} else {
		err = setEnabledByLock(c, dn, enabled)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"dn": dn, "enabled": enabled}, nil
}

func setEnabledAD(c *ldap.Conn, dn string, enabled bool) error {
	e, err := readOne(c, dn, "userAccountControl")
	if err != nil {
		return err
	}
	current, _ := strconv.Atoi(e.GetAttributeValue("userAccountControl"))
	next := current | uacAccountDisable
	if enabled {
		next = current &^ uacAccountDisable
	}
	req := ldap.NewModifyRequest(dn, nil)
	req.Replace("userAccountControl", []string{strconv.Itoa(next)})
	if err := c.Modify(req); err != nil {
		return ldapError(enableOrDisable(enabled), err)
	}
	return nil
}

// setEnabledByLock turns an account on or off by a lock on its entry: nsAccountLock on 389
// Directory Server and FreeIPA, pwdAccountLockedTime elsewhere.
func setEnabledByLock(c *ldap.Conn, dn string, enabled bool) error {
	e, err := readOne(c, dn, dsMark)
	if err != nil {
		return err
	}
	ds := e.GetEqualFoldAttributeValue(dsMark) != "" || saysIs389(c)
	attr, off := "pwdAccountLockedTime", ppolicyLocked
	if ds {
		attr, off = "nsAccountLock", "true"
	}
	req := ldap.NewModifyRequest(dn, nil)
	if enabled {
		req.Delete(attr, nil)
	} else {
		req.Replace(attr, []string{off})
	}
	err = c.Modify(req)
	if enabled && ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchAttribute) {
		err = nil // not locked
	}
	switch {
	case err != nil && !ds && ldap.IsErrorWithCode(err, ldap.LDAPResultUndefinedAttributeType):
		return Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "this directory does not "+
			"support the standard account-lock attribute 'pwdAccountLockedTime': load slapd's "+
			"ppolicy overlay, or disable accounts another way")
	case err != nil:
		return ldapError(enableOrDisable(enabled), err)
	case !ds || !enabled:
		return nil
	}
	// A role, or the part of the directory the entry is in, can also give it the lock. That one is
	// not on the entry, so it is still there now.
	if e, err = readOne(c, dn, attr); err != nil {
		return err
	}
	if strings.EqualFold(e.GetEqualFoldAttributeValue(attr), "true") {
		return Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "the account is still turned off: a role "+
			"or the place it is in turns it off, not the account's own 'nsAccountLock'. Change its "+
			"roles or move it")
	}
	return nil
}

func enableOrDisable(enabled bool) string {
	if enabled {
		return "enable"
	}
	return "disable"
}

// saysIs389 says whether the directory calls itself 389 Directory Server, as FreeIPA's also does.
// It is for an account that may not read dsMark.
func saysIs389(c *ldap.Conn) bool {
	e := readEntry(c, "", "vendorName")
	return e != nil && strings.EqualFold(e.GetEqualFoldAttributeValue("vendorName"), "389 Project")
}

// readOne reads the requested attributes of the entry dn, and says why when it can't.
func readOne(c ldapReader, dn string, attrs ...string) (*ldap.Entry, error) {
	res, err := c.Search(ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases,
		1, 0, false, "(objectClass=*)", attrs, nil))
	if err != nil {
		return nil, ldapError("read "+strings.Join(attrs, ", "), err)
	}
	if len(res.Entries) == 0 {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "no such entry: %s", dn)
	}
	return res.Entries[0], nil
}

func (l LDAP) groupChange(ctx context.Context, conn, in map[string]any, add bool) (map[string]any, error) {
	group, err := writeDN(conn, in, "group_dn")
	if err != nil {
		return nil, err
	}
	member, err := writeDN(conn, in, "member_dn")
	if err != nil {
		return nil, err
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	attr, as := groupAttr(c, conn, group, member)
	req := ldap.NewModifyRequest(group, nil)
	if add {
		req.Add(attr, []string{as})
	} else {
		req.Delete(attr, []string{as})
	}
	out := map[string]any{"group_dn": group, "member_dn": member, "changed": true}
	if err := c.Modify(req); err != nil {
		// Already a member, or already not one: the end state holds. OpenLDAP answers 20/16,
		// Active Directory 68/53.
		benign := []uint16{ldap.LDAPResultNoSuchAttribute, ldap.LDAPResultUnwillingToPerform}
		if add {
			benign = []uint16{ldap.LDAPResultAttributeOrValueExists, ldap.LDAPResultEntryAlreadyExists}
		}
		// "Unwilling to perform" is also how a directory refuses, as when it is read-only: only the
		// group itself tells the two apart.
		refused := !add && ldap.IsErrorWithCode(err, ldap.LDAPResultUnwillingToPerform) && !notMember(c, group, attr, as)
		if ldap.IsErrorAnyOf(err, benign...) && !refused {
			out["changed"] = false
			return out, nil
		}
		return nil, ldapError("group membership change", err)
	}
	return out, nil
}

// notMember says the group is certain not to list the member as in attr.
func notMember(c ldapReader, group, attr, as string) bool {
	res, err := c.Search(ldap.NewSearchRequest(group, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"("+attr+"="+ldap.EscapeFilter(as)+")", []string{"1.1"}, nil))
	return err == nil && len(res.Entries) == 0
}

func (l LDAP) findAvailable(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	attribute := str(in["attribute"])
	if !attrName.MatchString(attribute) {
		return nil, invalidf("'attribute' must be a valid LDAP attribute name")
	}
	candidate := strings.TrimSpace(str(in["candidate"]))
	if candidate == "" {
		return nil, invalidf("'candidate' is required and must be a non-empty string")
	}
	scope, err := scopeOf(in)
	if err != nil {
		return nil, err
	}
	start := num(in["start"], 2)
	tries := min(max(1, num(in["max_tries"], 100)), 1000)
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	base, err := searchBase(c, conn, in)
	if err != nil {
		return nil, err
	}
	for n := 0; n <= tries; n++ {
		v := candidate
		if n > 0 {
			v = candidate + strconv.Itoa(start+n-1)
		}
		res, err := c.Search(ldap.NewSearchRequest(base, scope, ldap.NeverDerefAliases, 1, 0, false,
			"("+attribute+"="+ldap.EscapeFilter(v)+")", []string{"objectClass"}, nil))
		if !usable(res, err) && !ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
			return nil, ldapError("search", err)
		}
		if res == nil || len(res.Entries) == 0 {
			return map[string]any{"value": v, "attribute": attribute, "tries": n + 1}, nil
		}
	}
	return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_CONFLICT, "no available %s within %d tries from %q",
		attribute, tries, candidate)
}

func (l LDAP) clone(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := requireDN(in, "dn")
	if err != nil {
		return nil, err
	}
	if err := boundary(conn, dn, "dn"); err != nil {
		return nil, err
	}
	newDN, err := writeDN(conn, in, "new_dn")
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(newDN, dn) {
		return nil, invalidf("new_dn must differ from the source dn")
	}
	overrides, ok := in["overrides"].(map[string]any)
	if !ok && in["overrides"] != nil {
		return nil, invalidf("'overrides' must be an object of attribute name to a value or a list of values")
	}
	for name, v := range overrides {
		if _, ok := strings_(v); !ok {
			return nil, invalidf("the override for %q must be text or a list", name)
		}
	}
	skip := map[string]bool{}
	for k := range cloneSkip {
		skip[k] = true
	}
	if isAD(conn) {
		for k := range cloneSkipAD {
			skip[k] = true
		}
	}
	extra, _ := strings_(in["skip_attributes"])
	for _, a := range extra {
		skip[strings.ToLower(a)] = true
	}
	replay := true
	if v, ok := in["replay_memberships"].(bool); ok {
		replay = v
	}

	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	res, err := c.Search(ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0,
		false, "(objectClass=*)", []string{"*"}, nil))
	if err != nil || len(res.Entries) == 0 {
		return nil, Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "no such entry: %s", dn)
	}
	src := res.Entries[0]
	classes := src.GetAttributeValues("objectClass")
	if len(classes) == 0 {
		return nil, invalidf("the source entry has no objectClass")
	}
	attrs := map[string][]string{}
	for _, a := range src.Attributes {
		if !skip[strings.ToLower(a.Name)] {
			vals := make([]string, len(a.ByteValues))
			for i, b := range a.ByteValues {
				vals[i] = string(b)
			}
			attrs[a.Name] = vals
		}
	}
	if name, val, ok := strings.Cut(rdnOf(newDN), "="); ok {
		setFold(attrs, strings.TrimSpace(name), []string{strings.TrimSpace(val)})
	}
	for _, name := range sortedKeys(overrides) {
		vals, _ := strings_(overrides[name])
		setFold(attrs, name, vals)
	}
	if err := adRefusal(adCloneProblems(conn, classes, overrides)); err != nil {
		return nil, err
	}
	req := ldap.NewAddRequest(newDN, nil)
	req.Attribute("objectClass", classes)
	names := make([]string, 0, len(attrs))
	for name := range attrs {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if len(attrs[name]) > 0 {
			req.Attribute(name, attrs[name])
		}
	}
	if err := c.Add(req); err != nil {
		return nil, ldapError("clone add", err)
	}
	replayed := 0
	if base, _ := searchBase(c, conn, in); replay && base != "" {
		groups, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
			500, 0, false, "(member="+ldap.EscapeFilter(dn)+")", []string{"objectClass"}, nil))
		if usable(groups, err) {
			for _, g := range groups.Entries {
				m := ldap.NewModifyRequest(g.DN, nil)
				m.Add("member", []string{newDN})
				if err := c.Modify(m); err == nil || ldap.IsErrorAnyOf(err,
					ldap.LDAPResultAttributeOrValueExists, ldap.LDAPResultEntryAlreadyExists) {
					replayed++
				}
			}
		}
	}
	return map[string]any{"dn": newDN, "created": true, "replayed_memberships": replayed}, nil
}

// setFold sets attrs[name], replacing any key that differs from name only in case.
func setFold(attrs map[string][]string, name string, vals []string) {
	for k := range attrs {
		if strings.EqualFold(k, name) {
			delete(attrs, k)
		}
	}
	attrs[name] = vals
}

// --- test, discover, search ---------------------------------------------------------------------

// Test binds, asks the directory who the connection is, and reports what the account may do and
// how many people, groups and folders it can see. When the connection does not say what type of
// directory it is and the directory does, settings holds the type. Only reads.
func (l LDAP) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	out := map[string]any{"ok": true, "whoami": nil}
	if who, err := c.WhoAmI(nil); err == nil {
		out["whoami"] = who.AuthzID
	}
	checks, counts, capped, ad := ldapChecks(c, conn)
	if ad && str(conn["directory_type"]) == "" {
		out["settings"] = map[string]any{"directory_type": "active_directory"}
	}
	if len(capped) > 0 {
		out["counts_capped"] = capped
	}
	return withChecks(out, checks, counts), nil
}

var (
	schemaName = regexp.MustCompile(`NAME\s+(?:'([^']+)'|\(\s*'([^']+)')`)
	schemaMust = regexp.MustCompile(`MUST\s+(?:\(([^)]*)\)|(\S+))`)
	schemaMay  = regexp.MustCompile(`MAY\s+(?:\(([^)]*)\)|(\S+))`)
)

func schemaList(re *regexp.Regexp, def string) []string {
	m := re.FindStringSubmatch(def)
	if m == nil {
		return []string{}
	}
	raw := m[1] + m[2]
	out := []string{}
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool { return r == '$' || r == ' ' }) {
		if f = strings.Trim(f, "'"); f != "" {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}

func schemaNameOf(def string) string {
	m := schemaName.FindStringSubmatch(def)
	if m == nil {
		return ""
	}
	return m[1] + m[2]
}

// friendlyPath is a container's ou/cn/o values, top-down: "Staff / Users".
func friendlyPath(dn string) string {
	parsed, err := ldap.ParseDN(dn)
	if err != nil {
		return dn
	}
	var parts []string
	for i := len(parsed.RDNs) - 1; i >= 0; i-- {
		for _, a := range parsed.RDNs[i].Attributes {
			if t := strings.ToLower(a.Type); (t == "ou" || t == "cn" || t == "o") && a.Value != "" {
				parts = append(parts, a.Value)
			}
		}
	}
	if len(parts) == 0 {
		return dn
	}
	return strings.Join(parts, " / ")
}

// Discover describes the directory's structure: naming contexts, containers, object classes,
// attributes and which everyday facts it keeps about an account. Never records.
func (l LDAP) Discover(ctx context.Context, conn map[string]any) (map[string]any, error) {
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	root, err := c.Search(ldap.NewSearchRequest("", ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0,
		false, "(objectClass=*)", []string{"namingContexts", "defaultNamingContext", "subschemaSubentry"}, nil))
	if err != nil || len(root.Entries) == 0 {
		return nil, ldapError("read the root DSE", err)
	}
	contexts := root.Entries[0].GetAttributeValues("namingContexts")
	classes, attributes := []any{}, []any{}
	if sub := root.Entries[0].GetAttributeValue("subschemaSubentry"); sub != "" {
		schema, err := c.Search(ldap.NewSearchRequest(sub, ldap.ScopeBaseObject, ldap.NeverDerefAliases,
			1, 0, false, "(objectClass=subschema)", []string{"objectClasses", "attributeTypes"}, nil))
		if err == nil && len(schema.Entries) > 0 {
			defs := schema.Entries[0].GetAttributeValues("objectClasses")
			type oc struct {
				name      string
				must, may []string
			}
			var ocs []oc
			for _, d := range defs {
				if n := schemaNameOf(d); n != "" {
					ocs = append(ocs, oc{n, schemaList(schemaMust, d), schemaList(schemaMay, d)})
				}
			}
			slices.SortFunc(ocs, func(a, b oc) int { return strings.Compare(a.name, b.name) })
			for _, o := range ocs[:min(len(ocs), discoveryMax)] {
				classes = append(classes, map[string]any{"name": o.name, "must": o.must, "may": o.may})
			}
			var names []string
			for _, d := range schema.Entries[0].GetAttributeValues("attributeTypes") {
				if n := schemaNameOf(d); n != "" {
					names = append(names, n)
				}
			}
			slices.Sort(names)
			for _, n := range names[:min(len(names), discoveryMax)] {
				low := strings.ToLower(n)
				attributes = append(attributes, map[string]any{"name": n,
					"is_common": commonAttrs[low], "is_identity": identityAttrs[low]})
			}
		}
	}
	seen := map[string]bool{}
	type container struct{ dn, path string }
	var found []container
	for _, base := range contexts {
		// One search per class: a class the schema lacks would void an OR of them.
		for _, class := range []string{"organizationalUnit", "organizationalRole", "container", "domain"} {
			res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
				discoveryMax, 0, false, "(objectClass="+class+")", []string{"1.1"}, nil))
			if !usable(res, err) {
				continue
			}
			for _, e := range res.Entries {
				if e.DN != "" && !seen[e.DN] {
					seen[e.DN] = true
					found = append(found, container{e.DN, friendlyPath(e.DN)})
				}
			}
		}
	}
	slices.SortFunc(found, func(a, b container) int { return strings.Compare(a.path, b.path) })
	containers := make([]any, len(found))
	for i, f := range found {
		containers[i] = map[string]any{"dn": f.dn, "path": f.path}
	}
	if contexts == nil {
		contexts = []string{}
	}
	out := map[string]any{"naming_contexts": contexts, "containers": containers,
		"object_classes": classes, "attributes": attributes}
	base := cmp.Or(str(conn["base_dn"]), wholeDirectory(root.Entries[0]))
	if base == "" {
		return out, nil
	}
	out["facts"] = describeFacts(ctx, c, conn, base)
	if names := namesInUse(c, base); len(names) > 0 {
		out["attributes_in_use"] = asKeys(names)
	}
	return out, nil
}

// asKeys gives names as the keys of an object. An AI tool gets keys as they are, whatever is hidden
// from it, and a long list would be cut short on its way there.
func asKeys(names []string) map[string]any {
	out := make(map[string]any, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

// describeFacts says, for each everyday fact, whether this directory keeps it, in which attributes
// and how exact it is.
func describeFacts(ctx context.Context, c ldapReader, conn map[string]any, base string) map[string]any {
	kept := keptOf(conn, base)
	_ = kept.look(ctx, func() (ldapReader, error) { return c, nil }, base, ldapFactNames())
	out := map[string]any{}
	for _, f := range ldapFacts {
		out[f.name] = kept.describe(f)
	}
	return out
}

// describeFact is describeFacts for one fact.
func describeFact(ctx context.Context, c ldapReader, conn map[string]any, base, name string) map[string]any {
	kept := keptOf(conn, base)
	_ = kept.look(ctx, func() (ldapReader, error) { return c, nil }, base, []string{name})
	return kept.describe(ldapFacts[slices.IndexFunc(ldapFacts, func(f ldapFact) bool { return f.name == name })])
}

func (k *keptNames) describe(f ldapFact) map[string]any {
	from, has, sure := k.sources(f)
	about := map[string]any{"is_kept": has}
	switch {
	case has:
		var names, exact []string
		for _, s := range from {
			names = append(names, s.attr)
			if s.exact != "" {
				exact = append(exact, s.attr+": "+s.exact)
			}
		}
		if len(names) > 0 { // else nobody has the attribute now, which is a "no" in this directory
			about["read_from"] = asKeys(names)
		}
		if len(exact) > 0 {
			about["how_exact"] = strings.Join(exact, " ")
		}
	case !sure:
		about["is_kept"] = nil
		about["why_not"] = "The directory did not say in time whether it keeps " + f.words + "."
	case k.kerberos() && ipaNotKept[f.name] != "":
		about["why_not"] = ipaNotKept[f.name]
	default:
		about["why_not"] = "This directory does not keep " + f.words + ", or the sign-in account may not read it."
	}
	return about
}

// namesInUse are the names of the attributes that a sample of people has. A directory that doesn't
// publish its schema has them too. It reads names, never values.
func namesInUse(c ldapReader, base string) []string {
	res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 50,
		int(factLook/time.Second), true, "(|(objectClass=person)(objectClass=user)(objectClass=posixAccount))", []string{"*", "+"}, nil))
	if !usable(res, err) {
		return nil
	}
	seen := map[string]string{}
	for _, e := range res.Entries {
		for _, a := range e.Attributes {
			if low := strings.ToLower(a.Name); !LDAPCredential(a.Name) {
				seen[low] = a.Name
			}
		}
	}
	names := slices.Collect(maps.Values(seen))
	slices.Sort(names)
	return names[:min(len(names), discoveryMax)]
}

// Search finds entries whose common identity attributes contain the query, escaped.
func (l LDAP) Search(ctx context.Context, conn map[string]any, q Query) (map[string]any, error) {
	text := ldap.EscapeFilter(strings.TrimSpace(q.Text))
	items := []any{}
	if text == "" {
		return map[string]any{"items": items, "has_more": false}, nil
	}
	base := str(conn["base_dn"])
	if base == "" {
		return nil, invalidf("entity search needs a base_dn on the connection")
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	seen := map[string]bool{}
	// One search per attribute: one the schema lacks would void an OR of them.
	for _, attr := range []string{"cn", "uid", "mail", "sAMAccountName", "displayName"} {
		if len(items) >= q.Limit {
			break
		}
		res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
			q.Limit, 0, false, "("+attr+"=*"+text+"*)", []string{"cn", "mail", "displayName"}, nil))
		if !usable(res, err) {
			continue
		}
		for _, e := range res.Entries {
			if seen[e.DN] || len(items) >= q.Limit {
				continue
			}
			seen[e.DN] = true
			label := e.DN
			for _, a := range []string{"displayName", "cn", "mail"} {
				if v := strings.TrimSpace(e.GetAttributeValue(a)); v != "" {
					label = v
					break
				}
			}
			items = append(items, map[string]any{"dn": e.DN, "label": label})
		}
	}
	return map[string]any{"items": items, "has_more": len(items) >= q.Limit}, nil
}
