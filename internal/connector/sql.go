// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	mssql "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/msdsn"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// SQL reads and writes PostgreSQL, MySQL/MariaDB and SQL Server databases.
//
// Values are never statement text. A statement names its values as :name placeholders, which are
// sent as the driver's own parameters. The structured actions build their SQL from table and column
// names that the database's own catalog lists, quoted for the dialect, and values as parameters.
//
// A statement is one statement: a second one after a semicolon is refused before anything is sent,
// because some drivers run all of them when there are no parameters. A :name inside a string or a
// comment is refused too. query runs in a read-only transaction on PostgreSQL and MySQL, so the
// server refuses a write; SQL Server has no read-only transaction, so there the transaction is
// rolled back instead.
//
// Connect failures are reported without the driver's message, which can hold the connection string.
type SQL struct {
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// NewSQL returns the SQL connector with the guarded dialer.
func NewSQL() SQL {
	return SQL{Dial: GuardedDial}
}

func (SQL) Manifest() Manifest { return ManifestOf(builtinModule("sql")) }

// Module is the sql module.
func (SQL) Module() *Module { return builtinModule("sql") }

const (
	sqlConnectDefaultS, sqlConnectMaxS     = 10, 30
	sqlStatementDefaultMS, sqlStatementMax = 15_000, 20_000
	sqlMaxRowsDefault, sqlMaxRowsCap       = 1_000, 50_000
	sqlByteBudget                          = 6 << 20
	sqlDiscoveryMaxTables                  = 2_000
	sqlDiscoveryMaxColumns                 = 500
)

var (
	sqlParamName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)
	sqlIdent     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]{0,63}$`)
	dollarTag    = regexp.MustCompile(`^\$([A-Za-z_][A-Za-z0-9_]*)?\$`)
	readLeaders  = set("select", "with", "table", "values", "show", "explain", "describe", "desc", "analyze")
	systemSchema = set("information_schema", "pg_catalog", "pg_toast", "mysql", "performance_schema",
		"sys", "guest", "db_owner", "db_accessadmin", "db_securityadmin", "db_ddladmin",
		"db_backupoperator", "db_datareader", "db_datawriter", "db_denydatareader", "db_denydatawriter")
)

// --- dialects -----------------------------------------------------------------------------------

type dialect struct {
	name         string
	quote        func(string) string
	placeholder  func(n int) string
	currentSchem string
}

var dialects = map[string]dialect{
	"postgresql": {"postgresql", func(s string) string { return `"` + s + `"` },
		func(n int) string { return "$" + strconv.Itoa(n) }, "SELECT current_schema()"},
	"mysql": {"mysql", func(s string) string { return "`" + s + "`" },
		func(int) string { return "?" }, "SELECT DATABASE()"},
	"sqlserver": {"sqlserver", func(s string) string { return "[" + s + "]" },
		func(n int) string { return "@p" + strconv.Itoa(n) }, "SELECT SCHEMA_NAME()"},
}

var defaultPorts = map[string]int{"postgresql": 5432, "mysql": 3306, "sqlserver": 1433}

func sqlSetting(conn map[string]any, key string, def, cap int) (int, error) {
	raw, ok := conn[key]
	if !ok || raw == nil || raw == "" {
		return def, nil
	}
	n := num(raw, math.MinInt)
	if n == math.MinInt {
		return 0, invalidf("the connection setting %q must be a whole number", key)
	}
	return max(1, min(n, cap)), nil
}

// sqlTLS is the TLS config for a mode, or nil for "disable".
func sqlTLS(conn map[string]any, mode, host string) (*tls.Config, error) {
	if mode == "disable" {
		return nil, nil
	}
	var roots *x509.CertPool
	if pem := strings.TrimSpace(str(conn["ca_cert"])); pem != "" {
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(pem)) {
			return nil, invalidf("the connection's ca_cert holds no PEM certificate")
		}
	}
	cfg := &tls.Config{ServerName: host, RootCAs: roots, MinVersion: tls.VersionTLS12}
	switch mode {
	case "verify_full":
	case "verify_ca":
		// The certificate chain is checked; the name in it is not.
		cfg.InsecureSkipVerify = true
		cfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("the server sent no certificate")
			}
			certs := make([]*x509.Certificate, len(raw))
			for i, r := range raw {
				c, err := x509.ParseCertificate(r)
				if err != nil {
					return err
				}
				certs[i] = c
			}
			pool := x509.NewCertPool()
			for _, c := range certs[1:] {
				pool.AddCert(c)
			}
			_, err := certs[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: pool})
			return err
		}
	case "require":
		cfg.InsecureSkipVerify = true // encrypted, unverified: the operator's choice
	default:
		return nil, invalidf("unsupported encryption mode %q", mode)
	}
	return cfg, nil
}

type sqlTarget struct {
	d                dialect
	db               *sql.DB
	statementTimeout time.Duration
	searchPath       string
}

func (t *sqlTarget) Close() { _ = t.db.Close() }

// open builds a database handle for one action. Nothing is dialled until the first statement.
func (s SQL) open(conn map[string]any) (*sqlTarget, error) { return s.openFor(conn, 0) }

// openFor is open with the time a statement may take, in place of the connection's own when it is
// not 0.
func (s SQL) openFor(conn map[string]any, statement time.Duration) (*sqlTarget, error) {
	name := strings.ToLower(strings.TrimSpace(str(conn["dialect"])))
	if name == "" {
		name = "postgresql"
	}
	d, ok := dialects[name]
	if !ok {
		return nil, invalidf("unsupported database type %q: this connector speaks postgresql, mysql and sqlserver", name)
	}
	host, database, user, password := str(conn["host"]), str(conn["database"]), str(conn["user"]), str(conn["password"])
	if host == "" || database == "" || user == "" {
		return nil, invalidf("the SQL connection needs host, database and user")
	}
	port, err := sqlSetting(conn, "port", defaultPorts[name], 65535)
	if err != nil {
		return nil, err
	}
	connectS, err := sqlSetting(conn, "connect_timeout_s", sqlConnectDefaultS, sqlConnectMaxS)
	if err != nil {
		return nil, err
	}
	statementMS, err := sqlSetting(conn, "statement_timeout_ms", sqlStatementDefaultMS, sqlStatementMax)
	if err != nil {
		return nil, err
	}
	if statement > 0 {
		statementMS = int(statement / time.Millisecond)
	}
	mode := strings.ToLower(strings.TrimSpace(str(conn["tls_mode"])))
	if mode == "" {
		mode = "require"
	}
	tlsConfig, err := sqlTLS(conn, mode, host)
	if err != nil {
		return nil, err
	}
	dial := s.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	connectTimeout := time.Duration(connectS) * time.Second
	target := &sqlTarget{d: d, statementTimeout: time.Duration(statementMS) * time.Millisecond}
	switch name {
	case "postgresql":
		cfg, err := pgx.ParseConfig("sslmode=disable")
		if err != nil {
			return nil, err
		}
		cfg.Host, cfg.Port, cfg.Database, cfg.User, cfg.Password = host, uint16(port), database, user, password
		cfg.TLSConfig, cfg.Fallbacks = tlsConfig, nil
		cfg.ConnectTimeout = connectTimeout
		cfg.DialFunc = pgconn.DialFunc(dial)
		cfg.LookupFunc = net.DefaultResolver.LookupHost
		cfg.RuntimeParams["statement_timeout"] = strconv.Itoa(statementMS)
		cfg.RuntimeParams["application_name"] = "incentru"
		target.db = stdlib.OpenDB(*cfg)
		target.searchPath = strings.TrimSpace(str(conn["search_path"]))
	case "mysql":
		cfg := mysql.NewConfig()
		cfg.Net, cfg.Addr, cfg.DBName, cfg.User, cfg.Passwd = "tcp", net.JoinHostPort(host, strconv.Itoa(port)), database, user, password
		cfg.TLS, cfg.ParseTime, cfg.Timeout = tlsConfig, true, connectTimeout
		cfg.ReadTimeout, cfg.WriteTimeout = connectTimeout+target.statementTimeout, connectTimeout+target.statementTimeout
		cfg.DialFunc = dial
		connector, err := mysql.NewConnector(cfg)
		if err != nil {
			return nil, invalidf("the MySQL connection settings are not usable")
		}
		target.db = sql.OpenDB(connector)
	case "sqlserver":
		q := url.Values{"database": {database}, "connection timeout": {strconv.Itoa(connectS)},
			"app name": {"incentru"}}
		switch mode {
		case "disable":
			q.Set("encrypt", "disable")
		case "require":
			q.Set("encrypt", "true")
			q.Set("TrustServerCertificate", "true")
		default:
			q.Set("encrypt", "true")
		}
		u := url.URL{Scheme: "sqlserver", User: url.UserPassword(user, password),
			Host: net.JoinHostPort(host, strconv.Itoa(port)), RawQuery: q.Encode()}
		params, err := msdsn.Parse(u.String())
		if err != nil {
			return nil, invalidf("the SQL Server connection settings are not usable")
		}
		if tlsConfig != nil && mode != "require" {
			params.TLSConfig = tlsConfig
		}
		connector := mssql.NewConnectorConfig(params)
		connector.Dialer = dialerFunc(dial)
		target.db = sql.OpenDB(connector)
	}
	target.db.SetMaxOpenConns(1)
	return target, nil
}

type dialerFunc func(ctx context.Context, network, address string) (net.Conn, error)

func (f dialerFunc) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return f(ctx, network, address)
}

// session opens the one connection an action uses and applies the session settings.
func (t *sqlTarget) session(ctx context.Context) (*sql.Conn, error) {
	c, err := t.db.Conn(ctx)
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: "cannot connect to the database: check the server, port, credentials and encryption mode"}
	}
	switch t.d.name {
	case "postgresql":
		if t.searchPath != "" {
			if _, err := c.ExecContext(ctx, "SELECT set_config('search_path', $1, false)", t.searchPath); err != nil {
				_ = c.Close()
				return nil, sqlFailure("setting the search path", err)
			}
		}
	case "mysql":
		ms := int(t.statementTimeout / time.Millisecond)
		if _, err := c.ExecContext(ctx, "SET SESSION max_execution_time = ?", ms); err != nil {
			_, _ = c.ExecContext(ctx, "SET SESSION max_statement_time = ?", float64(ms)/1000)
		}
	case "sqlserver":
		_, _ = c.ExecContext(ctx, "SET LOCK_TIMEOUT "+strconv.Itoa(int(t.statementTimeout/time.Millisecond)))
	}
	return c, nil
}

// sqlFailure is a statement's error, with the database's message as the detail.
func sqlFailure(what string, err error) *Error {
	code := agentv2.ErrorCode_ERROR_CODE_PERMANENT
	msg := err.Error()
	var pg *pgconn.PgError
	var my *mysql.MySQLError
	var ms mssql.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		code, msg = agentv2.ErrorCode_ERROR_CODE_TIMEOUT, "the statement did not finish in time"
	case errors.As(err, &pg):
		msg = pg.Message
		switch {
		case pg.Code == "23505":
			code = agentv2.ErrorCode_ERROR_CODE_CONFLICT
		case pg.Code == "42501":
			code = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
		case pg.Code == "57014":
			code = agentv2.ErrorCode_ERROR_CODE_TIMEOUT
		case strings.HasPrefix(pg.Code, "40"), strings.HasPrefix(pg.Code, "08"):
			code = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
		}
	case errors.As(err, &my):
		msg = my.Message
		switch my.Number {
		case 1062:
			code = agentv2.ErrorCode_ERROR_CODE_CONFLICT
		case 1142, 1143, 1044, 1045:
			code = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
		case 1205, 1213:
			code = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
		case 3024, 1969:
			code = agentv2.ErrorCode_ERROR_CODE_TIMEOUT
		}
	case errors.As(err, &ms):
		msg = ms.Message
		switch ms.Number {
		case 2627, 2601:
			code = agentv2.ErrorCode_ERROR_CODE_CONFLICT
		case 229, 230:
			code = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
		case 1205, 1222:
			code = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
		}
	}
	if code == agentv2.ErrorCode_ERROR_CODE_TIMEOUT && errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: code, Message: what + " failed: " + msg}
	}
	// The database's message can quote any value it holds, such as a duplicate key.
	return &Error{Code: code, Message: what + " failed", Detail: KeepDetail(msg)}
}

// --- the statement lexer ------------------------------------------------------------------------

type placeholderAt struct {
	name       string
	start, end int
}

type lexed struct {
	placeholders []placeholderAt
	shadowed     []string
	multi        bool
	leader       string
}

func isWord(r byte) bool {
	return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= 0x80
}

// placeholderAtPos reads a :name at i, as SQLAlchemy reads one: not after another colon, a word
// character or a backslash, and not before a colon (a :: cast).
func placeholderAtPos(s string, i int) (string, int, bool) {
	if s[i] != ':' || (i > 0 && (s[i-1] == ':' || s[i-1] == '\\' || isWord(s[i-1]))) {
		return "", 0, false
	}
	j := i + 1
	for j < len(s) && isWord(s[j]) {
		j++
	}
	if j == i+1 || (j < len(s) && s[j] == ':') {
		return "", 0, false
	}
	return s[i+1 : j], j, true
}

func shadowedIn(s string) []string {
	var out []string
	for i := 0; i < len(s); i++ {
		if name, _, ok := placeholderAtPos(s, i); ok {
			out = append(out, name)
		}
	}
	return out
}

// readQuoted returns the index just past the quoted text opening at start. A doubled quote is an
// escaped one; a backslash is not an escape, which can only end a literal sooner and so scan more
// text as SQL.
func readQuoted(s string, start int, quote byte) (int, error) {
	for i := start + 1; i < len(s); i++ {
		if s[i] == quote {
			if i+1 < len(s) && s[i+1] == quote {
				i++
				continue
			}
			return i + 1, nil
		}
	}
	return 0, invalidf("the statement has an unterminated quoted string or identifier")
}

func onlyComments(tail string) bool {
	for i := 0; i < len(tail); {
		switch {
		case unicode.IsSpace(rune(tail[i])):
			i++
		case strings.HasPrefix(tail[i:], "--"):
			end := strings.IndexByte(tail[i:], '\n')
			if end < 0 {
				return true
			}
			i += end
		case strings.HasPrefix(tail[i:], "/*"):
			end := strings.Index(tail[i+2:], "*/")
			if end < 0 {
				return true
			}
			i += end + 4
		default:
			return false
		}
	}
	return true
}

func lex(s string) (lexed, error) {
	var l lexed
	for i := 0; i < len(s); {
		ch := s[i]
		switch {
		case strings.HasPrefix(s[i:], "--"):
			end := strings.IndexByte(s[i:], '\n')
			stop := len(s)
			if end >= 0 {
				stop = i + end
			}
			l.shadowed = append(l.shadowed, shadowedIn(s[i:stop])...)
			i = stop
			continue
		case strings.HasPrefix(s[i:], "/*"):
			end := strings.Index(s[i+2:], "*/")
			stop := len(s)
			if end >= 0 {
				stop = i + 2 + end + 2
			}
			l.shadowed = append(l.shadowed, shadowedIn(s[i:stop])...)
			i = stop
			continue
		case ch == '\'' || ch == '"' || ch == '`':
			end, err := readQuoted(s, i, ch)
			if err != nil {
				return l, err
			}
			l.shadowed = append(l.shadowed, shadowedIn(s[i:end])...)
			i = end
			continue
		case ch == '[':
			// A SQL Server quoted identifier.
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return l, invalidf("the statement has an unterminated quoted identifier")
			}
			l.shadowed = append(l.shadowed, shadowedIn(s[i:i+end+1])...)
			i += end + 1
			continue
		case ch == '$':
			if tag := dollarTag.FindString(s[i:]); tag != "" {
				body := i + len(tag)
				end := strings.Index(s[body:], tag)
				stop := len(s)
				if end >= 0 {
					stop = body + end + len(tag)
				}
				l.shadowed = append(l.shadowed, shadowedIn(s[body:min(stop, len(s))])...)
				i = stop
				continue
			}
		case ch == ';':
			i++
			if !onlyComments(s[i:]) {
				l.multi = true
			}
			continue
		case ch == ':':
			if name, end, ok := placeholderAtPos(s, i); ok {
				l.placeholders = append(l.placeholders, placeholderAt{name, i, end})
				i = end
				continue
			}
		}
		if l.leader == "" && (ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z') {
			j := i
			for j < len(s) && (isWord(s[j]) && s[j] < 0x80) {
				j++
			}
			l.leader = strings.ToLower(s[i:j])
		}
		i++
	}
	return l, nil
}

// checkStatement validates a statement and its parameters, and returns it rewritten for the
// dialect with its arguments.
func checkStatement(d dialect, statement any, params any, readOnly bool) (string, []any, error) {
	raw, ok := statement.(string)
	text := strings.TrimSpace(raw)
	if !ok || text == "" {
		return "", nil, invalidf("'statement' is required and must be SQL text")
	}
	text = strings.TrimRight(text, "; \t\r\n")
	l, err := lex(text)
	if err != nil {
		return "", nil, err
	}
	switch {
	case l.multi:
		return "", nil, invalidf("'statement' must be a single statement: split multi-statement SQL into separate steps")
	case l.leader == "":
		return "", nil, invalidf("'statement' contains no SQL")
	case len(l.shadowed) > 0:
		return "", nil, invalidf("':%s' appears inside a quoted string or comment, where it would still be "+
			"read as a parameter; make it a parameter, or write the colon as '\\:'", l.shadowed[0])
	case readOnly && !readLeaders[l.leader]:
		return "", nil, invalidf("'query' runs read statements only, and this one starts with %q; use "+
			"'execute' or one of the row actions", strings.ToUpper(l.leader))
	}
	supplied, err := checkParams(params, l.placeholders)
	if err != nil {
		return "", nil, err
	}
	// Rewrite: each :name becomes the dialect's placeholder, a list one per element.
	var b strings.Builder
	var args []any
	pos := 0
	// Elsewhere, \: stands for a plain colon.
	for _, e := range l.placeholders {
		b.WriteString(strings.ReplaceAll(text[pos:e.start], `\:`, ":"))
		pos = e.end
		v := supplied[e.name]
		if list, ok := v.([]any); ok {
			b.WriteByte('(')
			if len(list) == 0 {
				b.WriteString("NULL")
			}
			for i, item := range list {
				if i > 0 {
					b.WriteString(", ")
				}
				args = append(args, item)
				b.WriteString(d.placeholder(len(args)))
			}
			b.WriteByte(')')
			continue
		}
		args = append(args, v)
		b.WriteString(d.placeholder(len(args)))
	}
	b.WriteString(strings.ReplaceAll(text[pos:], `\:`, ":"))
	return b.String(), args, nil
}

func checkParams(params any, used []placeholderAt) (map[string]any, error) {
	supplied := map[string]any{}
	if params != nil {
		m, ok := params.(map[string]any)
		if !ok {
			return nil, invalidf("'params' must be an object of name to value")
		}
		supplied = m
	}
	expected := map[string]bool{}
	for _, p := range used {
		expected[p.name] = true
	}
	for _, name := range sortedKeys(supplied) {
		if !sqlParamName.MatchString(name) {
			return nil, invalidf("the parameter name %q must be a plain identifier", name)
		}
		if !expected[name] {
			return nil, invalidf("the parameter %q is not used by the statement: check for a mistyped ':%s'", name, name)
		}
	}
	names := make([]string, 0, len(expected))
	for n := range expected {
		names = append(names, n)
	}
	slices.Sort(names)
	out := map[string]any{}
	for _, name := range names {
		v, ok := supplied[name]
		if !ok {
			return nil, invalidf("the statement uses :%s but no such parameter was supplied", name)
		}
		checked, err := paramValue(name, v)
		if err != nil {
			return nil, err
		}
		out[name] = checked
	}
	return out, nil
}

// paramValue is a scalar, or a flat list of scalars; JSON whole numbers become integers.
func paramValue(name string, v any) (any, error) {
	scalar := func(x any) (any, bool) {
		switch y := x.(type) {
		case nil, string, bool:
			return y, true
		case float64:
			if y == math.Trunc(y) && math.Abs(y) < 1<<53 {
				return int64(y), true
			}
			return y, true
		case int:
			return int64(y), true
		case int64:
			return y, true
		}
		return nil, false
	}
	if list, ok := v.([]any); ok {
		out := make([]any, len(list))
		for i, item := range list {
			s, ok := scalar(item)
			if !ok {
				return nil, invalidf("the parameter %q must be a scalar or a flat list of scalars", name)
			}
			out[i] = s
		}
		return out, nil
	}
	s, ok := scalar(v)
	if !ok {
		return nil, invalidf("the parameter %q must be a scalar or a flat list of scalars", name)
	}
	return s, nil
}

// --- reading results ----------------------------------------------------------------------------

var binaryTypes = set("BYTEA", "BLOB", "TINYBLOB", "MEDIUMBLOB", "LONGBLOB", "BINARY", "VARBINARY", "IMAGE")
var decimalTypes = set("NUMERIC", "DECIMAL", "MONEY", "SMALLMONEY")

// jsonValue makes a driver value JSON: decimals as numbers, times as ISO text, bytes as hex.
func jsonValue(v any, dbType string) any {
	dbType = strings.ToUpper(dbType)
	switch x := v.(type) {
	case nil, bool, int64, float64, string:
		if s, ok := x.(string); ok && decimalTypes[dbType] {
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				return f
			}
		}
		return x
	case int32:
		return int64(x)
	case float32:
		return float64(x)
	case time.Time:
		if dbType == "DATE" {
			return x.Format("2006-01-02")
		}
		return x.Format(time.RFC3339Nano)
	case []byte:
		switch {
		case dbType == "UNIQUEIDENTIFIER" && len(x) == 16:
			var u mssql.UniqueIdentifier
			if err := u.Scan(x); err == nil {
				return strings.ToLower(u.String())
			}
		case binaryTypes[dbType]:
			return hex.EncodeToString(x)
		case decimalTypes[dbType]:
			if f, err := strconv.ParseFloat(string(x), 64); err == nil {
				return f
			}
		}
		return string(x)
	case [16]byte:
		return fmt.Sprintf("%x-%x-%x-%x-%x", x[0:4], x[4:6], x[6:8], x[8:10], x[10:16])
	}
	return fmt.Sprint(v)
}

// readRows reads the next rows, up to maxRows and about budget bytes; a budget of 0 is none. more
// says it stopped before the last row. Without a budget the next call reads on from there.
func readRows(rows *sql.Rows, maxRows, budget int) ([]any, []string, bool, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, nil, false, err
	}
	types, _ := rows.ColumnTypes()
	out := []any{}
	limited := budget > 0
	for limited || len(out) < maxRows {
		if !rows.Next() {
			return out, columns, false, rows.Err()
		}
		if len(out) >= maxRows {
			return out, columns, true, nil
		}
		vals := make([]any, len(columns))
		ptrs := make([]any, len(columns))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, false, err
		}
		row := map[string]any{}
		for i, c := range columns {
			dbType := ""
			if i < len(types) {
				dbType = types[i].DatabaseTypeName()
			}
			row[c] = jsonValue(vals[i], dbType)
			budget -= len(c) + 16
			if s, ok := row[c].(string); ok {
				budget -= len(s)
			}
		}
		if limited && budget < 0 {
			return out, columns, true, nil
		}
		out = append(out, row)
	}
	return out, columns, true, nil
}

// --- actions ------------------------------------------------------------------------------------

func (s SQL) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	t, err := s.open(call.Connection)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	in := call.Input
	switch call.Action {
	case "query":
		return t.query(ctx, in)
	case "execute", "insert_rows", "update_rows", "upsert_rows", "delete_rows":
		if ro, _ := call.Connection["read_only"].(bool); ro {
			return nil, invalidf("this connection is marked read-only, so it refuses every write action")
		}
		return t.write(ctx, call.Action, in)
	}
	return nil, invalidf("unknown action %q", call.Action)
}

func (t *sqlTarget) query(ctx context.Context, in map[string]any) (map[string]any, error) {
	maxRows := min(num(in["max_rows"], sqlMaxRowsDefault), sqlMaxRowsCap)
	if maxRows < 1 {
		return nil, invalidf("'max_rows' must be at least 1")
	}
	var result map[string]any
	err := t.read(ctx, in, func(rows *sql.Rows) error {
		out, columns, truncated, err := readRows(rows, maxRows, sqlByteBudget)
		if err != nil {
			return sqlFailure("query", err)
		}
		cols := make([]any, len(columns))
		for i, c := range columns {
			cols[i] = c
		}
		result = map[string]any{"rows": out, "columns": cols, "row_count": len(out), "truncated": truncated}
		return nil
	})
	return result, err
}

// read runs the statement of the input, which only reads, and gives take its rows.
func (t *sqlTarget) read(ctx context.Context, in map[string]any, take func(*sql.Rows) error) error {
	stmt, args, err := checkStatement(t.d, in["statement"], in["params"], true)
	if err != nil {
		return err
	}
	c, err := t.session(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	sctx, cancel := context.WithTimeout(ctx, t.statementTimeout)
	defer cancel()
	tx, err := c.BeginTx(sctx, &sql.TxOptions{ReadOnly: t.d.name != "sqlserver"})
	if err != nil {
		return sqlFailure("query", err)
	}
	defer func() { _ = tx.Rollback() }() // a read commits nothing; on SQL Server this undoes a write
	rows, err := tx.QueryContext(sctx, stmt, args...)
	if err != nil {
		return sqlFailure("query", err)
	}
	defer rows.Close()
	return take(rows)
}

type tableRef struct {
	schema, name string
	columns      map[string]bool
}

func splitTable(v any) (string, string, error) {
	t := strings.TrimSpace(str(v))
	if t == "" {
		return "", "", invalidf("'table' is required")
	}
	parts := strings.Split(t, ".")
	if len(parts) > 2 {
		return "", "", invalidf("'table' %q must be 'table' or 'schema.table'", t)
	}
	for _, p := range parts {
		if !sqlIdent.MatchString(p) {
			return "", "", invalidf("%q is not a valid identifier (letters, digits, underscore)", p)
		}
	}
	if len(parts) == 2 {
		return parts[0], parts[1], nil
	}
	return "", parts[0], nil
}

// resolveTable checks the table against the catalog and reads its columns: the allow-list for
// every identifier a structured action writes into SQL.
func (t *sqlTarget) resolveTable(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, v any) (*tableRef, error) {
	schema, name, err := splitTable(v)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		if err := q.QueryRowContext(ctx, t.d.currentSchem).Scan(&schema); err != nil {
			return nil, sqlFailure("reading the current schema", err)
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT column_name FROM information_schema.columns "+
		"WHERE table_schema = "+t.d.placeholder(1)+" AND table_name = "+t.d.placeholder(2), schema, name)
	if err != nil {
		return nil, sqlFailure("reading the table's columns", err)
	}
	defer rows.Close()
	ref := &tableRef{schema: schema, name: name, columns: map[string]bool{}}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, sqlFailure("reading the table's columns", err)
		}
		ref.columns[c] = true
	}
	if len(ref.columns) == 0 {
		return nil, invalidf("the table %q does not exist, or this account cannot see it; run Discover "+
			"on the connection to see the tables", str(v))
	}
	return ref, nil
}

func (r *tableRef) checkColumns(names []string, what string) error {
	for _, n := range names {
		if !sqlIdent.MatchString(n) {
			return invalidf("the %s %q is not a valid identifier", what, n)
		}
		if !r.columns[n] {
			known := make([]string, 0, len(r.columns))
			for k := range r.columns {
				known = append(known, k)
			}
			slices.Sort(known)
			return invalidf("the column %q does not exist on that table; its columns: %s", n,
				strings.Join(known[:min(len(known), 20)], ", "))
		}
	}
	return nil
}

func (t *sqlTarget) qualified(r *tableRef) string {
	return t.d.quote(r.schema) + "." + t.d.quote(r.name)
}

func valueMap(v any, what string) (map[string]any, []string, error) {
	m, _ := v.(map[string]any)
	if len(m) == 0 {
		return nil, nil, invalidf("'%s' must be an object of column to value, and cannot be empty", what)
	}
	return m, sortedKeys(m), nil
}

func (t *sqlTarget) write(ctx context.Context, action string, in map[string]any) (map[string]any, error) {
	if action == "execute" {
		if _, _, err := checkStatement(t.d, in["statement"], in["params"], false); err != nil {
			return nil, err
		}
	}
	c, err := t.session(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	sctx, cancel := context.WithTimeout(ctx, t.statementTimeout)
	defer cancel()
	tx, err := c.BeginTx(sctx, nil)
	if err != nil {
		return nil, sqlFailure(action, err)
	}
	defer func() { _ = tx.Rollback() }()
	out, err := t.writeIn(sctx, tx, action, in)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, sqlFailure(action, err)
	}
	return out, nil
}

func (t *sqlTarget) writeIn(ctx context.Context, tx *sql.Tx, action string, in map[string]any) (map[string]any, error) {
	if action == "execute" {
		stmt, args, _ := checkStatement(t.d, in["statement"], in["params"], false)
		res, err := tx.ExecContext(ctx, stmt, args...)
		if err != nil {
			return nil, sqlFailure("statement", err)
		}
		n, _ := res.RowsAffected()
		return map[string]any{"affected_rows": n}, nil
	}
	ref, err := t.resolveTable(ctx, tx, in["table"])
	if err != nil {
		return nil, err
	}
	var args []any
	bind := func(name string, v any) (string, error) {
		val, err := paramValue(name, v)
		if err != nil {
			return "", err
		}
		if _, isList := val.([]any); isList {
			return "", invalidf("the value for %q must be a scalar", name)
		}
		args = append(args, val)
		return t.d.placeholder(len(args)), nil
	}
	where := func(verb string) (string, error) {
		w, _ := in["where"].(map[string]any)
		all, _ := in["all_rows"].(bool)
		if len(w) == 0 {
			if !all {
				return "", invalidf("'where' is empty, which would %s EVERY row in the table; add a "+
					"condition, or switch on 'Apply to every row' to say you meant it", verb)
			}
			return "", nil
		}
		keys := sortedKeys(w)
		if err := ref.checkColumns(keys, "where column"); err != nil {
			return "", err
		}
		var parts []string
		for _, k := range keys {
			if w[k] == nil {
				parts = append(parts, t.d.quote(k)+" IS NULL")
				continue
			}
			p, err := bind(k, w[k])
			if err != nil {
				return "", err
			}
			parts = append(parts, t.d.quote(k)+" = "+p)
		}
		return " WHERE " + strings.Join(parts, " AND "), nil
	}
	affected := func(res sql.Result) map[string]any {
		n, _ := res.RowsAffected()
		return map[string]any{"affected_rows": n}
	}

	switch action {
	case "insert_rows":
		values, cols, err := valueMap(in["values"], "values")
		if err != nil {
			return nil, err
		}
		if err := ref.checkColumns(cols, "column"); err != nil {
			return nil, err
		}
		returning, _ := strings_(in["returning"])
		if err := ref.checkColumns(returning, "returning column"); err != nil {
			return nil, err
		}
		if len(returning) > 0 && t.d.name != "postgresql" {
			return nil, invalidf("'returning' is PostgreSQL only; read the row back with a query step")
		}
		var quoted, marks []string
		for _, c := range cols {
			p, err := bind(c, values[c])
			if err != nil {
				return nil, err
			}
			quoted, marks = append(quoted, t.d.quote(c)), append(marks, p)
		}
		stmt := "INSERT INTO " + t.qualified(ref) + " (" + strings.Join(quoted, ", ") + ") VALUES (" +
			strings.Join(marks, ", ") + ")"
		if len(returning) == 0 {
			res, err := tx.ExecContext(ctx, stmt, args...)
			if err != nil {
				return nil, sqlFailure("insert", err)
			}
			out := affected(res)
			out["rows"] = []any{}
			return out, nil
		}
		var ret []string
		for _, c := range returning {
			ret = append(ret, t.d.quote(c))
		}
		rows, err := tx.QueryContext(ctx, stmt+" RETURNING "+strings.Join(ret, ", "), args...)
		if err != nil {
			return nil, sqlFailure("insert", err)
		}
		defer rows.Close()
		got, _, _, err := readRows(rows, sqlMaxRowsCap, sqlByteBudget)
		if err != nil {
			return nil, sqlFailure("insert", err)
		}
		return map[string]any{"affected_rows": len(got), "rows": got}, nil

	case "update_rows":
		values, cols, err := valueMap(in["values"], "values")
		if err != nil {
			return nil, err
		}
		if err := ref.checkColumns(cols, "column"); err != nil {
			return nil, err
		}
		var sets []string
		for _, c := range cols {
			p, err := bind(c, values[c])
			if err != nil {
				return nil, err
			}
			sets = append(sets, t.d.quote(c)+" = "+p)
		}
		w, err := where("update")
		if err != nil {
			return nil, err
		}
		res, err := tx.ExecContext(ctx, "UPDATE "+t.qualified(ref)+" SET "+strings.Join(sets, ", ")+w, args...)
		if err != nil {
			return nil, sqlFailure("update", err)
		}
		return affected(res), nil

	case "delete_rows":
		w, err := where("delete")
		if err != nil {
			return nil, err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM "+t.qualified(ref)+w, args...)
		if err != nil {
			return nil, sqlFailure("delete", err)
		}
		return affected(res), nil

	case "upsert_rows":
		values, cols, err := valueMap(in["values"], "values")
		if err != nil {
			return nil, err
		}
		keys, _ := strings_(in["conflict_on"])
		if len(keys) == 0 {
			return nil, invalidf("'conflict_on' must list the column(s) that identify an existing row")
		}
		if err := ref.checkColumns(cols, "column"); err != nil {
			return nil, err
		}
		if err := ref.checkColumns(keys, "conflict column"); err != nil {
			return nil, err
		}
		isKey := map[string]bool{}
		for _, k := range keys {
			isKey[k] = true
			if _, ok := values[k]; !ok {
				return nil, invalidf("'values' must include the conflict column %q, to match an existing row on", k)
			}
		}
		var update []string
		for _, c := range cols {
			if !isKey[c] {
				update = append(update, c)
			}
		}
		if len(update) == 0 {
			return nil, invalidf("'values' holds only the conflict columns, so an existing row would " +
				"have nothing to update; add another column")
		}
		var quoted, marks []string
		for _, c := range cols {
			p, err := bind(c, values[c])
			if err != nil {
				return nil, err
			}
			quoted, marks = append(quoted, t.d.quote(c)), append(marks, p)
		}
		var stmt string
		switch t.d.name {
		case "postgresql":
			var qk, sets []string
			for _, k := range keys {
				qk = append(qk, t.d.quote(k))
			}
			for _, c := range update {
				sets = append(sets, t.d.quote(c)+" = EXCLUDED."+t.d.quote(c))
			}
			stmt = "INSERT INTO " + t.qualified(ref) + " (" + strings.Join(quoted, ", ") + ") VALUES (" +
				strings.Join(marks, ", ") + ") ON CONFLICT (" + strings.Join(qk, ", ") + ") DO UPDATE SET " +
				strings.Join(sets, ", ")
		case "mysql":
			// MySQL matches on any unique key; conflict_on decides which columns are left alone.
			var sets []string
			for _, c := range update {
				sets = append(sets, t.d.quote(c)+" = VALUES("+t.d.quote(c)+")")
			}
			stmt = "INSERT INTO " + t.qualified(ref) + " (" + strings.Join(quoted, ", ") + ") VALUES (" +
				strings.Join(marks, ", ") + ") ON DUPLICATE KEY UPDATE " + strings.Join(sets, ", ")
		case "sqlserver":
			var src, on, sets, ins []string
			for i, c := range cols {
				src = append(src, marks[i]+" AS "+t.d.quote(c))
				ins = append(ins, "s."+t.d.quote(c))
			}
			for _, k := range keys {
				on = append(on, "t."+t.d.quote(k)+" = s."+t.d.quote(k))
			}
			for _, c := range update {
				sets = append(sets, "t."+t.d.quote(c)+" = s."+t.d.quote(c))
			}
			stmt = "MERGE INTO " + t.qualified(ref) + " WITH (HOLDLOCK) AS t USING (SELECT " +
				strings.Join(src, ", ") + ") AS s ON " + strings.Join(on, " AND ") +
				" WHEN MATCHED THEN UPDATE SET " + strings.Join(sets, ", ") +
				" WHEN NOT MATCHED THEN INSERT (" + strings.Join(quoted, ", ") + ") VALUES (" +
				strings.Join(ins, ", ") + ");"
		}
		res, err := tx.ExecContext(ctx, stmt, args...)
		if err != nil {
			return nil, sqlFailure("insert-or-update", err)
		}
		return affected(res), nil
	}
	return nil, invalidf("unknown action %q", action)
}

// --- test and discover --------------------------------------------------------------------------

// Test connects and runs the simplest read.
func (s SQL) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	t, err := s.open(conn)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	c, err := t.session(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	version := map[string]string{"postgresql": "SHOW server_version", "mysql": "SELECT VERSION()",
		"sqlserver": "SELECT CAST(SERVERPROPERTY('ProductVersion') AS nvarchar(128))"}[t.d.name]
	var v string
	if err := c.QueryRowContext(ctx, version).Scan(&v); err != nil {
		return nil, sqlFailure("the connection test", err)
	}
	out := map[string]any{"ok": true, "dialect": t.d.name, "server_version": v, "system_version": strings.TrimSpace(v)}
	return withChecks(out, sqlChecks(conn, t.d.name, v), nil), nil
}

// sqlChecks reports the database reached and the account signed in as.
func sqlChecks(conn map[string]any, dialect, version string) []any {
	checks := []any{check("reach", "Reached the database", strings.TrimSpace(dialect+" "+version))}
	if user := str(conn["user"]); user != "" {
		checks = append(checks, check("sign_in", "Signed in as "+user, str(conn["database"])))
	}
	return checks
}

// Discover lists the schemas, tables and views with their columns. Never rows.
func (s SQL) Discover(ctx context.Context, conn map[string]any) (map[string]any, error) {
	t, err := s.open(conn)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	c, err := t.session(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	rows, err := c.QueryContext(ctx, "SELECT table_schema, table_name, table_type FROM information_schema.tables "+
		"ORDER BY table_schema, table_name")
	if err != nil {
		return nil, sqlFailure("listing the tables", err)
	}
	type table struct{ schema, name, kind string }
	var tables []table
	schemas := map[string]bool{}
	truncated := false
	for rows.Next() {
		var tb table
		if err := rows.Scan(&tb.schema, &tb.name, &tb.kind); err != nil {
			rows.Close()
			return nil, sqlFailure("listing the tables", err)
		}
		low := strings.ToLower(tb.schema)
		if systemSchema[low] || strings.HasPrefix(low, "pg_") {
			continue
		}
		if len(tables) >= sqlDiscoveryMaxTables {
			truncated = true
			continue
		}
		tb.kind = map[bool]string{true: "view", false: "table"}[strings.Contains(strings.ToUpper(tb.kind), "VIEW")]
		schemas[tb.schema] = true
		tables = append(tables, tb)
	}
	rows.Close()

	keyed := map[[2]string][]string{}
	pk, err := c.QueryContext(ctx, "SELECT k.table_schema, k.table_name, k.column_name "+
		"FROM information_schema.table_constraints c JOIN information_schema.key_column_usage k "+
		"ON c.constraint_name = k.constraint_name AND c.table_schema = k.table_schema AND c.table_name = k.table_name "+
		"WHERE c.constraint_type = 'PRIMARY KEY' ORDER BY k.table_schema, k.table_name, k.ordinal_position")
	if err == nil {
		for pk.Next() {
			var sch, tbl, col string
			if pk.Scan(&sch, &tbl, &col) == nil {
				keyed[[2]string{sch, tbl}] = append(keyed[[2]string{sch, tbl}], col)
			}
		}
		pk.Close()
	}
	type column struct {
		name, kind      string
		nullable, deflt bool
	}
	columns := map[[2]string][]column{}
	cols, err := c.QueryContext(ctx, "SELECT table_schema, table_name, column_name, data_type, is_nullable, "+
		"CASE WHEN column_default IS NULL THEN 0 ELSE 1 END FROM information_schema.columns "+
		"ORDER BY table_schema, table_name, ordinal_position")
	if err != nil {
		return nil, sqlFailure("listing the columns", err)
	}
	for cols.Next() {
		var sch, tbl string
		var col column
		var nullable string
		var hasDefault int
		if err := cols.Scan(&sch, &tbl, &col.name, &col.kind, &nullable, &hasDefault); err != nil {
			cols.Close()
			return nil, sqlFailure("listing the columns", err)
		}
		col.nullable, col.deflt = strings.EqualFold(nullable, "YES"), hasDefault == 1
		k := [2]string{sch, tbl}
		if len(columns[k]) < sqlDiscoveryMaxColumns {
			columns[k] = append(columns[k], col)
		}
	}
	cols.Close()

	outTables, containers := []any{}, []any{}
	for _, tb := range tables {
		k := [2]string{tb.schema, tb.name}
		pkCols := keyed[k]
		if pkCols == nil {
			pkCols = []string{}
		}
		var cs []any
		for _, col := range columns[k] {
			cs = append(cs, map[string]any{"name": col.name, "type": col.kind, "nullable": col.nullable,
				"primary_key": slices.Contains(pkCols, col.name), "has_default": col.deflt})
		}
		if cs == nil {
			cs = []any{}
		}
		outTables = append(outTables, map[string]any{"schema": tb.schema, "name": tb.name, "kind": tb.kind,
			"primary_key": pkCols, "columns": cs})
		containers = append(containers, map[string]any{"dn": tb.schema + "." + tb.name, "path": tb.schema + " / " + tb.name})
	}
	names := make([]string, 0, len(schemas))
	for sch := range schemas {
		names = append(names, sch)
	}
	slices.Sort(names)
	return map[string]any{"naming_contexts": names, "containers": containers, "tables": outTables,
		"truncated": truncated}, nil
}
