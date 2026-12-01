package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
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
	grants  int             // tokens issued by /v1.0/token
	renews  int             // tokens issued by a renewal
	valid   string          // the valid access token; "" before the first grant
	refresh string          // the valid refresh token
	expire  int             // expire_time of new tokens, seconds
	noUID   bool            // renewals leave the uid out
	omit    map[string]bool // device IDs the batch status answer leaves out
	ignore  bool            // commands succeed but change nothing (a lagging cloud)
	gate    atomic.Pointer[commandGate]

	devs     []map[string]any  // device list entries (id, online, status ...)
	pageSize int               // device list page size (0: as requested)
	specs    map[string]any    // device id -> result of /specifications
	codes    map[string]int    // "METHOD path" -> forced error code (business calls)
	once     map[string]int    // "METHOD path" -> forced error code for the next call only
	streams  map[string]string // stream type -> URL the allocate call returns
	cmdFail  map[string]string // device id -> code of the DP whose command is rejected with 2008
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{t: t, expire: 7200, omit: map[string]bool{}, specs: map[string]any{}, codes: map[string]int{}, once: map[string]int{},
		cmdFail: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// commandGate holds commands at the door: entered is signaled for each, and
// the command goes on when release is closed.
type commandGate struct {
	entered chan struct{}
	release chan struct{}
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	if g := f.gate.Load(); g != nil && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/commands") {
		g.entered <- struct{}{}
		<-g.release
	}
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
		res := f.tokenResult()
		if f.noUID {
			delete(res, "uid")
		}
		reply(res)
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
	case route == "GET /v1.0/iot-01/associated-users/devices":
		// Paged like the cloud: last_row_key is the index of the next entry.
		size := f.pageSize
		if size <= 0 {
			size, _ = strconv.Atoi(r.URL.Query().Get("size"))
		}
		start, _ := strconv.Atoi(r.URL.Query().Get("last_row_key"))
		end := min(start+size, len(f.devs))
		page := f.devs[start:end]
		if page == nil {
			page = []map[string]any{}
		}
		res := map[string]any{"devices": page, "has_more": end < len(f.devs), "total": len(f.devs)}
		if end < len(f.devs) {
			res["last_row_key"] = strconv.Itoa(end)
		}
		reply(res)
	case route == "GET /v1.0/devices":
		var out []map[string]any
		for _, id := range strings.Split(r.URL.Query().Get("device_ids"), ",") {
			if d := f.device(id); d != nil && !f.omit[id] {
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
	case r.Method == http.MethodPost && len(segs) == 6 && segs[1] == "devices" && segs[3] == "stream" && segs[5] == "allocate":
		if f.device(segs[2]) == nil {
			fail(1106, "permission deny")
			return
		}
		typ, _ := body["type"].(string)
		if u, ok := f.streams[typ]; ok {
			reply(map[string]any{"url": u})
			return
		}
		fail(2008, "type not supported")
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
			if f.ignore {
				break
			}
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

// recSink records what the plugin reports.
type recSink struct {
	mu      sync.Mutex
	devices map[string]pluginsdk.Device
	removed []string
	states  map[string]recState
	nStates int
	logs    []string
}

type recState struct {
	Avail    pluginsdk.Availability
	Reason   string
	Reported map[string]any
}

func newRecSink() *recSink {
	return &recSink{devices: map[string]pluginsdk.Device{}, states: map[string]recState{}}
}

func (s *recSink) UpsertDevice(d pluginsdk.Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.devices[d.ExternalID] = d
	return nil
}

func (s *recSink) RemoveDevice(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removed = append(s.removed, id)
	delete(s.devices, id)
	return nil
}

func (s *recSink) StateWithReason(id string, a pluginsdk.Availability, reason string, reported any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := recState{Avail: a, Reason: reason}
	if reported != nil {
		b, _ := json.Marshal(reported)
		_ = json.Unmarshal(b, &st.Reported)
	}
	s.states[id] = st
	s.nStates++
	return nil
}

func (s *recSink) Logf(level, format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = append(s.logs, level+": "+fmt.Sprintf(format, args...))
}

func (s *recSink) state(id string) recState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[id]
}

func (s *recSink) device(id string) (pluginsdk.Device, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.devices[id]
	return d, ok
}

func (s *recSink) stateCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nStates
}

// everything is all that was reported or logged, as one text.
func (s *recSink) everything() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(struct {
		D map[string]pluginsdk.Device
		S map[string]recState
		R []string
		L []string
	}{s.devices, s.states, s.removed, s.logs})
	return string(b)
}

func (s *recSink) allLogs() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.logs, "\n")
}

func configJSON(t testing.TB, over map[string]any) json.RawMessage {
	t.Helper()
	cfg := map[string]any{"access_id": testClientID, "access_secret": testSecret}
	for k, v := range over {
		cfg[k] = v
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// startedHandler starts a handler against api; polling beyond the first
// cycle only happens on refresh.
func startedHandler(t *testing.T, api *fakeAPI, raw json.RawMessage) (*handler, *recSink) {
	t.Helper()
	h := &handler{baseURL: api.srv.URL, pollEvery: time.Hour}
	out := newRecSink()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if raw == nil {
		raw = configJSON(t, nil)
	}
	if err := h.start(ctx, out, raw); err != nil {
		t.Fatal(err)
	}
	return h, out
}

// waitFor polls cond until it holds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// polled loads all fixtures, starts a handler and waits for the first
// cycle to finish (the devices are read in one block, sorted by ID: the
// water sensor is last).
func polled(t *testing.T, api *fakeAPI) (*handler, *recSink) {
	t.Helper()
	api.load(allFixtures()...)
	h, out := startedHandler(t, api, nil)
	waitFor(t, "first poll", func() bool { return h.cycles.Load() >= 1 })
	return h, out
}

// newTokenServer grants tokens whose user ID is uid.
func newTokenServer(uid string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{
			"access_token": "a", "refresh_token": "r", "expire_time": 7200, "uid": uid}})
	}))
}

// hangingTokenServer answers token requests only after release is closed;
// started is signaled when the first one arrives.
func hangingTokenServer() (srv *httptest.Server, started chan struct{}, release chan struct{}) {
	started, release = make(chan struct{}, 8), make(chan struct{})
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{
			"access_token": "a", "refresh_token": "r", "expire_time": 7200, "uid": "u1"}})
	}))
	return srv, started, release
}

// setOmitted makes the batch status answer leave the device out (or not).
func (f *fakeAPI) setOmitted(id string, omit bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.omit[id] = omit
}

func (f *fakeAPI) setIgnoreCommands(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ignore = v
}

// waitCycles waits until the polling loop has finished n more rounds than
// it had when called; refresh starts them.
func waitCycles(t *testing.T, h *handler, n int64) {
	t.Helper()
	target := h.cycles.Load() + n
	for i := int64(0); i < n; i++ {
		h.requestRefresh()
		want := h.cycles.Load() + 1
		waitFor(t, "a polling round", func() bool { return h.cycles.Load() >= want })
	}
	if h.cycles.Load() < target {
		t.Fatalf("cycles = %d, want at least %d", h.cycles.Load(), target)
	}
}
