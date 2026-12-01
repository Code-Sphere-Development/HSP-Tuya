package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const routeStatus = "GET /v1.0/devices/d1/status"

func statusDevice(f *fakeAPI) {
	f.devs = []map[string]any{{"id": "d1", "online": true, "status": []any{map[string]any{"code": "switch_1", "value": true}}}}
}

// TestTokenIsFetchedOnceAndSigned: the first call gets a token, later calls
// reuse it; token and business calls carry the headers the spec lists.
func TestTokenIsFetchedOnceAndSigned(t *testing.T) {
	f := newFakeAPI(t)
	statusDevice(f)
	cl := f.newClient()
	for i := 0; i < 3; i++ {
		if _, err := cl.deviceStatus(context.Background(), "d1"); err != nil {
			t.Fatal(err)
		}
	}
	if g, r := f.tokenCounts(); g != 1 || r != 0 {
		t.Errorf("grants %d, renewals %d, want 1 and 0", g, r)
	}
	if !cl.connected() {
		t.Error("not connected after a token")
	}
	tokenCall := f.callsTo("GET /v1.0/token")[0]
	if tokenCall.Query != "grant_type=1" || tokenCall.Header.Get("access_token") != "" || tokenCall.Header.Get("lang") != "en" {
		t.Errorf("token call = %+v", tokenCall)
	}
	biz := f.callsTo(routeStatus)[0]
	if biz.Header.Get("access_token") == "" || biz.Header.Get("client_id") != testClientID {
		t.Errorf("business call headers = %v", biz.Header)
	}
}

// TestTokenIsRenewedBeforeItExpires: 60 s before the end the refresh token
// is used; a refresh token the cloud rejects leads to a new grant.
func TestTokenIsRenewedBeforeItExpires(t *testing.T) {
	f := newFakeAPI(t)
	statusDevice(f)
	f.expire = 600
	clock := newFakeClock()
	cl := f.newClient()
	cl.now = clock.now
	get := func() {
		t.Helper()
		if _, err := cl.deviceStatus(context.Background(), "d1"); err != nil {
			t.Fatal(err)
		}
	}
	get()
	clock.advance(500 * time.Second) // 100 s left: not yet
	get()
	if g, r := f.tokenCounts(); g != 1 || r != 0 {
		t.Fatalf("early: grants %d, renewals %d", g, r)
	}
	clock.advance(45 * time.Second) // 55 s left: renew
	get()
	if g, r := f.tokenCounts(); g != 1 || r != 1 {
		t.Fatalf("renewal: grants %d, renewals %d", g, r)
	}
	if cl.tok.access != f.valid {
		t.Error("client does not hold the renewed token")
	}

	// the refresh token stops working: a new grant takes its place
	f.mu.Lock()
	f.refresh = "something-else"
	f.mu.Unlock()
	clock.advance(time.Hour)
	get()
	if g, r := f.tokenCounts(); g != 2 || r != 1 {
		t.Errorf("rejected refresh: grants %d, renewals %d, want 2 and 1", g, r)
	}
}

// TestExpiredTokenIsRepeatedOnce: 1010 drops the token, fetches a new one
// and repeats the call exactly once; a second 1010 is returned, not looped.
func TestExpiredTokenIsRepeatedOnce(t *testing.T) {
	f := newFakeAPI(t)
	statusDevice(f)
	cl := f.newClient()
	ctx := context.Background()
	if _, err := cl.deviceStatus(ctx, "d1"); err != nil {
		t.Fatal(err)
	}
	f.invalidate()
	if _, err := cl.deviceStatus(ctx, "d1"); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
	if g, _ := f.tokenCounts(); g != 2 {
		t.Errorf("grants = %d, want 2", g)
	}
	if n := len(f.callsTo(routeStatus)); n != 3 { // ok, rejected, repeated
		t.Errorf("status calls = %d, want 3", n)
	}

	// the cloud keeps answering 1010: one repetition, then the error
	f.force(routeStatus, codeTokenExpired)
	before := len(f.callsTo(routeStatus))
	_, err := cl.deviceStatus(ctx, "d1")
	var ae *apiError
	if !errors.As(err, &ae) || ae.Code != codeTokenExpired {
		t.Fatalf("err = %v, want API error 1010", err)
	}
	if n := len(f.callsTo(routeStatus)) - before; n != 2 {
		t.Errorf("calls for a persistent 1010 = %d, want 2 (original and one repetition)", n)
	}
}

// TestOtherTokenCodesAreRepeatedOnce: 1011, 1012 and 1400 act like 1010.
func TestOtherTokenCodesAreRepeatedOnce(t *testing.T) {
	for _, code := range []int{1011, 1012, 1400} {
		f := newFakeAPI(t)
		statusDevice(f)
		f.forceOnce(routeStatus, code)
		cl := f.newClient()
		if _, err := cl.deviceStatus(context.Background(), "d1"); err != nil {
			t.Errorf("code %d: %v", code, err)
		}
		if g, _ := f.tokenCounts(); g != 2 {
			t.Errorf("code %d: grants = %d, want 2", code, g)
		}
	}
}

// TestErrorTexts: the codes of the spec become plain text, and a wrong
// secret or client ID is reported as such, without a retry loop.
func TestErrorTexts(t *testing.T) {
	for _, tc := range []struct {
		code int
		want string
	}{
		{1004, "signature invalid"},
		{1005, "client ID invalid"},
		{1106, "not linked"},
		{1114, "allow list"},
		{1199, "too many requests"},
		{1110, "too many requests"},
		{28841001, "renew it in the Tuya account"},
		{28841004, "renew it in the Tuya account"},
		{28841101, "not subscribed"},
		{28841106, "not subscribed"},
	} {
		f := newFakeAPI(t)
		statusDevice(f)
		f.force(routeStatus, tc.code)
		_, err := f.newClient().deviceStatus(context.Background(), "d1")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("code %d: error %v, want text %q", tc.code, err, tc.want)
		}
		if n := len(f.callsTo(routeStatus)); n != 1 {
			t.Errorf("code %d: %d calls, want 1", tc.code, n)
		}
	}
	// unknown code: the cloud's own message is kept
	f := newFakeAPI(t)
	statusDevice(f)
	f.force(routeStatus, 4711)
	_, err := f.newClient().deviceStatus(context.Background(), "d1")
	if err == nil || !strings.Contains(err.Error(), "4711") || !strings.Contains(err.Error(), "forced") {
		t.Errorf("unknown code: %v", err)
	}

	// wrong secret: every call is signed wrongly
	f = newFakeAPI(t)
	statusDevice(f)
	cl := newClient(f.srv.URL, testClientID, "wrong-secret")
	if _, err := cl.deviceStatus(context.Background(), "d1"); err == nil || !strings.Contains(err.Error(), "signature invalid") {
		t.Errorf("wrong secret: %v", err)
	} else if strings.Contains(err.Error(), "wrong-secret") {
		t.Error("the error names the secret")
	}
	if cl.connected() {
		t.Error("connected without a token")
	}
	if f.callCount() != 1 {
		t.Errorf("%d calls after a failed token request, want 1", f.callCount())
	}
}

func TestRateLimited(t *testing.T) {
	for code, want := range map[int]bool{1199: true, 1110: true, 1010: false, 2008: false} {
		if got := (&apiError{Code: code}).rateLimited(); got != want {
			t.Errorf("rateLimited(%d) = %v", code, got)
		}
	}
}

// TestErrorsDoNotLeakCredentials: transport errors name neither the URL
// (which holds the refresh token) nor any secret.
func TestErrorsDoNotLeakCredentials(t *testing.T) {
	f := newFakeAPI(t)
	statusDevice(f)
	cl := f.newClient()
	if _, err := cl.deviceStatus(context.Background(), "d1"); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()
	cl.now = func() time.Time { return time.Now().Add(24 * time.Hour) } // the next call renews
	_, err := cl.deviceStatus(context.Background(), "d1")
	if err == nil {
		t.Fatal("no error with the server gone")
	}
	for _, secret := range []string{testSecret, "refresh", "access", "/v1.0/token"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error %q contains %q", err, secret)
		}
	}
}

func TestHTTPErrorStatus(t *testing.T) {
	srv := newStatusServer(http.StatusBadGateway)
	defer srv.Close()
	_, err := newClient(srv.URL, testClientID, testSecret).devices(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Errorf("err = %v", err)
	}
}

// TestInvalidIDsAreRejected: IDs from cloud answers cannot change the path
// or query of a signed call.
func TestInvalidIDsAreRejected(t *testing.T) {
	f := newFakeAPI(t)
	f.devs = []map[string]any{{"id": "good_1-A", "online": true}, {"id": "../x", "online": true}, {"id": "a?b", "online": true},
		{"id": "a,b", "online": true}, {"id": "", "online": true}}
	cl := f.newClient()
	list, err := cl.devices(context.Background())
	if err != nil || len(list) != 1 || list[0].ID != "good_1-A" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	ctx := context.Background()
	before := f.callCount()
	for _, id := range []string{"../x", "a/b", "a?b", "a#b", "a,b", "", "a b"} {
		if _, err := cl.deviceStatus(ctx, id); err == nil {
			t.Errorf("deviceStatus(%q) accepted", id)
		}
		if _, err := cl.specifications(ctx, id); err == nil {
			t.Errorf("specifications(%q) accepted", id)
		}
		if err := cl.sendCommands(ctx, id, []dpCommand{{"a", true}}); err == nil {
			t.Errorf("sendCommands(%q) accepted", id)
		}
		if _, err := cl.batchStatus(ctx, []string{"ok", id}); err == nil {
			t.Errorf("batchStatus(%q) accepted", id)
		}
	}
	if f.callCount() != before {
		t.Error("a call with an invalid ID reached the cloud")
	}
}

// TestInvalidUserIDInTokenAnswer: a uid with path characters is refused.
func TestInvalidUserIDInTokenAnswer(t *testing.T) {
	for _, uid := range []string{"../admin", "a/b", "a?b"} {
		srv := newTokenServer(uid)
		_, err := newClient(srv.URL, testClientID, testSecret).devices(context.Background())
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "invalid user ID") {
			t.Errorf("uid %q: err = %v", uid, err)
		}
	}
}

// TestSignedQueryIsTheSentQuery: the query on the wire is the signed text,
// also for several values and special characters.
func TestSignedQueryIsTheSentQuery(t *testing.T) {
	f := newFakeAPI(t)
	cl := f.newClient()
	_, err := cl.send(context.Background(), http.MethodGet, "/v1.0/echo", map[string][]string{"b": {"x y", "z&1"}, "a": {"1"}}, nil, "")
	if err == nil { // the fake has no such route, but it checks the signature first
		t.Log("unexpected success")
	}
	c := f.callsTo("GET /v1.0/echo")[0]
	if c.Query != "a=1&b=x+y&b=z%261" {
		t.Errorf("query = %q", c.Query)
	}
	var ae *apiError
	if errors.As(err, &ae) && ae.Code == 1004 {
		t.Error("signature rejected: signed and sent text differ")
	}
}

// TestStatusDoesNotWaitForATokenRequest: while a token request hangs,
// connected() answers at once and other callers give up with their context.
func TestStatusDoesNotWaitForATokenRequest(t *testing.T) {
	srv, started, release := hangingTokenServer()
	defer srv.Close()
	cl := newClient(srv.URL, testClientID, testSecret)
	first := make(chan error, 1)
	go func() { _, err := cl.devices(context.Background()); first <- err }()
	<-started

	done := make(chan bool, 1)
	go func() { done <- cl.connected() }()
	select {
	case c := <-done:
		if c {
			t.Error("connected without a token")
		}
	case <-time.After(time.Second):
		t.Fatal("connected() waits for the token request")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	waited := make(chan error, 1)
	go func() { _, err := cl.ensureToken(ctx); waited <- err }()
	select {
	case err := <-waited:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the context's", err)
		}
	case <-time.After(time.Second):
		t.Fatal("a waiting caller ignores its context")
	}
	close(release)
	<-first
}

// TestRenewalKeepsTheUserID: a renewal answer without uid keeps the old one.
func TestRenewalKeepsTheUserID(t *testing.T) {
	f := newFakeAPI(t)
	statusDevice(f)
	f.expire = 600
	clock := newFakeClock()
	cl := f.newClient()
	cl.now = clock.now
	if _, err := cl.devices(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.noUID = true
	f.mu.Unlock()
	clock.advance(time.Hour)
	if _, err := cl.devices(context.Background()); err != nil {
		t.Fatalf("after the renewal: %v", err)
	}
	if _, r := f.tokenCounts(); r != 1 || cl.tok.uid != testUID {
		t.Errorf("renewals %d, uid %q", r, cl.tok.uid)
	}
}

// TestTokenWithoutExpireTimeLivesAWhile: expire_time 0 must not mean "renew
// on every call".
func TestTokenWithoutExpireTimeLivesAWhile(t *testing.T) {
	f := newFakeAPI(t)
	statusDevice(f)
	f.expire = 0
	cl := f.newClient()
	for i := 0; i < 3; i++ {
		if _, err := cl.deviceStatus(context.Background(), "d1"); err != nil {
			t.Fatal(err)
		}
	}
	if g, r := f.tokenCounts(); g != 1 || r != 0 {
		t.Errorf("grants %d, renewals %d, want 1 and 0", g, r)
	}
}

// TestRedirectsAreNotFollowed: a redirect would carry the signed headers to
// another host.
func TestRedirectsAreNotFollowed(t *testing.T) {
	hits := make(chan string, 4)
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { hits <- r.Header.Get("sign") }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/x", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_, err := newClient(srv.URL, testClientID, testSecret).devices(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP 307") {
		t.Errorf("err = %v", err)
	}
	if len(hits) != 0 {
		t.Error("the redirect was followed")
	}
}

func TestLifetimeIsClamped(t *testing.T) {
	for in, want := range map[float64]time.Duration{-5: minTokenLifetime, 0: minTokenLifetime, 10: minTokenLifetime,
		300: minTokenLifetime, 7200: 2 * time.Hour, 1e9: maxTokenLifetime, 1e300: maxTokenLifetime} {
		if got := clampLifetime(in); got != want {
			t.Errorf("clampLifetime(%v) = %v, want %v", in, got, want)
		}
	}
	// a tiny expire_time must not mean "renew on every call"
	f := newFakeAPI(t)
	statusDevice(f)
	f.expire = 10
	cl := f.newClient()
	for i := 0; i < 3; i++ {
		if _, err := cl.deviceStatus(context.Background(), "d1"); err != nil {
			t.Fatal(err)
		}
	}
	if g, r := f.tokenCounts(); g != 1 || r != 0 {
		t.Errorf("grants %d, renewals %d, want 1 and 0", g, r)
	}
}

// TestDeviceListIsPaged: the list of the linked app accounts comes page by
// page; all pages are read, with last_row_key from the previous answer.
func TestDeviceListIsPaged(t *testing.T) {
	f := newFakeAPI(t)
	for i := range 5 {
		f.devs = append(f.devs, map[string]any{"id": fmt.Sprintf("dev%d", i), "name": "d", "online": true})
	}
	f.pageSize = 2
	list, err := f.newClient().devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 5 || list[0].ID != "dev0" || list[4].ID != "dev4" {
		t.Fatalf("list %+v", list)
	}
	calls := f.callsTo("GET /v1.0/iot-01/associated-users/devices")
	if len(calls) != 3 {
		t.Fatalf("%d pages read, want 3", len(calls))
	}
	if !strings.Contains(calls[1].Query, "last_row_key=2") || !strings.Contains(calls[2].Query, "last_row_key=4") {
		t.Errorf("queries %q, %q", calls[1].Query, calls[2].Query)
	}
}

// TestDeviceListStopsOnARepeatedKey: a cloud answer that keeps saying
// has_more with the same key must not page forever, and the partial list
// must not count as the whole list (it would remove devices).
func TestDeviceListStopsOnARepeatedKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1.0/token") {
			fmt.Fprint(w, `{"success":true,"result":{"access_token":"a","refresh_token":"r","expire_time":7200,"uid":"u"}}`)
			return
		}
		fmt.Fprint(w, `{"success":true,"result":{"devices":[{"id":"d1"}],"has_more":true,"last_row_key":"k"}}`)
	}))
	defer srv.Close()
	cl := newClient(srv.URL, testClientID, testSecret)
	if list, err := cl.devices(context.Background()); err == nil {
		t.Fatalf("list %d without error, want an error for a repeated key", len(list))
	}
}

// TestDeviceListRejectsAnOversizedPage: a page larger than requested is an
// error, so the list stays bounded.
func TestDeviceListRejectsAnOversizedPage(t *testing.T) {
	f := newFakeAPI(t)
	for i := range devicePageSize + 1 {
		f.devs = append(f.devs, map[string]any{"id": fmt.Sprintf("dev%d", i)})
	}
	f.pageSize = devicePageSize + 1
	if _, err := f.newClient().devices(context.Background()); err == nil {
		t.Fatal("oversized page accepted")
	}
}
