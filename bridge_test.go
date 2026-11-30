package main

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// testBridge has the plug fixture reported and read once.
func testBridge(t *testing.T) (*bridge, *recSink, int, *fakeClock) {
	t.Helper()
	out := newRecSink()
	b := newBridge(out)
	clock := newFakeClock()
	b.now = clock.now
	epoch := b.nextEpoch()
	fx := fxSocket()
	b.sync(epoch, []deviceEntry{entryOf(t, fx)}, map[string]*specSet{fx.id(): specsOf(t, fx)})
	on := true
	b.update(b.tickets([]string{"plug1"}, epoch)["plug1"], &on, statusMap(entryOf(t, fx).Status), nil)
	return b, out, epoch, clock
}

func switchOn(out *recSink, key string) any { return out.state("plug1/" + key).Reported["on"] }

// TestStaleReadDoesNotOverwriteACommand: a read whose ticket was taken
// before the command is dropped, even if it arrives afterwards.
func TestStaleReadDoesNotOverwriteACommand(t *testing.T) {
	b, out, epoch, _ := testBridge(t)
	stale := b.tickets([]string{"plug1"}, epoch)["plug1"] // the batch starts ...
	b.commanded("plug1", epoch, []dpCommand{{"switch_2", true}})
	if switchOn(out, "switch_2") != true {
		t.Fatalf("the command's value is not reported: %+v", out.state("plug1/switch_2"))
	}
	old := map[string]any{"switch_1": true, "switch_2": false, "switch_3": true} // ... and returns the old status
	if b.update(stale, nil, old, nil) {
		t.Error("the stale read was applied")
	}
	if switchOn(out, "switch_2") != true {
		t.Errorf("switch_2 = %v after a stale read", switchOn(out, "switch_2"))
	}
	// a read that starts after the command counts
	fresh := b.tickets([]string{"plug1"}, epoch)["plug1"]
	if !b.update(fresh, nil, map[string]any{"switch_1": false, "switch_2": true, "switch_3": true}, nil) || switchOn(out, "switch_1") != false {
		t.Errorf("fresh read not applied: %+v", out.state("plug1/switch_1"))
	}
}

// TestOlderTicketOfTheSameDeviceLoses: tickets count across devices and
// reads; an older one never overwrites a newer result.
func TestOlderTicketOfTheSameDeviceLoses(t *testing.T) {
	b, out, epoch, _ := testBridge(t)
	older := b.tickets([]string{"plug1"}, epoch)["plug1"]
	newer := b.tickets([]string{"plug1"}, epoch)["plug1"]
	if !b.update(newer, nil, map[string]any{"switch_1": false}, nil) {
		t.Fatal("newer not applied")
	}
	if b.update(older, nil, map[string]any{"switch_1": true}, nil) || switchOn(out, "switch_1") != false {
		t.Error("the older read overwrote the newer")
	}
}

// TestCommandWinsAgainstALaggingCloud: Tuya still reports the old status
// right after a command; for the grace period the commanded value stays,
// afterwards the cloud's value counts.
func TestCommandWinsAgainstALaggingCloud(t *testing.T) {
	b, out, epoch, clock := testBridge(t)
	b.commanded("plug1", epoch, []dpCommand{{"switch_2", true}})
	old := map[string]any{"switch_1": true, "switch_2": false, "switch_3": true}
	b.update(b.tickets([]string{"plug1"}, epoch)["plug1"], nil, old, nil) // the re-read, still old
	if switchOn(out, "switch_2") != true {
		t.Errorf("switch_2 = %v within the grace period", switchOn(out, "switch_2"))
	}
	clock.advance(defaultCommandGrace + time.Second)
	b.update(b.tickets([]string{"plug1"}, epoch)["plug1"], nil, old, nil)
	if switchOn(out, "switch_2") != false {
		t.Errorf("switch_2 = %v after the grace period", switchOn(out, "switch_2"))
	}
}

// TestStaleEpochIsDropped: nothing of an ended epoch is applied: reads,
// commands, the device list.
func TestStaleEpochIsDropped(t *testing.T) {
	b, out, epoch, _ := testBridge(t)
	tk := b.tickets([]string{"plug1"}, epoch)["plug1"]
	b.nextEpoch()
	if b.update(tk, nil, map[string]any{"switch_1": false}, nil) {
		t.Error("a read of an ended epoch was applied")
	}
	if b.commanded("plug1", epoch, []dpCommand{{"switch_1", false}}) {
		t.Error("a command of an ended epoch was applied")
	}
	if removed := b.sync(epoch, nil, nil); removed != nil || b.count() != 1 || len(out.removed) != 0 {
		t.Error("a device list of an ended epoch was applied")
	}
	if switchOn(out, "switch_1") != true {
		t.Errorf("state changed: %+v", out.state("plug1/switch_1"))
	}
}

// TestFailuresNeedToPersist: failed reads leave the state; the third in a
// row marks the device unavailable with a short code, a success resets.
func TestFailuresNeedToPersist(t *testing.T) {
	b, out, epoch, _ := testBridge(t)
	fail := func() { b.update(b.tickets([]string{"plug1"}, epoch)["plug1"], nil, nil, errors.New("boom")) }
	for i := 1; i <= failuresBeforeUnavailable-1; i++ {
		fail()
		if out.state("plug1/switch_1").Avail != pluginsdk.Available {
			t.Fatalf("unavailable after %d failures", i)
		}
	}
	fail()
	if st := out.state("plug1/switch_1"); st.Avail != pluginsdk.Unavailable || st.Reason != reasonCloudError {
		t.Errorf("after %d failures: %+v", failuresBeforeUnavailable, st)
	}
	b.update(b.tickets([]string{"plug1"}, epoch)["plug1"], nil, map[string]any{"switch_1": true}, nil)
	fail()
	if out.state("plug1/switch_1").Avail != pluginsdk.Available {
		t.Error("the failure counter was not reset by a success")
	}
}

func TestCommandedValuesAreRaw(t *testing.T) {
	b, out, epoch, _ := testBridge(t)
	b.commanded("plug1", epoch, []dpCommand{{"countdown_1", int64(30)}, {"relay_status", "off"}})
	if got := out.state("plug1/countdown_1").Reported; !reflect.DeepEqual(got, map[string]any{"value": 30.0}) {
		t.Errorf("countdown_1 = %v", got)
	}
	if got := out.state("plug1/relay_status").Reported; !reflect.DeepEqual(got, map[string]any{"option": "off"}) {
		t.Errorf("relay_status = %v", got)
	}
}

func TestHealthPerSource(t *testing.T) {
	var h health
	a, b := errors.New("a failed"), errors.New("b failed")
	if !h.fail("A", a) || h.fail("A", a) {
		t.Error("an identical error is reported as new")
	}
	h.fail("B", b)
	if e, _ := h.get(); e != "b failed" {
		t.Errorf("latest = %q", e)
	}
	h.ok("B", time.Now()) // B recovers: A's error is still current
	if e, ok := h.get(); e != "a failed" || ok.IsZero() {
		t.Errorf("after B: %q", e)
	}
	h.forget("A")
	if e, _ := h.get(); e != "" {
		t.Errorf("after A is forgotten: %q", e)
	}
	if !h.fail("A", a) {
		t.Error("a recurring error is not reported again after it went away")
	}
	h.reset()
	if e, ok := h.get(); e != "" || !ok.IsZero() {
		t.Errorf("after reset: %q %v", e, ok)
	}
}

// TestSecondCommandKeepsTheFirstOnesValues: two commands within the grace
// period; a lagging read returns the old values for both, both stay.
func TestSecondCommandKeepsTheFirstOnesValues(t *testing.T) {
	b, out, epoch, clock := testBridge(t)
	b.commanded("plug1", epoch, []dpCommand{{"switch_2", true}})
	clock.advance(2 * time.Second)
	b.commanded("plug1", epoch, []dpCommand{{"switch_3", false}})
	clock.advance(2 * time.Second) // 4 s after the first, 2 s after the second
	old := map[string]any{"switch_1": true, "switch_2": false, "switch_3": true}
	b.update(b.tickets([]string{"plug1"}, epoch)["plug1"], nil, old, nil)
	if switchOn(out, "switch_2") != true || switchOn(out, "switch_3") != false {
		t.Errorf("switch_2 = %v, switch_3 = %v", switchOn(out, "switch_2"), switchOn(out, "switch_3"))
	}
	clock.advance(2 * time.Second) // the second command's grace is over
	b.update(b.tickets([]string{"plug1"}, epoch)["plug1"], nil, old, nil)
	if switchOn(out, "switch_2") != false || switchOn(out, "switch_3") != true {
		t.Error("the cloud's values do not count after the grace period")
	}
}

// TestThrottlingKeepsTheStateOnlyForAWhile: below 10 minutes after the last
// successful read the state stays; beyond, throttled rounds count as
// failures; a success resets.
func TestThrottlingKeepsTheStateOnlyForAWhile(t *testing.T) {
	b, out, epoch, clock := testBridge(t)
	throttle := func() { b.throttled(b.tickets([]string{"plug1"}, epoch)["plug1"]) }
	clock.advance(maxStaleness - time.Minute)
	for i := 0; i < 2*failuresBeforeUnavailable; i++ {
		throttle()
	}
	if out.state("plug1/switch_1").Avail != pluginsdk.Available {
		t.Fatal("unavailable although the last read is younger than 10 minutes")
	}
	clock.advance(2 * time.Minute) // now older than 10 minutes
	for i := 1; i < failuresBeforeUnavailable; i++ {
		throttle()
		if out.state("plug1/switch_1").Avail != pluginsdk.Available {
			t.Fatalf("unavailable after %d stale throttled rounds", i)
		}
	}
	throttle()
	if st := out.state("plug1/switch_1"); st.Avail != pluginsdk.Unavailable || st.Reason != reasonCloudError {
		t.Errorf("after persistent throttling: %+v", st)
	}
	// a success resets
	b.update(b.tickets([]string{"plug1"}, epoch)["plug1"], nil, map[string]any{"switch_1": true}, nil)
	if out.state("plug1/switch_1").Avail != pluginsdk.Available {
		t.Error("not available after a success")
	}
	throttle()
	if out.state("plug1/switch_1").Avail != pluginsdk.Available {
		t.Error("the staleness was not reset by the success")
	}
}

// TestNewDeviceGetsNoFreshnessWindow: a device that was never read
// successfully is stale at once when the cloud throttles.
func TestNewDeviceGetsNoFreshnessWindow(t *testing.T) {
	b, out, epoch, _ := testBridge(t)
	fx := fxDoor()
	b.sync(epoch, []deviceEntry{entryOf(t, fxSocket()), entryOf(t, fx)}, map[string]*specSet{"door1": specsOf(t, fx)})
	for i := 1; i <= failuresBeforeUnavailable; i++ {
		b.throttled(b.tickets([]string{"door1"}, epoch)["door1"])
		want := pluginsdk.Unknown
		if i == failuresBeforeUnavailable {
			want = pluginsdk.Unavailable
		}
		if got := out.state("door1/doorcontact_state"); (want == pluginsdk.Unavailable) != (got.Avail == pluginsdk.Unavailable) {
			t.Fatalf("round %d: %+v", i, got)
		}
	}
	if st := out.state("door1/doorcontact_state"); st.Reason != reasonCloudError {
		t.Errorf("reason = %q", st.Reason)
	}
	if out.state("plug1/switch_1").Avail != pluginsdk.Available {
		t.Error("the device with a successful read was affected")
	}
}

// TestUnticketedThrottlingKeepsTickets: ageing the not-yet-polled devices
// takes no ticket, so a command's re-read for one of them still applies.
func TestUnticketedThrottlingKeepsTickets(t *testing.T) {
	b, out, epoch, _ := testBridge(t)
	reread := b.tickets([]string{"plug1"}, epoch)["plug1"] // the re-read starts
	b.throttledUnticketed([]string{"plug1"}, epoch)        // a throttled round ages the device meanwhile
	if !b.update(reread, nil, map[string]any{"switch_1": false}, nil) || switchOn(out, "switch_1") != false {
		t.Error("the re-read was discarded by the throttled round")
	}
}
