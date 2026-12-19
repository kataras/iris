package sessions_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/kataras/iris/v14"
	"github.com/kataras/iris/v14/middleware/sessions"
)

// A MaxAge of 0 ends a session with the request: its cookie is written with
// no value, so no later request can name its record. The redis database
// deleted the record only for a MaxAge below zero, and for 0 it sent SET with
// no expiry, which left a record that nothing reads and nothing removes.

// newMaxAgeZeroStore returns the redis database over a client that records
// its writes, as an unchangedStore so the helpers of the other tests apply.
func newMaxAgeZeroStore(opts sessions.Options) (*unchangedStore, *recordingRedisClient) {
	client := &recordingRedisClient{fakeRedisClient: &fakeRedisClient{data: make(map[string]string)}}

	return &unchangedStore{
		name:       "redis",
		db:         sessions.NewRedisDatabase[unchangedUser](client, opts),
		hasStore:   true,
		takeWrites: client.takeWrites,
		records:    client.records,
		forget:     client.forget,
		write:      "SET ttl=24h0m0s",
	}, client
}

// expectNoStoredRecord fails the test when the store received a SET or holds
// a record.
func expectNoStoredRecord(t *testing.T, client *recordingRedisClient, writes []string) {
	t.Helper()

	if slices.ContainsFunc(writes, func(write string) bool { return strings.HasPrefix(write, "SET") }) {
		t.Fatalf("a session with a MaxAge of 0 was stored: %v", writes)
	}
	if records := client.records(); records != 0 {
		t.Fatalf("expected no record in the store, it holds %d", records)
	}
}

// Options with a MaxAge of 0, which is what a zero sessions.Options{} has:
// every request is a new session, and none of them leaves a record behind.
func TestRedisMaxAgeZeroStoresNoRecord(t *testing.T) {
	opts := staleOptions()
	opts.MaxAge = 0

	store, client := newMaxAgeZeroStore(opts)
	app := newUnchangedApp(t, store.db, nil)

	for range 3 {
		resp := serveSession(app, "/read", "")
		expectBody(t, resp, "visits=0 new=true")
		if cookie := sessionCookie(t, resp); cookie.Value != "" {
			t.Fatalf("expected a session cookie with no value, got %v", resp.Header["Set-Cookie"])
		}
	}

	expectNoStoredRecord(t, client, client.takeWrites())
}

// A handler that sets the MaxAge of a stored session to 0 ends it: the record
// is deleted, as it is for a MaxAge below zero.
func TestRedisMaxAgeZeroDeletesStoredRecord(t *testing.T) {
	store, client := newMaxAgeZeroStore(staleOptions()) // MaxAge is 24 hours.
	app := newUnchangedApp(t, store.db, func(app *iris.Application) {
		app.Get("/end", func(ctx iris.Context) {
			sessions.Get[unchangedUser](ctx).Options.MaxAge = 0
			ctx.WriteString("ended")
		})
	})

	browser := startSession(t, store, app)
	if records := client.records(); records != 1 {
		t.Fatalf("expected the session in the store, it holds %d record(s)", records)
	}

	resp := serveSession(app, "/end", browser.Value)
	expectBody(t, resp, "ended")
	if cookie := sessionCookie(t, resp); cookie.Value != "" {
		t.Fatalf("expected a session cookie with no value, got %v", resp.Header["Set-Cookie"])
	}

	writes := client.takeWrites()
	expectNoStoredRecord(t, client, writes)
	if !slices.Equal(writes, []string{"DEL"}) {
		t.Fatalf("expected the store to receive one delete, got %v", writes)
	}
}
