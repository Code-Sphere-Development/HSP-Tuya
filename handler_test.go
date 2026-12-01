package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

const (
	routeList   = "GET /v1.0/iot-01/associated-users/devices"
	routeBatch  = "GET /v1.0/devices"
	routeSpecs  = "GET /v1.0/devices/light1/specifications"
	routeLight  = "POST /v1.0/devices/light1/commands"
	routeCover  = "POST /v1.0/devices/curtain1/commands"
	routeSocket = "POST /v1.0/devices/plug1/commands"
)

func TestFirstPollReportsDevicesAndStates(t *testing.T) {
	api := newFakeAPI(t)
	_, out := polled(t, api)
	for _, fx := range allFixtures() {
		d, ok := out.device(fx.id())
		if !ok || len(d.Capabilities) == 0 {
			t.Errorf("device %s not reported", fx.id())
		}
	}
	if st := out.state("light1/light"); st.Avail != pluginsdk.Available ||
		!reflect.DeepEqual(st.Reported, map[string]any{"on": true, "brightness": 50.0, "color_temp": 4600.0, "color": "#00ff00"}) {
		t.Errorf("light = %+v", st)
	}
	if st := out.state("plug1/cur_power"); st.Reported["value"] != 123.4 {
		t.Errorf("cur_power = %+v", st)
	}
	if st := out.state("ths1/va_temperature"); st.Reported["value"] != 21.5 {
		t.Errorf("temperature = %+v", st)
	}
	// every device's specifications were read once
	for _, fx := range allFixtures() {
		if n := len(api.callsTo("GET /v1.0/devices/" + fx.id() + "/specifications")); n != 1 {
			t.Errorf("%s: %d specification calls", fx.id(), n)
		}
	}
}

// TestOfflineDeviceIsUnavailable: online false -> unavailable without
// values; back online -> available again.
func TestOfflineDeviceIsUnavailable(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	api.setOnline("light1", false)
	waitCycles(t, h, 1)
	if st := out.state("light1/light"); st.Avail != pluginsdk.Unavailable || st.Reason != pluginsdk.ReasonNoResponse || st.Reported != nil {
		t.Errorf("offline light = %+v", st)
	}
	if st := out.state("plug1/switch_1"); st.Avail != pluginsdk.Available {
		t.Errorf("another device was affected: %+v", st)
	}
	api.setOnline("light1", true)
	h.requestRefresh()
	waitFor(t, "available", func() bool { return out.state("light1/light").Avail == pluginsdk.Available })
}

// TestStatusInBlocksOfTwenty: 45 devices take three status calls of 20, 20
// and 5 devices.
func TestStatusInBlocksOfTwenty(t *testing.T) {
	api := newFakeAPI(t)
	var fxs []fixture
	for i := 0; i < 45; i++ {
		fn := []m{boolDP("switch_1")}
		fxs = append(fxs, newFixture(fmt.Sprintf("dev%03d", i), "Dev", "kg", "Switch", fn, fn, "switch_1", true))
	}
	api.load(fxs...)
	_, out := startedHandler(t, api, nil)
	waitFor(t, "all devices", func() bool { return out.state("dev044/switch_1").Avail == pluginsdk.Available })
	var sizes []int
	for _, c := range api.callsTo(routeBatch) {
		sizes = append(sizes, len(strings.Split(strings.TrimPrefix(c.Query, "device_ids="), ",")))
	}
	if !reflect.DeepEqual(sizes, []int{20, 20, 5}) {
		t.Errorf("block sizes = %v, want [20 20 5]", sizes)
	}
}

// TestOnlyChangesAreReported: an unchanged poll sends nothing; one changed
// DP sends one state.
func TestOnlyChangesAreReported(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	n := out.stateCount()
	waitCycles(t, h, 1)
	if got := out.stateCount(); got != n {
		t.Errorf("%d reports after an unchanged poll", got-n)
	}
	api.setDP("plug1", "switch_2", true)
	h.requestRefresh()
	waitFor(t, "changed state", func() bool { return out.state("plug1/switch_2").Reported["on"] == true })
	if got := out.stateCount(); got != n+1 {
		t.Errorf("%d reports after one change, want 1", got-n)
	}
}

// TestSubscriptionExpired: the plain-text error shows in the status; the
// plugin does not loop but waits for the next poll.
func TestSubscriptionExpired(t *testing.T) {
	api := newFakeAPI(t)
	api.load(fxLight())
	api.force(routeList, 28841002)
	h, out := startedHandler(t, api, nil)
	waitFor(t, "first round", func() bool { return h.cycles.Load() >= 1 })
	st := h.status()
	if e, _ := st["last_error"].(string); !strings.Contains(e, "28841002") || !strings.Contains(e, "renew it in the Tuya account") {
		t.Errorf("last_error = %q", e)
	}
	if st["last_success"] != "" || st["devices"] != 0 {
		t.Errorf("status = %v", st)
	}
	if n := len(api.callsTo(routeList)); n != 1 {
		t.Errorf("%d device list calls, want 1 (no loop)", n)
	}
	if !strings.Contains(out.allLogs(), "renew it in the Tuya account") {
		t.Errorf("logs = %q", out.allLogs())
	}
	// the subscription is renewed: the next refresh recovers
	api.force(routeList, 0)
	h.cycle(context.Background(), h.cl, true, h.b.currentEpoch())
	if out.state("light1/light").Avail != pluginsdk.Available {
		t.Error("no recovery")
	}
	if h.status()["last_success"] == "" || h.status()["last_error"] != "" {
		t.Errorf("after recovery: %v", h.status())
	}
}

// TestFailedStatusKeepsTheStateUntilItPersists: one or two failed rounds do
// not flap the devices; the third marks them unavailable; recovery follows.
func TestFailedStatusKeepsTheStateUntilItPersists(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	api.force(routeBatch, 1106)
	for i := 1; i <= 2; i++ {
		waitCycles(t, h, 1)
		if st := out.state("light1/light"); st.Avail != pluginsdk.Available {
			t.Fatalf("after %d failed rounds: %+v", i, st)
		}
	}
	waitCycles(t, h, 1)
	if st := out.state("light1/light"); st.Avail != pluginsdk.Unavailable || st.Reason != reasonCloudError {
		t.Errorf("after 3 failed rounds: %+v", st)
	}
	if e, _ := h.health.get(); !strings.Contains(e, "not linked") {
		t.Errorf("last_error = %q", e)
	}
	api.force(routeBatch, 0)
	waitCycles(t, h, 1)
	if st := out.state("light1/light"); st.Avail != pluginsdk.Available {
		t.Errorf("after recovery: %+v", st)
	}
	if h.status()["last_error"] != "" {
		t.Errorf("last_error after recovery = %v", h.status()["last_error"])
	}
}

// TestMissingFromBatchBecomesUnavailable: a device the answer leaves out
// does not stay available for ever.
func TestMissingFromBatchBecomesUnavailable(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	api.setOmitted("plug1", true)
	for i := 1; i <= 2; i++ {
		waitCycles(t, h, 1)
		if out.state("plug1/switch_1").Avail != pluginsdk.Available {
			t.Fatalf("unavailable after %d rounds", i)
		}
	}
	waitCycles(t, h, 1)
	if st := out.state("plug1/switch_1"); st.Avail != pluginsdk.Unavailable || st.Reason != reasonCloudError {
		t.Errorf("plug1 = %+v", st)
	}
	if st := out.state("light1/light"); st.Avail != pluginsdk.Available {
		t.Errorf("another device: %+v", st)
	}
	api.setOmitted("plug1", false)
	waitCycles(t, h, 1)
	if out.state("plug1/switch_1").Avail != pluginsdk.Available {
		t.Error("not available again")
	}
}

// TestRateLimitSkipsOneRound: after 1199 the next round is skipped, the
// one after polls again.
func TestRateLimitSkipsOneRound(t *testing.T) {
	api := newFakeAPI(t)
	api.load(fxLight())
	api.force(routeBatch, 1199)
	h, out := startedHandler(t, api, nil)
	waitFor(t, "limited poll", func() bool { return len(api.callsTo(routeBatch)) == 1 })
	waitFor(t, "first round", func() bool { return h.cycles.Load() >= 1 })
	waitCycles(t, h, 1) // the skipped round counts as a round
	if n := len(api.callsTo(routeBatch)); n != 1 {
		t.Fatalf("%d status calls, the round after the limit was not skipped", n)
	}
	api.force(routeBatch, 0)
	waitCycles(t, h, 1)
	if out.state("light1/light").Avail != pluginsdk.Available {
		t.Error("no poll after the pause")
	}
	if n := len(api.callsTo(routeBatch)); n != 2 {
		t.Errorf("%d status calls, want 2", n)
	}
}

// TestSpecificationsFailureIsRetried: without specifications the device is
// still reported from its status (read-only); the next device list reads
// them again.
func TestSpecificationsFailureIsRetried(t *testing.T) {
	api := newFakeAPI(t)
	api.load(fxLight())
	api.force(routeSpecs, 1106)
	h, out := startedHandler(t, api, nil)
	waitFor(t, "device", func() bool { return out.state("light1/switch_led").Avail == pluginsdk.Available })
	if _, ok := out.device("light1"); !ok {
		t.Fatal("device not reported")
	}
	if _, ok := capabilityOf(out, "light1", "light"); ok {
		t.Error("a light without specifications")
	}
	if !strings.Contains(out.allLogs(), "specifications of device light1") {
		t.Errorf("logs = %q", out.allLogs())
	}
	api.force(routeSpecs, 0)
	h.cycle(context.Background(), h.cl, true, h.b.currentEpoch())
	if _, ok := capabilityOf(out, "light1", "light"); !ok {
		t.Error("no light after the specifications became readable")
	}
	if len(api.callsTo(routeSpecs)) != 2 {
		t.Errorf("%d specification calls, want 2", len(api.callsTo(routeSpecs)))
	}
	h.cycle(context.Background(), h.cl, true, h.b.currentEpoch()) // known now: not read again
	if len(api.callsTo(routeSpecs)) != 2 {
		t.Error("specifications read again for a known device")
	}
}

func capabilityOf(out *recSink, id, key string) (pluginsdk.Capability, bool) {
	d, _ := out.device(id)
	for _, c := range d.Capabilities {
		if c.Key == key {
			return c, true
		}
	}
	return pluginsdk.Capability{}, false
}

// TestDeviceListChanges: a new device is reported (its specifications read
// once), a vanished one removed.
func TestDeviceListChanges(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	api.mu.Lock()
	api.devs = api.devs[1:] // light1 is first in the fixtures
	api.mu.Unlock()
	fn := []m{boolDP("switch_1")}
	api.load(newFixture("new1", "New plug", "cz", "Plug", fn, fn, "switch_1", false))
	h.cycle(context.Background(), h.cl, true, h.b.currentEpoch())
	if !reflect.DeepEqual(out.removed, []string{"light1"}) {
		t.Errorf("removed = %v", out.removed)
	}
	if _, ok := out.device("new1"); !ok {
		t.Error("new device not reported")
	}
	if st := out.state("new1/switch_1"); st.Avail != pluginsdk.Available {
		t.Errorf("new device state = %+v", st)
	}
	if n := len(api.callsTo("GET /v1.0/devices/new1/specifications")); n != 1 {
		t.Errorf("%d specification calls for the new device", n)
	}
}

// TestNewDPUpsertsDeviceAgain: a DP the device starts to report becomes a
// capability; an unchanged device is not upserted again.
func TestNewDPUpsertsDeviceAgain(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	if _, ok := capabilityOf(out, "ths1", "pm25_value"); ok {
		t.Fatal("pm25_value before it is reported")
	}
	api.setDP("ths1", "pm25_value", 12)
	h.requestRefresh()
	waitFor(t, "new capability", func() bool { _, ok := capabilityOf(out, "ths1", "pm25_value"); return ok })
	waitFor(t, "its state", func() bool { return out.state("ths1/pm25_value").Reported["value"] == 12.0 })
}

// TestNothingLeaks: neither the secret, a token nor the local_key shows up
// in anything reported, logged or returned by the status action.
func TestNothingLeaks(t *testing.T) {
	api := newFakeAPI(t)
	api.force(routeSpecs, 1106) // provoke an error line as well
	h, out := polled(t, api)
	api.mu.Lock()
	tokens := []string{api.valid, api.refresh}
	api.mu.Unlock()
	st, _ := json.Marshal(h.status())
	all := out.everything() + string(st)
	for _, secret := range append(tokens, testSecret, testLocalKey, "203.0.113.7") {
		if secret == "" || strings.Contains(all, secret) {
			t.Errorf("%q found in what the plugin reported", secret)
		}
	}
}

// --- configuration and actions --------------------------------------------

func TestNotConfiguredCallsNothing(t *testing.T) {
	api := newFakeAPI(t)
	for _, raw := range []json.RawMessage{json.RawMessage(`{}`), json.RawMessage(`{"access_id":"x"}`),
		json.RawMessage(`{"access_id":"x","access_secret":"` + testSecret + `","region":"mars"}`)} {
		h, out := startedHandler(t, api, raw)
		if h.requestRefresh() || h.status()["configured"] != false {
			t.Errorf("config %s: configured", raw)
		}
		if logs := out.allLogs(); !strings.Contains(logs, "not configured") || strings.Contains(logs, testSecret) {
			t.Errorf("config %s: logs = %q", raw, logs)
		}
	}
	if n := api.callCount(); n != 0 {
		t.Errorf("%d calls without a configuration", n)
	}
}

func TestConfigChanged(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	grants, _ := api.tokenCounts()

	// the same configuration does nothing
	if err := h.ConfigChanged(context.Background(), configJSON(t, nil)); err != nil {
		t.Fatal(err)
	}
	// a different one starts again with a new token
	if err := h.ConfigChanged(context.Background(), configJSON(t, map[string]any{"poll_seconds": 60})); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "new login", func() bool { g, _ := api.tokenCounts(); return g == grants+1 })

	// an invalid one stops polling and makes the devices unavailable
	err := h.ConfigChanged(context.Background(), json.RawMessage(`{"access_id":"x","access_secret":"`+testSecret+`","poll_seconds":1}`))
	if err == nil || strings.Contains(err.Error(), testSecret) {
		t.Errorf("err = %v", err)
	}
	if st := out.state("light1/light"); st.Avail != pluginsdk.Unavailable || st.Reason != "not_configured" {
		t.Errorf("after invalid config: %+v", st)
	}
	if h.status()["configured"] != false || h.status()["connected"] != false {
		t.Errorf("status = %v", h.status())
	}
}

func TestActions(t *testing.T) {
	api := newFakeAPI(t)
	h, _ := polled(t, api)
	raw, err := h.Action(context.Background(), "status", nil)
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Configured  bool   `json:"configured"`
		Connected   bool   `json:"connected"`
		Devices     int    `json:"devices"`
		LastError   string `json:"last_error"`
		LastSuccess string `json:"last_success"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if !st.Configured || !st.Connected || st.Devices != len(allFixtures()) || st.LastError != "" {
		t.Errorf("status = %+v", st)
	}
	if _, err := time.Parse(time.RFC3339, st.LastSuccess); err != nil {
		t.Errorf("last_success = %q", st.LastSuccess)
	}
	before := len(api.callsTo(routeBatch))
	raw, err = h.Action(context.Background(), "refresh", nil)
	if err != nil || string(raw) != `{"requested":true}` {
		t.Errorf("refresh = %s, %v", raw, err)
	}
	waitFor(t, "refresh poll", func() bool { return len(api.callsTo(routeBatch)) > before })
	var pe *pluginsdk.Error
	if _, err := h.Action(context.Background(), "nope", nil); !errors.As(err, &pe) || pe.Code != "unknown_action" {
		t.Errorf("unknown action: %v", err)
	}
	if _, _, err := h.Snapshot(context.Background(), "x"); !errors.As(err, &pe) || pe.Code != "unsupported" {
		t.Errorf("snapshot: %v", err)
	}
}

// --- commands through the handler -----------------------------------------

func commandBodies(api *fakeAPI, route string) []any {
	var out []any
	for _, c := range api.callsTo(route) {
		out = append(out, c.Body["commands"])
	}
	return out
}

func TestCommandIsSentAndStateReread(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	ctx := context.Background()
	if err := h.Command(ctx, "light1/light", "set_brightness", map[string]any{"value": 100.0}); err != nil {
		t.Fatal(err)
	}
	want := []any{[]any{
		map[string]any{"code": "switch_led", "value": true},
		map[string]any{"code": "bright_value_v2", "value": 1000.0}}}
	if got := commandBodies(api, routeLight); !reflect.DeepEqual(got, want) {
		t.Errorf("commands = %v, want %v", got, want)
	}
	// the device was read again at once: the new brightness is reported
	if st := out.state("light1/light"); st.Reported["brightness"] != 100.0 {
		t.Errorf("state after the command = %+v", st)
	}
	if len(api.callsTo("GET /v1.0/devices/light1/status")) != 1 {
		t.Error("device not read again after the command")
	}
	for _, c := range api.callsTo(routeLight) {
		if c.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q", c.Header.Get("Content-Type"))
		}
	}

	// scale on the way back: 22.2 on a thermostat with scale 1, step 5
	if err := h.Command(ctx, "therm1/climate", "set_target_temperature", map[string]any{"value": 22.2}); err != nil {
		t.Fatal(err)
	}
	if st := out.state("therm1/climate"); st.Reported["target_temperature"] != 22.0 {
		t.Errorf("thermostat = %+v", st)
	}

	// cover and select
	if err := h.Command(ctx, "curtain1/cover", "close", nil); err != nil {
		t.Fatal(err)
	}
	if got := commandBodies(api, routeCover); !reflect.DeepEqual(got, []any{[]any{map[string]any{"code": "control", "value": "close"}}}) {
		t.Errorf("cover commands = %v", got)
	}
	if err := h.Command(ctx, "misc1/work_profile", "select_option", map[string]any{"option": "boost"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "select state", func() bool { return out.state("misc1/work_profile").Reported["option"] == "boost" })
	if err := h.Command(ctx, "plug1/switch_2", "toggle", nil); err != nil {
		t.Fatal(err)
	}
	if st := out.state("plug1/switch_2"); st.Reported["on"] != true {
		t.Errorf("switch_2 after toggle = %+v", st)
	}
}

func TestCommandErrorCodes(t *testing.T) {
	api := newFakeAPI(t)
	h, _ := polled(t, api)
	ctx := context.Background()
	codeOf := func(err error) string {
		var pe *pluginsdk.Error
		if !errors.As(err, &pe) {
			return fmt.Sprint(err)
		}
		return pe.Code
	}

	// 2008 from the cloud is a command failure
	api.mu.Lock()
	api.cmdFail["plug1"] = "switch_1"
	api.mu.Unlock()
	if got := codeOf(h.Command(ctx, "plug1/switch_1", "turn_off", nil)); got != "command_failed" {
		t.Errorf("2008: code %q", got)
	}
	// other API errors
	api.force(routeSocket, 1106)
	err := h.Command(ctx, "plug1/switch_2", "turn_on", nil)
	if codeOf(err) != "api_error" || !strings.Contains(err.Error(), "not linked") {
		t.Errorf("1106: %v", err)
	}
	api.force(routeSocket, 0)

	for name, tc := range map[string]struct {
		capID, cmd string
		args       map[string]any
		want       string
	}{
		"unknown capability":  {"nope/x", "turn_on", nil, "unknown_capability"},
		"sensor has no cmds":  {"ths1/va_temperature", "set_value", nil, "invalid_args"},
		"wrong command":       {"plug1/switch_1", "set_value", nil, "invalid_args"},
		"bad argument":        {"light1/light", "set_brightness", map[string]any{"value": "x"}, "invalid_args"},
		"enum outside range":  {"misc1/work_profile", "select_option", map[string]any{"option": "turbo"}, "invalid_args"},
		"binary sensor":       {"door1/doorcontact_state", "turn_on", nil, "invalid_args"},
		"read-only diagnosis": {"misc1/schedule", "turn_on", nil, "invalid_args"},
	} {
		if got := codeOf(h.Command(ctx, tc.capID, tc.cmd, tc.args)); got != tc.want {
			t.Errorf("%s: code %q, want %q", name, got, tc.want)
		}
	}
}

func TestCommandToOfflineDevice(t *testing.T) {
	api := newFakeAPI(t)
	h, _ := polled(t, api)
	api.setOnline("plug1", false)
	h.requestRefresh()
	waitFor(t, "offline", func() bool { tg, _ := h.b.lookup("plug1/switch_1"); return !tg.online })
	before := len(api.callsTo(routeSocket))
	if err := h.Command(context.Background(), "plug1/switch_1", "turn_on", nil); !errors.Is(err, pluginsdk.ErrUnavailable) && err != pluginsdk.ErrUnavailable {
		t.Errorf("err = %v, want unavailable", err)
	}
	if len(api.callsTo(routeSocket)) != before {
		t.Error("a command was sent to an offline device")
	}
}

func TestCommandWhenNotConfigured(t *testing.T) {
	h := &handler{}
	out := newRecSink()
	if err := h.start(context.Background(), out, json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := h.Command(context.Background(), "x/y", "turn_on", nil); err != pluginsdk.ErrUnavailable {
		t.Errorf("err = %v", err)
	}
}

// --- races between commands, polling and configuration ---------------------

// TestCommandInFlightDuringUnconfigureReportsNothing: a command that is
// sent while the configuration becomes invalid must not report states of
// devices that were just marked unavailable.
func TestCommandInFlightDuringUnconfigureReportsNothing(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	g := &commandGate{entered: make(chan struct{}, 1), release: make(chan struct{})}
	api.gate.Store(g)
	done := make(chan error, 1)
	go func() { done <- h.Command(context.Background(), "plug1/switch_2", "turn_on", nil) }()
	<-g.entered
	if err := h.ConfigChanged(context.Background(), json.RawMessage(`{}`)); err == nil {
		t.Fatal("an empty configuration was accepted")
	}
	close(g.release)
	<-done
	if st := out.state("plug1/switch_2"); st.Avail != pluginsdk.Unavailable || st.Reason != "not_configured" {
		t.Errorf("after the stale command: %+v", st)
	}
}

// TestCommandInFlightDuringAccountChangeReportsNothing: the same for a new
// account: the command belongs to the old one.
func TestCommandInFlightDuringAccountChangeReportsNothing(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	g := &commandGate{entered: make(chan struct{}, 1), release: make(chan struct{})}
	api.gate.Store(g)
	done := make(chan error, 1)
	go func() { done <- h.Command(context.Background(), "plug1/switch_2", "turn_on", nil) }()
	<-g.entered
	api.force(routeBatch, 1106) // the new account sees nothing
	if err := h.ConfigChanged(context.Background(), configJSON(t, map[string]any{"poll_seconds": 60})); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a round of the new login", func() bool { return h.cycles.Load() >= 2 })
	close(g.release)
	<-done
	if st := out.state("plug1/switch_2"); st.Reported["on"] == true {
		t.Errorf("the stale command was reported: %+v", st)
	}
}

// TestFailedRereadKeepsTheDeviceAvailable: the command went through; a
// failing read afterwards does not make the device unavailable.
func TestFailedRereadKeepsTheDeviceAvailable(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	api.force("GET /v1.0/devices/plug1/status", 1106)
	if err := h.Command(context.Background(), "plug1/switch_2", "turn_on", nil); err != nil {
		t.Fatal(err)
	}
	if st := out.state("plug1/switch_2"); st.Avail != pluginsdk.Available || st.Reported["on"] != true {
		t.Errorf("after the failed re-read: %+v", st)
	}
	if e, _ := h.health.get(); !strings.Contains(e, "not linked") {
		t.Errorf("the failure is not recorded: %q", e)
	}
}

// TestLaggingCloudAfterACommand: the cloud still answers with the old
// status; the commanded value stays until the grace period is over.
func TestLaggingCloudAfterACommand(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	clock := newFakeClock()
	h.b.mu.Lock()
	h.b.now = clock.now
	h.b.mu.Unlock()
	api.setIgnoreCommands(true)
	if err := h.Command(context.Background(), "plug1/switch_2", "turn_on", nil); err != nil {
		t.Fatal(err)
	}
	waitCycles(t, h, 1) // a batch read within the grace period
	if out.state("plug1/switch_2").Reported["on"] != true {
		t.Error("the old status of the cloud overwrote the command")
	}
	clock.advance(defaultCommandGrace + time.Second)
	waitCycles(t, h, 1)
	if out.state("plug1/switch_2").Reported["on"] != false {
		t.Error("the cloud's value does not count after the grace period")
	}
}

// TestHealthIsResetByAConfigurationChange: an error of the old login is
// gone once the configuration changes.
func TestHealthIsResetByAConfigurationChange(t *testing.T) {
	api := newFakeAPI(t)
	api.load(fxLight())
	api.force(routeList, 28841002)
	h, _ := startedHandler(t, api, nil)
	waitFor(t, "first round", func() bool { return h.cycles.Load() >= 1 })
	if h.status()["last_error"] == "" {
		t.Fatal("no error to reset")
	}
	api.force(routeList, 0)
	if err := h.ConfigChanged(context.Background(), configJSON(t, map[string]any{"poll_seconds": 60})); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "round of the new login", func() bool { return h.cycles.Load() >= 2 })
	if st := h.status(); st["last_error"] != "" || st["last_success"] == "" {
		t.Errorf("status = %v", st)
	}
}

// TestSpecificationErrorDoesNotStickForever: a device's specification error
// disappears once the specifications can be read.
func TestSpecificationErrorDoesNotStickForever(t *testing.T) {
	api := newFakeAPI(t)
	api.load(fxLight())
	api.force(routeSpecs, 1106)
	h, _ := startedHandler(t, api, nil)
	waitFor(t, "first round", func() bool { return h.cycles.Load() >= 1 })
	if e := h.status()["last_error"].(string); !strings.Contains(e, "not linked") {
		t.Fatalf("last_error = %q", e)
	}
	api.force(routeSpecs, 0)
	h.cycle(context.Background(), h.cl, true, h.b.currentEpoch())
	if e := h.status()["last_error"]; e != "" {
		t.Errorf("last_error = %v after the specifications were read", e)
	}
}

// TestRateLimitDoesNotMakeDevicesUnavailable: a throttling cloud is no
// failure of the devices, however many rounds it lasts.
func TestRateLimitDoesNotMakeDevicesUnavailable(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	api.force(routeBatch, 1199)
	for i := 0; i < 3*failuresBeforeUnavailable; i++ { // limited and skipped rounds alternate
		waitCycles(t, h, 1)
	}
	if st := out.state("light1/light"); st.Avail != pluginsdk.Available {
		t.Errorf("after throttled rounds: %+v", st)
	}
	if n := len(api.callsTo(routeBatch)); n < 2 {
		t.Errorf("%d status calls: the cloud was not throttling", n)
	}
}

// TestNewEpochBeforeHealthReset: begin and unconfigure end the epoch first,
// so the old loop cannot record an error after the reset.
func TestNewEpochBeforeHealthReset(t *testing.T) {
	api := newFakeAPI(t)
	h, _ := polled(t, api)
	old := h.b.currentEpoch()
	h.unconfigure()
	if h.live(old) {
		t.Error("the old epoch is still live after unconfigure")
	}
	h.failed(context.Background(), old, "device list", errors.New("late error"))
	if e, _ := h.health.get(); e != "" {
		t.Errorf("an old loop recorded %q", e)
	}
}

// TestPersistentThrottlingEndsInUnavailable: through the polling loop, with
// the clock moved beyond the staleness limit.
func TestPersistentThrottlingEndsInUnavailable(t *testing.T) {
	api := newFakeAPI(t)
	h, out := polled(t, api)
	clock := newFakeClock()
	h.b.mu.Lock()
	h.b.now = clock.now
	for _, ds := range h.b.devs {
		ds.lastOK = clock.now()
	}
	h.b.mu.Unlock()
	api.force(routeBatch, 1199)
	clock.advance(maxStaleness + time.Minute)
	for i := 0; i < 2*failuresBeforeUnavailable; i++ { // limited and skipped rounds alternate
		waitCycles(t, h, 1)
	}
	if st := out.state("light1/light"); st.Avail != pluginsdk.Unavailable || st.Reason != reasonCloudError {
		t.Errorf("after persistent throttling: %+v", st)
	}
	api.force(routeBatch, 0)
	waitCycles(t, h, 2)
	if out.state("light1/light").Avail != pluginsdk.Available {
		t.Error("not available again")
	}
}
