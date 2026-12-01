package main

import (
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// sink is what the bridge reports to (the SDK client).
type sink interface {
	UpsertDevice(pluginsdk.Device) error
	RemoveDevice(extID string) error
	StateWithReason(extCapID string, avail pluginsdk.Availability, reason string, reported any) error
	Logf(level, format string, args ...any)
}

// devState is what the bridge knows about one reported device.
type devState struct {
	entry  deviceEntry
	specs  *specSet       // nil until they could be read
	status map[string]any // raw values by DP code; nil before the first read
	online bool
	dev    pluginsdk.Device
	caps   map[string]capSpec // by external capability ID
	sig    string             // of dev: what was last upserted
	sent   map[string]string  // external capability ID -> last report
	done   int                // ticket number of the newest read or command applied (or of the device's creation)
	fails  int                // consecutive failed reads
	cmd    *pendingCmd        // DPs set by the last command, for a short while
	lastOK time.Time          // of the last successful status read; zero before the first
}

// pendingCmd are the DP values a command set. Tuya often still answers with
// the old status right after a command; for a short grace period the
// commanded values win over what a read returns.
type pendingCmd struct {
	values map[string]any
	until  time.Time
}

const (
	// A read that fails is ignored (the last state stays) until this many in
	// a row have failed; then the device becomes unavailable.
	failuresBeforeUnavailable = 3
	reasonCloudError          = "cloud_error"
	defaultCommandGrace       = 3 * time.Second
	// While the cloud throttles, a device keeps its state only this long
	// after its last successful read; then a throttled round counts as a
	// failed one.
	maxStaleness = 10 * time.Minute
)

// ticket is taken before a device is read. update discards the result of a
// read that is older than one already applied (or than a command), or that
// belongs to a stopped polling loop (another epoch).
type ticket struct {
	id    string
	epoch int
	seq   int
}

// bridge translates between the Tuya data and the SDK: it reports devices
// when they appear, change or vanish, and states only when they changed.
// All its methods are safe for concurrent use.
type bridge struct {
	out   sink
	mu    sync.Mutex
	devs  map[string]*devState
	epoch int // changes whenever polling is restarted or stopped
	seq   int // last ticket number handed out, for all devices

	now   func() time.Time
	grace time.Duration // how long a command's values win over reads

	locale string // system language for capability names ("" means German)
}

func newBridge(out sink) *bridge {
	return &bridge{out: out, devs: map[string]*devState{}, now: time.Now, grace: defaultCommandGrace}
}

// nextEpoch invalidates the tickets of the current polling loop (its reads
// in flight can no longer be applied) and returns the new epoch.
func (b *bridge) nextEpoch() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.epoch++
	return b.epoch
}

// currentEpoch is the epoch of the polling loop that is meant to run.
func (b *bridge) currentEpoch() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.epoch
}

// tickets must be taken before the read of the devices ids starts; epoch is
// the one the caller started under. Unknown devices get none.
func (b *bridge) tickets(ids []string, epoch int) map[string]ticket {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]ticket, len(ids))
	for _, id := range ids {
		b.seq++
		out[id] = ticket{id: id, epoch: epoch, seq: b.seq}
	}
	return out
}

// needSpecs returns the IDs of the listed devices whose specifications are
// not known yet.
func (b *bridge) needSpecs(list []deviceEntry) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var ids []string
	for _, e := range list {
		if ds := b.devs[e.ID]; e.ID != "" && (ds == nil || ds.specs == nil) {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// sync makes the reported devices match the device list: new and changed
// devices are upserted, devices no longer listed are removed (and
// returned). specs holds the specifications read for devices that needed
// them. A list read under an ended epoch is ignored.
func (b *bridge) sync(epoch int, list []deviceEntry, specs map[string]*specSet) (removed []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if epoch != b.epoch {
		return nil
	}
	listed := map[string]bool{}
	for _, e := range list {
		if e.ID == "" {
			continue
		}
		listed[e.ID] = true
		ds := b.devs[e.ID]
		if ds == nil {
			ds = &devState{online: e.Online, sent: map[string]string{}, done: b.seq}
			b.devs[e.ID] = ds
		}
		ds.entry = e
		if s := specs[e.ID]; s != nil {
			ds.specs = s
		}
		b.reconcile(ds)
	}
	for id := range b.devs {
		if !listed[id] {
			if err := b.out.RemoveDevice(id); err != nil {
				b.out.Logf("warn", "removing device %s failed: %v", id, err)
			}
			delete(b.devs, id)
			removed = append(removed, id)
		}
	}
	return removed
}

// reconcile rebuilds the device from its entry, specifications and status
// and upserts it if that differs from what was reported before. Before the
// first read the status of the device list stands in.
func (b *bridge) reconcile(ds *devState) {
	status := ds.status
	if status == nil {
		status = statusMap(ds.entry.Status)
	}
	ds.dev, ds.caps = buildDevice(ds.entry, ds.specs, status, b.locale)
	if sig := signature(ds.dev); sig != ds.sig {
		if err := b.out.UpsertDevice(ds.dev); err != nil {
			b.out.Logf("warn", "reporting device %s failed: %v", ds.dev.ExternalID, err)
			return
		}
		ds.sig = sig
	}
}

// ids returns the IDs of all known devices, sorted.
func (b *bridge) ids() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	ids := make([]string, 0, len(b.devs))
	for id := range b.devs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// update applies the result of reading the device of t: its status (and
// online state, unless online is nil) on success. A failed read leaves the
// reported state alone until failuresBeforeUnavailable reads in a row have
// failed. It reports whether the result counted (not stale).
func (b *bridge) update(t ticket, online *bool, status map[string]any, err error) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	ds := b.devs[t.id]
	if ds == nil || t.epoch != b.epoch || t.seq <= ds.done {
		return false
	}
	ds.done = t.seq
	if err != nil {
		b.countFailure(ds)
		return true
	}
	ds.fails, ds.lastOK = 0, b.now()
	if online != nil {
		ds.online = *online
	}
	b.setStatus(ds, status)
	return true
}

func (b *bridge) countFailure(ds *devState) {
	if ds.fails++; ds.fails >= failuresBeforeUnavailable {
		b.report(ds, pluginsdk.Unavailable, reasonCloudError)
	}
}

// throttled notes that the read of the device of t was refused because the
// cloud throttles. That is no failure of the device: it keeps its state,
// but only while its last successful read is younger than maxStaleness;
// after that a throttled round counts like a failed read.
func (b *bridge) throttled(t ticket) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ds := b.devs[t.id]
	if ds == nil || t.epoch != b.epoch || t.seq <= ds.done {
		return
	}
	ds.done = t.seq
	b.ageThrottled(ds)
}

// throttledUnticketed is throttled for devices that were not asked for in
// this round: it takes no ticket, so it cannot discard the result of a
// command's re-read running at the same time.
func (b *bridge) throttledUnticketed(ids []string, epoch int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if epoch != b.epoch {
		return
	}
	for _, id := range ids {
		if ds := b.devs[id]; ds != nil {
			b.ageThrottled(ds)
		}
	}
}

// ageThrottled counts a throttled round as a failure if the device has no
// successful read, or none younger than maxStaleness.
func (b *bridge) ageThrottled(ds *devState) {
	if ds.lastOK.IsZero() || b.now().Sub(ds.lastOK) >= maxStaleness {
		b.countFailure(ds)
	}
}

// setStatus makes status the device's, with the values of a recent command
// laid over it, and reports it.
func (b *bridge) setStatus(ds *devState, status map[string]any) {
	if ds.cmd != nil && !b.now().Before(ds.cmd.until) {
		ds.cmd = nil
	}
	if ds.cmd != nil {
		merged := make(map[string]any, len(status)+len(ds.cmd.values))
		for k, v := range status {
			merged[k] = v
		}
		for k, v := range ds.cmd.values {
			merged[k] = v
		}
		status = merged
	}
	ds.status = status
	b.reconcile(ds)
	if !ds.online {
		b.report(ds, pluginsdk.Unavailable, pluginsdk.ReasonNoResponse)
		return
	}
	b.report(ds, pluginsdk.Available, "")
}

// commanded notes that cmds were sent to device id: their values are
// reported at once and win over reads for a short grace period, and reads
// that started before the command are discarded. epoch is the one the
// command started under.
func (b *bridge) commanded(id string, epoch int, cmds []dpCommand) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	ds := b.devs[id]
	if ds == nil || epoch != b.epoch {
		return false
	}
	b.seq++
	ds.done = b.seq
	values := map[string]any{}
	for _, c := range cmds {
		values[c.Code] = c.Value
	}
	now := b.now()
	if ds.cmd != nil && now.Before(ds.cmd.until) { // a second command: keep what the first one set
		for k, v := range ds.cmd.values {
			if _, again := values[k]; !again {
				values[k] = v
			}
		}
	}
	ds.cmd = &pendingCmd{values: values, until: now.Add(b.grace)}
	status := ds.status
	if status == nil {
		status = statusMap(ds.entry.Status)
	}
	b.setStatus(ds, status)
	return true
}

// markAll makes the functions of all devices unavailable for reason.
func (b *bridge) markAll(reason string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ds := range b.devs {
		b.report(ds, pluginsdk.Unavailable, reason)
	}
}

// report sends the state of every function of ds that differs from the
// last report.
func (b *bridge) report(ds *devState, avail pluginsdk.Availability, reason string) {
	for _, c := range ds.dev.Capabilities {
		var reported any
		if avail == pluginsdk.Available {
			reported = ds.caps[c.ExternalID].state(ds.status)
		}
		key := string(avail) + "|" + reason + "|"
		if reported != nil {
			j, _ := json.Marshal(reported)
			key += string(j)
		}
		if ds.sent[c.ExternalID] == key {
			continue
		}
		if err := b.out.StateWithReason(c.ExternalID, avail, reason, reported); err != nil {
			b.out.Logf("warn", "reporting state of %s failed: %v", c.ExternalID, err)
			continue
		}
		ds.sent[c.ExternalID] = key
	}
}

// target is the device and function a command is meant for.
type target struct {
	id     string
	spec   capSpec
	status map[string]any // as last read; nil before
	online bool
}

// lookup finds the function with external ID extCapID.
func (b *bridge) lookup(extCapID string) (target, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, ds := range b.devs {
		if s, ok := ds.caps[extCapID]; ok {
			return target{id: id, spec: s, status: ds.status, online: ds.online}, true
		}
	}
	return target{}, false
}

// count is the number of known devices.
func (b *bridge) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.devs)
}
