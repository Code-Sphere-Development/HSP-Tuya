package main

import (
	"encoding/json"
	"sort"
	"sync"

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
}

// bridge translates between the Tuya data and the SDK: it reports devices
// when they appear, change or vanish, and states only when they changed.
// All its methods are safe for concurrent use.
type bridge struct {
	out  sink
	mu   sync.Mutex
	devs map[string]*devState
}

func newBridge(out sink) *bridge {
	return &bridge{out: out, devs: map[string]*devState{}}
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
// devices are upserted, devices no longer listed are removed. specs holds
// the specifications read for devices that needed them.
func (b *bridge) sync(list []deviceEntry, specs map[string]*specSet) {
	b.mu.Lock()
	defer b.mu.Unlock()
	listed := map[string]bool{}
	for _, e := range list {
		if e.ID == "" {
			continue
		}
		listed[e.ID] = true
		ds := b.devs[e.ID]
		if ds == nil {
			ds = &devState{online: e.Online, sent: map[string]string{}}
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
		}
	}
}

// reconcile rebuilds the device from its entry, specifications and status
// and upserts it if that differs from what was reported before. Before the
// first read the status of the device list stands in.
func (b *bridge) reconcile(ds *devState) {
	status := ds.status
	if status == nil {
		status = statusMap(ds.entry.Status)
	}
	ds.dev, ds.caps = buildDevice(ds.entry, ds.specs, status)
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

// update applies the result of reading device id: on success its status
// (and online state, unless online is nil); on failure the functions
// become unavailable with the error as reason. A device that is offline is
// unavailable without a reason of its own.
func (b *bridge) update(id string, online *bool, status map[string]any, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ds := b.devs[id]
	if ds == nil {
		return
	}
	if err != nil {
		b.report(ds, pluginsdk.Unavailable, err.Error())
		return
	}
	if online != nil {
		ds.online = *online
	}
	ds.status = status
	b.reconcile(ds)
	if !ds.online {
		b.report(ds, pluginsdk.Unavailable, pluginsdk.ReasonNoResponse)
		return
	}
	b.report(ds, pluginsdk.Available, "")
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
