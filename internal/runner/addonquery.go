package runner

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/xenycx/rivetpanel/internal/addons"
	"github.com/xenycx/rivetpanel/internal/domain"
)

// AddonQuery is one request against a bot's database add-on.
type AddonQuery struct {
	Mode  string   `json:"mode"`       // read | write
	Query string   `json:"query"`      // SQL (postgres, mariadb, sqlite)
	File  string   `json:"file"`       // sqlite: workspace-relative database file
	Op    string   `json:"op"`         // mongodb: databases | collections | find | count | aggregate | insert | update | delete
	DB    string   `json:"database"`   // mongodb database
	Coll  string   `json:"collection"` // mongodb collection
	Args  []string `json:"args"`       // redis command and arguments
	JSON  string   `json:"json"`       // mongodb filter, pipeline or document
}

// ForKind keeps only the fields the add-on kind uses, so what a person is
// shown and what runs are always the same request.
func (q AddonQuery) ForKind(kind string) AddonQuery {
	out := AddonQuery{Mode: q.Mode}
	switch kind {
	case "postgres", "mariadb":
		out.Query = q.Query
	case "sqlite":
		out.Query, out.File = q.Query, q.File
	case "redis":
		out.Args = q.Args
	case "mongodb":
		out.Op, out.DB, out.Coll, out.JSON = q.Op, q.DB, q.Coll, q.JSON
	}
	return out
}

// Describe is the request as the confirmation dialog shows it (a SQLite
// file is shown beside it).
func (q AddonQuery) Describe(kind string) string {
	switch kind {
	case "redis":
		return strings.Join(q.Args, " ")
	case "mongodb":
		return strings.TrimSpace(q.Op + " " + q.DB + "." + q.Coll + " " + q.JSON)
	}
	return q.Query
}

// AddonQueryResult is a bounded answer.
type AddonQueryResult struct {
	Columns   []string   `json:"columns"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated"`
	Text      string     `json:"text,omitempty"`
	Millis    int64      `json:"ms"`
}

const (
	addonQueryRows   = 500
	addonQueryBytes  = 1 << 20
	addonQueryMemory = 128 << 20
)

// AddonQuerier runs queries in a disposable client container started from
// the add-on's own image (which ships its client) on the bot's private
// add-on network. The client gets no workspace, a read-only root, no
// capabilities and small limits; the add-on's password reaches it only
// through its environment, and the query text only through the environment
// or as exec arguments (never through a shell command line).
//
// Read mode is enforced by the database, not by the query text: SQL reads
// run as a separate reader account (ReaderUser) that holds only SELECT
// rights, with a random password that expires within minutes. The account
// is provisioned by its own short client run, one at a time per database,
// and its password is reused for a short while, so reads that arrive
// together (the table list and its rows) neither change the role at the
// same moment nor replace each other's password. The read itself never
// receives the add-on's password. A read query therefore cannot write even
// if it switches its own session to read-write, so code that may only read
// (an extension without a confirmed change) cannot change data. Changes run
// as the add-on's own account and only after the person confirmed them.
type AddonQuerier struct {
	Docker    Docker
	User      string
	InstallID string
	Timeout   time.Duration

	readersMu sync.Mutex
	readers   map[string]*readerSlot
}

// readerSlot holds the reader password of one bot's database add-on.
type readerSlot struct {
	mu     sync.Mutex
	pw     string
	issued time.Time
}

const (
	readerValid = 5 * time.Minute // the password's lifetime in the database
	readerReuse = 2 * time.Minute // how long new reads keep using it
)

var (
	mongoName  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	redisRead  = map[string]bool{"GET": true, "MGET": true, "EXISTS": true, "TYPE": true, "TTL": true, "PTTL": true, "STRLEN": true, "GETRANGE": true, "HGET": true, "HMGET": true, "HGETALL": true, "HKEYS": true, "HVALS": true, "HLEN": true, "HEXISTS": true, "HSCAN": true, "LRANGE": true, "LLEN": true, "LINDEX": true, "SMEMBERS": true, "SCARD": true, "SISMEMBER": true, "SSCAN": true, "ZRANGE": true, "ZRANGEBYSCORE": true, "ZREVRANGE": true, "ZCARD": true, "ZSCORE": true, "ZSCAN": true, "XRANGE": true, "XREVRANGE": true, "XLEN": true, "SCAN": true, "DBSIZE": true, "INFO": true, "MEMORY": true, "OBJECT": true}
	redisNever = map[string]bool{"CONFIG": true, "SHUTDOWN": true, "DEBUG": true, "MODULE": true, "REPLICAOF": true, "SLAVEOF": true, "MIGRATE": true, "ACL": true, "CLIENT": true, "MONITOR": true, "SUBSCRIBE": true, "PSUBSCRIBE": true, "SYNC": true, "PSYNC": true, "FAILOVER": true, "CLUSTER": true, "BGREWRITEAOF": true, "BGSAVE": true, "SAVE": true}
)

// mongoScript reads its whole request from the environment.
const mongoScript = `
const env = process.env;
const op = env.RIVET_OP, coll = env.RIVET_COLL;
const d = db.getSiblingDB(env.RIVET_DB || 'test');
const lim = 501;
const parse = (fallback) => EJSON.parse(env.RIVET_JSON || fallback);
let out;
if (op === 'databases') out = db.adminCommand({ listDatabases: 1 }).databases.map(x => ({ name: x.name, sizeOnDisk: x.sizeOnDisk }));
else if (op === 'collections') out = d.getCollectionNames().sort().map(n => ({ name: n }));
else if (op === 'find') out = d.getCollection(coll).find(parse('{}')).limit(lim).maxTimeMS(10000).toArray();
else if (op === 'count') out = [{ count: d.getCollection(coll).countDocuments(parse('{}'), { maxTimeMS: 10000 }) }];
else if (op === 'aggregate') {
  const p = parse('[]');
  if (!Array.isArray(p) || JSON.stringify(p).match(/"\$(out|merge)"/)) throw new Error('the pipeline must be an array without $out or $merge');
  out = d.getCollection(coll).aggregate(p.concat([{ $limit: lim }]), { maxTimeMS: 10000 }).toArray();
} else if (op === 'insert') out = [d.getCollection(coll).insertOne(parse('{}'))];
else if (op === 'update') { const u = parse('{}'); out = [d.getCollection(coll).updateMany(u.filter || {}, u.update || {})]; }
else if (op === 'delete') out = [d.getCollection(coll).deleteMany(parse('{}'))];
else throw new Error('unknown operation');
print('@@RIVET@@' + EJSON.stringify(out, { relaxed: true }));
`

// ReaderUser is the database account SQL reads run as.
const ReaderUser = "rivet_reader"

// readerSetup returns the statements, run as the add-on's administrator,
// that (re)create the reader account with only read rights and password pw
// (hex, so it needs no quoting) valid until the given time.
func readerSetup(kind, pw string, until time.Time) string {
	switch kind {
	case "postgres":
		// The advisory lock serializes setups that still meet (for example
		// from two panel processes): ALTER ROLE on the same role from two
		// transactions at once fails with "tuple concurrently updated".
		return `SELECT pg_advisory_xact_lock(hashtext('` + ReaderUser + `')); ` +
			`DO $$BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '` + ReaderUser + `') THEN CREATE ROLE ` + ReaderUser + `; END IF; END$$; ` +
			`ALTER ROLE ` + ReaderUser + ` WITH LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '` + pw + `' VALID UNTIL '` + until.UTC().Format("2006-01-02 15:04:05") + `+00'; ` +
			`GRANT pg_read_all_data TO ` + ReaderUser + `; ` +
			`ALTER ROLE ` + ReaderUser + ` SET default_transaction_read_only = on;`
	case "mariadb":
		u := `'` + ReaderUser + `'@'%'`
		return `CREATE USER IF NOT EXISTS ` + u + ` IDENTIFIED BY '` + pw + `'; ` +
			`ALTER USER ` + u + ` IDENTIFIED BY '` + pw + `'; ` +
			`REVOKE ALL PRIVILEGES, GRANT OPTION FROM ` + u + `; ` +
			"GRANT SELECT, SHOW VIEW ON `bot`.* TO " + u + `;`
	}
	return ""
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Query runs q against the add-on kind of bot b.
func (a *AddonQuerier) Query(ctx context.Context, b domain.Bot, kind, password string, q AddonQuery) (AddonQueryResult, error) {
	var res AddonQueryResult
	if a == nil || a.Docker == nil {
		return res, domain.Invalid("database queries need the local Docker runner")
	}
	k, ok := addons.Get(kind)
	if !ok {
		return res, domain.ErrNotFound
	}
	has := false
	for _, x := range b.Addons {
		has = has || x.Kind == kind
	}
	if !has {
		return res, domain.Invalid("this app has no " + k.DisplayName + " add-on")
	}
	write := q.Mode == "write"
	reader := false // a SQL read, run as ReaderUser
	var entry []string
	env := []string{"HOME=/tmp"}
	switch kind {
	case "postgres":
		if strings.TrimSpace(q.Query) == "" || len(q.Query) > 20000 {
			return res, domain.Invalid("enter a SQL query (at most 20000 characters)")
		}
		opts := "-c statement_timeout=10000 -c lock_timeout=3000"
		if write {
			env = append(env, "PGPASSWORD="+password, "PGOPTIONS="+opts, "PGCONNECT_TIMEOUT=5", "RIVET_Q="+q.Query)
			entry = []string{"sh", "-c", `exec psql -X -q -v ON_ERROR_STOP=1 --csv -P footer=off -h postgres -U bot -d bot -c "$RIVET_Q"`}
			break
		}
		opts += " -c default_transaction_read_only=on"
		reader = true
		env = append(env, "PGCONNECT_TIMEOUT=5", "RIVET_OPTS="+opts, "RIVET_Q="+q.Query)
		entry = []string{"sh", "-c", `PGPASSWORD="$RIVET_RPW" PGOPTIONS="$RIVET_OPTS" exec psql -X -q -v ON_ERROR_STOP=1 --csv -P footer=off -h postgres -U ` + ReaderUser + ` -d bot -c "$RIVET_Q"`}
	case "mariadb":
		if strings.TrimSpace(q.Query) == "" || len(q.Query) > 20000 {
			return res, domain.Invalid("enter a SQL query (at most 20000 characters)")
		}
		pre := "SET SESSION max_statement_time=10; "
		if write {
			env = append(env, "MYSQL_PWD="+password, "RIVET_Q="+pre+q.Query)
			entry = []string{"sh", "-c", `exec mariadb --connect-timeout=5 -h mariadb -u bot bot --batch -e "$RIVET_Q"`}
			break
		}
		pre += "SET SESSION TRANSACTION READ ONLY; "
		reader = true
		env = append(env, "RIVET_Q="+pre+q.Query)
		entry = []string{"sh", "-c", `MYSQL_PWD="$RIVET_RPW" exec mariadb --connect-timeout=5 -h mariadb -u ` + ReaderUser + ` bot --batch -e "$RIVET_Q"`}
	case "redis":
		if len(q.Args) == 0 || len(q.Args) > 32 {
			return res, domain.Invalid("enter a Redis command")
		}
		cmd := strings.ToUpper(q.Args[0])
		switch {
		case redisNever[cmd]:
			return res, domain.Invalid(cmd + " is not available here")
		case !write && !redisRead[cmd]:
			return res, domain.Invalid(cmd + " changes data or is not a read command; run it as a change to confirm it")
		}
		for _, x := range q.Args {
			if len(x) > 4096 {
				return res, domain.Invalid("arguments are at most 4096 characters")
			}
		}
		entry = append([]string{"redis-cli", "-h", "redis", "--no-auth-warning"}, q.Args...)
	case "mongodb":
		readOps := map[string]bool{"databases": true, "collections": true, "find": true, "count": true, "aggregate": true}
		writeOps := map[string]bool{"insert": true, "update": true, "delete": true}
		switch {
		case readOps[q.Op]:
		case writeOps[q.Op] && write:
		case writeOps[q.Op]:
			return res, domain.Invalid(q.Op + " changes data; run it as a change to confirm it")
		default:
			return res, domain.Invalid("unknown operation " + q.Op)
		}
		if q.Op != "databases" && !mongoName.MatchString(q.DB) {
			return res, domain.Invalid("choose a database")
		}
		if q.Op != "databases" && q.Op != "collections" && !mongoName.MatchString(q.Coll) {
			return res, domain.Invalid("choose a collection")
		}
		if len(q.JSON) > 20000 {
			return res, domain.Invalid("the filter is at most 20000 characters")
		}
		env = append(env, "RIVET_PW="+password, "RIVET_OP="+q.Op, "RIVET_DB="+q.DB, "RIVET_COLL="+q.Coll, "RIVET_JSON="+q.JSON, "RIVET_SCRIPT="+mongoScript)
		entry = []string{"sh", "-c", `exec mongosh --quiet --host mongodb --username bot --password "$RIVET_PW" --authenticationDatabase admin --eval "$RIVET_SCRIPT"`}
	default:
		return res, domain.Invalid(k.DisplayName + " cannot be queried here")
	}

	start := time.Now()
	timeout := a.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	image, err := a.Docker.ResolveImage(rctx, k.Image)
	if err != nil {
		return res, err
	}
	var code int64
	var out string
	if reader {
		// A reused password can stop working (the add-on's data was reset,
		// or another read just renewed it): renew it and try once more.
		for attempt := 0; ; attempt++ {
			var rpw string
			rpw, err = a.readerPassword(rctx, b, kind, image, password, "")
			if err != nil {
				return res, err
			}
			code, out, err = a.run(rctx, b, image, entry, append(env[:len(env):len(env)], "RIVET_RPW="+rpw), password, rpw)
			if err != nil || attempt > 0 || code == 0 || !readerLoginFailed(out) {
				break
			}
			if _, err = a.readerPassword(rctx, b, kind, image, password, rpw); err != nil {
				return res, err
			}
		}
	} else {
		code, out, err = a.run(rctx, b, image, entry, env, password)
	}
	res.Millis = time.Since(start).Milliseconds()
	if err != nil {
		return res, err
	}
	if len(out) > addonQueryBytes {
		out, res.Truncated = out[:addonQueryBytes], true
	}
	if code != 0 {
		return res, clientError(code, out)
	}
	switch kind {
	case "postgres":
		err = parseDelimited(out, ',', &res)
	case "mariadb":
		err = parseDelimited(out, '\t', &res)
	case "redis":
		res.Text = out
	case "mongodb":
		err = parseMongo(out, &res)
	}
	return res, err
}

// readerPassword returns a working reader password for the add-on, setting
// one up when there is none yet, the current one is due for renewal, or it
// is failed (a password that just did not work). Setups for one database
// run one at a time, and a read waits for a setup in progress.
func (a *AddonQuerier) readerPassword(ctx context.Context, b domain.Bot, kind, image, password, failed string) (string, error) {
	a.readersMu.Lock()
	if a.readers == nil {
		a.readers = map[string]*readerSlot{}
	}
	key := b.ID + "/" + kind
	slot := a.readers[key]
	if slot == nil {
		slot = &readerSlot{}
		a.readers[key] = slot
	}
	a.readersMu.Unlock()

	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.pw != "" && slot.pw != failed && time.Since(slot.issued) < readerReuse {
		return slot.pw, nil
	}
	slot.pw = ""
	rpw, issued := randomHex(24), time.Now()
	env := []string{"HOME=/tmp", "RIVET_PW=" + password, "RIVET_SETUP=" + readerSetup(kind, rpw, issued.Add(readerValid))}
	var entry []string
	switch kind {
	case "postgres":
		env = append(env, "PGCONNECT_TIMEOUT=5")
		entry = []string{"sh", "-c", `PGPASSWORD="$RIVET_PW" PGOPTIONS="-c client_min_messages=warning" exec psql -X -q -v ON_ERROR_STOP=1 -h postgres -U bot -d bot -c "$RIVET_SETUP" >/dev/null`}
	case "mariadb":
		entry = []string{"sh", "-c", `MYSQL_PWD="$RIVET_PW" exec mariadb --connect-timeout=5 -h mariadb -u root -e "$RIVET_SETUP" >/dev/null`}
	default:
		return "", domain.Invalid("no reader account for " + kind)
	}
	code, out, err := a.run(ctx, b, image, entry, env, password, rpw)
	if err != nil {
		return "", err
	}
	if code != 0 {
		return "", clientError(code, out)
	}
	slot.pw, slot.issued = rpw, issued
	return rpw, nil
}

// readerLoginFailed reports whether the client could not sign in as the
// reader account (its password was replaced, expired or the role is gone).
func readerLoginFailed(out string) bool {
	return strings.Contains(out, ReaderUser) &&
		(strings.Contains(out, "password authentication failed") || strings.Contains(out, "does not exist") || strings.Contains(out, "Access denied"))
}

// run starts one disposable client container and returns its exit status
// and output with the given secrets masked.
func (a *AddonQuerier) run(ctx context.Context, b domain.Bot, image string, entry, env []string, secrets ...string) (int64, string, error) {
	user := a.User
	if user == "" {
		user = "65532:65532"
	}
	spec := ContainerSpec{Name: "rivetpanel-query-" + uuid.NewString(), Role: RoleDiagnostic, BotID: b.ID, NodeID: b.NodeID, InstallID: a.InstallID,
		Image: image, Entrypoint: entry, Env: env, User: user, Network: AddonNetwork(b.ID),
		MemoryBytes: addonQueryMemory, NanoCPUs: 500_000_000, PidsLimit: 64, TmpfsBytes: 16 << 20}
	id, err := a.Docker.Create(ctx, spec)
	if err != nil {
		return 0, "", err
	}
	defer func() {
		clean, c := context.WithTimeout(context.Background(), 30*time.Second)
		defer c()
		_ = a.Docker.Remove(clean, id)
	}()
	if err := a.Docker.Start(ctx, id); err != nil {
		return 0, "", err
	}
	code, waitErr := a.Docker.Wait(ctx, id)
	out, _ := a.Docker.Tail(context.Background(), id, 20000)
	for _, s := range secrets {
		if s != "" {
			out = strings.ReplaceAll(out, s, "•••")
		}
	}
	if waitErr != nil {
		if ctx.Err() != nil {
			return 0, out, domain.Invalid("the query did not finish in time")
		}
		return 0, out, waitErr
	}
	return code, out, nil
}

// clientError turns a failed client run into a message for the person.
func clientError(code int64, out string) error {
	msg := strings.TrimSpace(out)
	if msg == "" {
		msg = fmt.Sprintf("the client exited with status %d", code)
	}
	if strings.Contains(msg, "could not translate host name") || strings.Contains(msg, "Unknown server host") || strings.Contains(msg, "ECONNREFUSED") || strings.Contains(msg, "Could not connect") {
		msg += " (is the app started? Its add-ons run while it runs)"
	}
	return domain.Invalid(clipQuery(msg, 2000))
}

func parseDelimited(out string, sep rune, res *AddonQueryResult) error {
	out = strings.TrimRight(out, "\n")
	if strings.TrimSpace(out) == "" {
		res.Text = "The statement ran and returned no rows."
		return nil
	}
	r := csv.NewReader(strings.NewReader(out))
	r.Comma, r.FieldsPerRecord, r.LazyQuotes = sep, -1, true
	if sep == '\t' {
		r.LazyQuotes, r.ReuseRecord = true, false
	}
	recs, err := r.ReadAll()
	if err != nil || len(recs) == 0 {
		res.Text = out // not a result set (for example a command tag)
		return nil
	}
	res.Columns = recs[0]
	for _, row := range recs[1:] {
		if len(res.Rows) == addonQueryRows {
			res.Truncated = true
			break
		}
		res.Rows = append(res.Rows, row)
	}
	return nil
}

func parseMongo(out string, res *AddonQueryResult) error {
	i := strings.LastIndex(out, "@@RIVET@@")
	if i < 0 {
		return domain.Invalid(clipQuery(strings.TrimSpace(out), 2000))
	}
	var docs []json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimSpace(out[i+len("@@RIVET@@"):])), &docs); err != nil {
		return errors.New("unexpected answer from mongosh")
	}
	res.Columns = []string{"document"}
	for _, d := range docs {
		if len(res.Rows) == addonQueryRows {
			res.Truncated = true
			break
		}
		var buf bytes.Buffer
		if json.Indent(&buf, d, "", "  ") != nil {
			buf.Reset()
			buf.Write(d)
		}
		res.Rows = append(res.Rows, []string{buf.String()})
	}
	return nil
}

func clipQuery(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
