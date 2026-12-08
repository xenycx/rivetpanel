package runner

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/xenycx/rivetpanel/internal/domain"
)

func queryBot(kinds ...string) domain.Bot {
	b := domain.Bot{ID: "11111111-1111-1111-1111-111111111111", NodeID: domain.LocalNodeID}
	for _, k := range kinds {
		b.Addons = append(b.Addons, domain.BotAddon{Kind: k})
	}
	return b
}

func TestAddonQueryPostgresReadOnly(t *testing.T) {
	f := newFake()
	var spec ContainerSpec
	var specs []ContainerSpec
	f.onCreate = func(s ContainerSpec) { spec = s; specs = append(specs, s) }
	f.tail = "id,name\n1,alpha\n2,\"be,ta\"\n"
	q := &AddonQuerier{Docker: f}
	res, err := q.Query(context.Background(), queryBot("postgres"), "postgres", "s3cret", AddonQuery{Mode: "read", Query: "select id, name from t; -- \"$(rm -rf /)\""})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Columns) != 2 || len(res.Rows) != 2 || res.Rows[1][1] != "be,ta" {
		t.Fatalf("%+v", res)
	}
	if len(specs) != 2 {
		t.Fatalf("want a setup run and a query run, got %d", len(specs))
	}
	// The reader is set up as the add-on's account in its own run, with an
	// advisory lock so two setups never alter the role at the same moment.
	setup := strings.Join(specs[0].Env, "\n")
	if !strings.Contains(setup, "RIVET_PW=s3cret") || !strings.Contains(setup, "pg_advisory_xact_lock") ||
		!strings.Contains(setup, "GRANT pg_read_all_data TO "+ReaderUser) || !strings.Contains(setup, "NOSUPERUSER") {
		t.Fatalf("setup env: %s", setup)
	}
	// Reads run as the reader account, which a query cannot switch out of:
	// it holds only read rights, whatever the session settings say.
	env := strings.Join(spec.Env, "\n")
	entry := strings.Join(spec.Entrypoint, " ")
	if !strings.Contains(env, "default_transaction_read_only=on") || !strings.Contains(env, "RIVET_RPW=") ||
		!strings.Contains(entry, "-U "+ReaderUser) || !strings.Contains(entry, `PGPASSWORD="$RIVET_RPW"`) {
		t.Fatalf("env: %s\nentry: %s", env, entry)
	}
	if strings.Contains(env, "s3cret") || strings.Contains(entry, "s3cret") {
		t.Fatal("the read must not get the add-on's password")
	}
	// A read soon after reuses the reader instead of altering it again.
	specs = nil
	if _, err := q.Query(context.Background(), queryBot("postgres"), "postgres", "s3cret", AddonQuery{Mode: "read", Query: "select 1"}); err != nil || len(specs) != 1 {
		t.Fatalf("err=%v runs=%d", err, len(specs))
	}
	// The query travels in the environment, never in the command line.
	if strings.Contains(strings.Join(spec.Entrypoint, " "), "select") || spec.Network != AddonNetwork(queryBot().ID) || spec.WorkspaceHostPath != "" || spec.MemoryBytes > 128<<20 {
		t.Fatalf("%+v", spec)
	}
	if len(f.conts) != 0 {
		t.Fatal("the client container was not removed")
	}

	// Confirmed writes run as the add-on's own account.
	q.Query(context.Background(), queryBot("postgres"), "postgres", "s3cret", AddonQuery{Mode: "write", Query: "delete from t"})
	if strings.Contains(strings.Join(spec.Env, "\n"), "read_only") || strings.Contains(strings.Join(spec.Entrypoint, " "), ReaderUser) {
		t.Fatal("write mode kept read-only")
	}
}

func TestAddonQueryMariaDBReadsAsReader(t *testing.T) {
	f := newFake()
	var spec ContainerSpec
	f.onCreate = func(s ContainerSpec) { spec = s }
	f.tail = "id\n1\n"
	q := &AddonQuerier{Docker: f}
	if _, err := q.Query(context.Background(), queryBot("mariadb"), "mariadb", "s3cret", AddonQuery{Mode: "read", Query: "SET SESSION TRANSACTION READ WRITE; DELETE FROM t"}); err != nil {
		t.Fatal(err)
	}
	env := strings.Join(f.created[0].Env, "\n")
	entry := strings.Join(spec.Entrypoint, " ")
	if !strings.Contains(env, "GRANT SELECT, SHOW VIEW ON `bot`.* TO '"+ReaderUser+"'@'%'") || !strings.Contains(env, "REVOKE ALL PRIVILEGES") ||
		!strings.Contains(entry, "-u "+ReaderUser) || strings.Contains(entry, "-u bot") {
		t.Fatalf("env: %s\nentry: %s", env, entry)
	}
	q.Query(context.Background(), queryBot("mariadb"), "mariadb", "s3cret", AddonQuery{Mode: "write", Query: "DELETE FROM t"})
	if strings.Contains(strings.Join(spec.Entrypoint, " "), ReaderUser) {
		t.Fatal("a confirmed change must run as the add-on's account")
	}
}

func TestAddonQueryGuards(t *testing.T) {
	f := newFake()
	q := &AddonQuerier{Docker: f}
	ctx := context.Background()
	cases := []struct {
		kind string
		q    AddonQuery
	}{
		{"postgres", AddonQuery{Mode: "read", Query: " "}},
		{"redis", AddonQuery{Mode: "read", Args: []string{"FLUSHALL"}}},
		{"redis", AddonQuery{Mode: "write", Args: []string{"CONFIG", "SET", "dir", "/tmp"}}},
		{"mongodb", AddonQuery{Mode: "read", Op: "delete", DB: "app", Coll: "users"}},
		{"mongodb", AddonQuery{Mode: "read", Op: "find", DB: "app", Coll: "../x"}},
	}
	for _, c := range cases {
		if _, err := q.Query(ctx, queryBot(c.kind), c.kind, "pw", c.q); err == nil {
			t.Errorf("%s %+v accepted", c.kind, c.q)
		}
	}
	if _, err := q.Query(ctx, queryBot("redis"), "postgres", "pw", AddonQuery{Mode: "read", Query: "select 1"}); err == nil {
		t.Error("queried an add-on the app does not have")
	}
	if len(f.specs) != 0 {
		t.Fatal("a refused query started a container")
	}
}

func TestAddonQueryErrorsHidePassword(t *testing.T) {
	f := newFake()
	f.onCreate = func(s ContainerSpec) {}
	f.tail = "FATAL: password authentication failed for user bot (s3cret)"
	f.builderExit = 2
	q := &AddonQuerier{Docker: f}
	f.onStart = func(id string) {
		f.mu.Lock()
		f.conts[id].ExitCode = 2
		f.mu.Unlock()
	}
	_, err := q.Query(context.Background(), queryBot("postgres"), "postgres", "s3cret", AddonQuery{Mode: "read", Query: "select 1"})
	if err == nil || strings.Contains(err.Error(), "s3cret") || !strings.Contains(err.Error(), "•••") {
		t.Fatalf("err = %v", err)
	}
}

// Reads that arrive together set the reader up once and all use the same
// password, so none fails with "tuple concurrently updated" or a password
// another read replaced.
func TestAddonQueryConcurrentReadsShareReader(t *testing.T) {
	f := newFake()
	var mu sync.Mutex
	var setups int
	pws := map[string]bool{}
	f.onCreate = func(s ContainerSpec) {
		mu.Lock()
		defer mu.Unlock()
		for _, e := range s.Env {
			if strings.HasPrefix(e, "RIVET_SETUP=") {
				setups++
			}
			if strings.HasPrefix(e, "RIVET_RPW=") {
				pws[e] = true
			}
		}
	}
	f.tail = "n\n1\n"
	q := &AddonQuerier{Docker: f}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := q.Query(context.Background(), queryBot("postgres"), "postgres", "s3cret", AddonQuery{Mode: "read", Query: "select 1"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if setups != 1 || len(pws) != 1 {
		t.Fatalf("setups=%d passwords=%d", setups, len(pws))
	}
}

// A reader password that stops working (the data was reset) is renewed and
// the read tried once more.
func TestAddonQueryRenewsRejectedReader(t *testing.T) {
	f := newFake()
	f.tail = "n\n1\n"
	q := &AddonQuerier{Docker: f}
	if _, err := q.Query(context.Background(), queryBot("postgres"), "postgres", "s3cret", AddonQuery{Mode: "read", Query: "select 1"}); err != nil {
		t.Fatal(err)
	}
	var runs int
	f.onCreate = func(s ContainerSpec) { runs++ }
	fail := true
	f.onStart = func(id string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if fail && !strings.Contains(strings.Join(f.specs[id].Env, "\n"), "RIVET_SETUP=") {
			fail = false
			f.conts[id].ExitCode = 2
			f.tail = `psql: error: FATAL:  password authentication failed for user "` + ReaderUser + `"`
			return
		}
		f.tail = "n\n1\n"
	}
	res, err := q.Query(context.Background(), queryBot("postgres"), "postgres", "s3cret", AddonQuery{Mode: "read", Query: "select 1"})
	if err != nil || len(res.Rows) != 1 || runs != 3 {
		t.Fatalf("res=%+v err=%v runs=%d", res, err, runs)
	}
}

func TestParseMongo(t *testing.T) {
	var res AddonQueryResult
	if err := parseMongo(`noise\n@@RIVET@@[{"_id":"1","n":2}]`, &res); err != nil || len(res.Rows) != 1 || !strings.Contains(res.Rows[0][0], `"n": 2`) {
		t.Fatalf("%+v %v", res, err)
	}
}
