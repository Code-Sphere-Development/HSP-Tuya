package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testClientID = "test-client-id"
	testSecret   = "test-secret-0123456789abcdef"
	testUID      = "uid-1"
)

// call is one request the fake API received.
type call struct {
	Method string
	Path   string // path without query
	Query  string
	Header http.Header
	Body   map[string]any
}

// fakeAPI emulates the Tuya OpenAPI with an httptest server. It checks the
// signature of every request like the real cloud (so a wrong signature
// shows up as error 1004) and the access token of business calls (1010).
type fakeAPI struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	calls   []call
	grants  int    // tokens issued by /v1.0/token
	renews  int    // tokens issued by a renewal
	valid   string // the valid access token; "" before the first grant
	refresh string // the valid refresh token
	expire  int    // expire_time of new tokens, seconds

	devs    []map[string]any  // device list entries (id, online, status ...)
	specs   map[string]any    // device id -> result of /specifications
	codes   map[string]int    // "METHOD path" -> forced error code (business calls)
	once    map[string]int    // "METHOD path" -> forced error code for the next call only
	cmdFail map[string]string // device id -> code of the DP whose command is rejected with 2008
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{t: t, expire: 7200, specs: map[string]any{}, codes: map[string]int{}, once: map[string]int{},
		cmdFail: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	body := map[string]any{}
	_ = json.Unmarshal(raw, &body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Header: r.Header.Clone(), Body: body})
	reply := func(result any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "code": 0, "result": result, "t": 1})
	}
	fail := func(code int, msg string) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "code": code, "msg": msg, "t": 1})
	}
	route := r.Method + " " + r.URL.Path

	// signature, as the cloud checks it
	h := r.Header
	target := r.URL.Path
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	token := h.Get("access_token")
	want := sign(testSecret, signParams{ClientID: h.Get("client_id"), AccessToken: token, Time: h.Get("t"),
		Nonce: h.Get("nonce"), Method: r.Method, Path: target, Body: raw})
	switch {
	case h.Get("client_id") != testClientID:
		fail(1005, "clientId is invalid")
		return
	case h.Get("sign") != want || h.Get("sign_method") != "HMAC-SHA256" || len(h.Get("t")) != 13 || h.Get("nonce") == "":
		fail(1004, "sign invalid")
		return
	}

	switch {
	case route == "GET /v1.0/token":
		f.grants++
		f.issue("grant")
		reply(f.tokenResult())
		return
	case strings.HasPrefix(r.URL.Path, "/v1.0/token/"):
		if strings.TrimPrefix(r.URL.Path, "/v1.0/token/") != f.refresh {
			fail(1012, "refresh token invalid")
			return
		}
		f.renews++
		f.issue("renew")
		reply(f.tokenResult())
		return
	}

	// business calls
	if token == "" || token != f.valid {
		fail(codeTokenExpired, "token invalid")
		return
	}
	if code := f.once[route]; code != 0 {
		delete(f.once, route)
		fail(code, "forced once")
		return
	}
	if code := f.codes[route]; code != 0 {
		fail(code, "forced")
		return
	}
	segs := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // v1.0 devices {id} status
	switch {
	case route == "GET /v1.0/users/"+testUID+"/devices":
		reply(f.devs)
	case route == "GET /v1.0/devices":
		var out []map[string]any
		for _, id := range strings.Split(r.URL.Query().Get("device_ids"), ",") {
			if d := f.device(id); d != nil {
				out = append(out, d)
			}
		}
		reply(map[string]any{"devices": out, "total": len(out)})
	case r.Method == http.MethodGet && len(segs) == 4 && segs[1] == "devices" && segs[3] == "specifications":
		if s, ok := f.specs[segs[2]]; ok {
			reply(s)
			return
		}
		fail(1106, "permission deny")
	case r.Method == http.MethodGet && len(segs) == 4 && segs[1] == "devices" && segs[3] == "status":
		if d := f.device(segs[2]); d != nil {
			reply(d["status"])
			return
		}
		fail(1106, "permission deny")
	case r.Method == http.MethodPost && len(segs) == 4 && segs[1] == "devices" && segs[3] == "commands":
		d := f.device(segs[2])
		cmds, _ := body["commands"].([]any)
		if d == nil || len(cmds) == 0 {
			fail(1106, "permission deny")
			return
		}
		for _, c := range cmds {
			cm, _ := c.(map[string]any)
			if code, _ := cm["code"].(string); code == f.cmdFail[segs[2]] {
				fail(codeBadCommand, "command or value not support")
				return
			}
		}
		for _, c := range cmds {
			cm, _ := c.(map[string]any)
			setStatus(d, cm["code"].(string), cm["value"])
		}
		reply(true)
	default:
		fail(404, "unknown route "+route)
	}
}

func (f *fakeAPI) issue(kind string) {
	n := f.grants + f.renews
	f.valid = kind + "-access-" + strconv.Itoa(n)
	f.refresh = kind + "-refresh-" + strconv.Itoa(n)
}

func (f *fakeAPI) tokenResult() map[string]any {
	return map[string]any{"access_token": f.valid, "refresh_token": f.refresh, "expire_time": f.expire, "uid": testUID}
}

// device finds a device entry by ID (the caller holds f.mu).
func (f *fakeAPI) device(id string) map[string]any {
	for _, d := range f.devs {
		if d["id"] == id {
			return d
		}
	}
	return nil
}

// setStatus sets (or adds) the value of a DP in a device entry.
func setStatus(d map[string]any, code string, value any) {
	list, _ := d["status"].([]any)
	for _, e := range list {
		if m := e.(map[string]any); m["code"] == code {
			m["value"] = value
			return
		}
	}
	d["status"] = append(list, map[string]any{"code": code, "value": value})
}

// setDP changes a DP value in the cloud's view of a device.
func (f *fakeAPI) setDP(id, code string, value any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	setStatus(f.device(id), code, value)
}

func (f *fakeAPI) setOnline(id string, online bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.device(id)["online"] = online
}

// invalidate makes the current access token invalid, as the cloud does
// early at times.
func (f *fakeAPI) invalidate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.valid = "invalidated"
}

func (f *fakeAPI) force(route string, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code == 0 {
		delete(f.codes, route)
		return
	}
	f.codes[route] = code
}

func (f *fakeAPI) forceOnce(route string, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.once[route] = code
}

// callsTo returns the calls to "METHOD path", oldest first.
func (f *fakeAPI) callsTo(route string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.Method+" "+c.Path == route {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeAPI) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeAPI) tokenCounts() (grants, renews int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.grants, f.renews
}

func (f *fakeAPI) newClient() *client {
	return newClient(f.srv.URL, testClientID, testSecret)
}

// fakeClock is a settable time source for the client.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)} }

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// newStatusServer answers every request with the given HTTP status.
func newStatusServer(status int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "forced", status)
	}))
}
