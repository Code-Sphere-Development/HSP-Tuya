package main

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

const defaultListEvery = 10 * time.Minute

// health is what the status action reports about the polling. Errors are
// kept per source (the device list, the status calls, each device's
// specifications and reads) and cleared by the next success of that source.
type health struct {
	mu     sync.Mutex
	errs   map[string]string
	latest string // source of the most recent error
	lastOK time.Time
}

// ok notes a success of source at the given time and clears its error.
func (s *health) ok(source string, at time.Time) {
	s.mu.Lock()
	delete(s.errs, source)
	s.lastOK = at
	s.mu.Unlock()
}

// fail records err for source and says whether it differs from the one
// recorded before (to log each problem once until it is gone).
func (s *health) fail(source string, err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.errs == nil {
		s.errs = map[string]string{}
	}
	text := err.Error()
	changed := s.errs[source] != text
	s.errs[source], s.latest = text, source
	return changed
}

// forget drops the error of source (it succeeded, or is gone for good).
func (s *health) forget(source string) {
	s.mu.Lock()
	delete(s.errs, source)
	s.mu.Unlock()
}

// reset forgets all errors and the last success (a new login).
func (s *health) reset() {
	s.mu.Lock()
	s.errs, s.latest, s.lastOK = nil, "", time.Time{}
	s.mu.Unlock()
}

// get returns the last error that is still current ("" if there is none)
// and the time of the last success.
func (s *health) get() (string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if text, ok := s.errs[s.latest]; ok {
		return text, s.lastOK
	}
	var sources []string
	for k := range s.errs {
		sources = append(sources, k)
	}
	sort.Strings(sources)
	if len(sources) > 0 {
		return s.errs[sources[0]], s.lastOK
	}
	return "", s.lastOK
}

// rateLimited says whether err is the cloud's request to slow down.
func rateLimited(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.rateLimited()
}

// run polls until ctx ends: every poll interval and whenever refresh is
// signaled; the device list is fetched again every listEvery. After the
// cloud asked to slow down, the next round is skipped. epoch is the one the
// loop was started under: what it reads under an ended epoch is dropped.
func (h *handler) run(ctx context.Context, cl *client, refresh <-chan struct{}, epoch int, cfg config) {
	h.mu.Lock()
	every, listEvery := cfg.pollEvery(), h.listEvery
	if h.pollEvery > 0 {
		every = h.pollEvery
	}
	h.mu.Unlock()
	if listEvery <= 0 {
		listEvery = defaultListEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	var listedAt time.Time
	skip := false
	for {
		if skip {
			skip = false
		} else {
			listDue := listedAt.IsZero() || time.Since(listedAt) >= listEvery
			listed, limited := h.cycle(ctx, cl, listDue, epoch)
			if listed && listDue {
				listedAt = time.Now()
			}
			skip = limited
		}
		h.cycles.Add(1)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-refresh:
		}
	}
}

// errMissing is the failure of a device the status answer leaves out.
var errMissing = errors.New("the device is missing from the status answer")

// cycle reads all devices (in blocks of maxBatch), after fetching the
// device list if listDue. It reports whether the list is up to date and
// whether the cloud asked to slow down.
func (h *handler) cycle(ctx context.Context, cl *client, listDue bool, epoch int) (listed, limited bool) {
	listed = !listDue
	if listDue {
		list, err := cl.devices(ctx)
		if err != nil {
			h.failed(ctx, epoch, "device list", err)
			if rateLimited(err) {
				return false, true
			}
		} else {
			h.succeeded(epoch, "device list")
			h.syncDevices(ctx, cl, list, epoch)
			listed = true
		}
	}
	ids := h.b.ids()
	for start := 0; start < len(ids); start += maxBatch {
		if ctx.Err() != nil {
			return listed, false
		}
		chunk := ids[start:min(start+maxBatch, len(ids))]
		tickets := h.b.tickets(chunk, epoch) // before the request: a command in between wins
		entries, err := cl.batchStatus(ctx, chunk)
		if ctx.Err() != nil {
			return listed, false
		}
		if err != nil {
			h.failed(ctx, epoch, "device status", err)
			if rateLimited(err) {
				// the cloud only throttles: the devices keep their state for a while
				for _, id := range chunk {
					h.b.throttled(tickets[id])
				}
				h.b.throttledUnticketed(ids[start+len(chunk):], epoch)
				return listed, true
			}
			for _, id := range chunk {
				h.b.update(tickets[id], nil, nil, err)
			}
			continue
		}
		h.succeeded(epoch, "device status")
		seen := map[string]bool{}
		for _, e := range entries {
			t, ok := tickets[e.ID]
			if !ok || seen[e.ID] {
				continue // not asked for
			}
			seen[e.ID] = true
			online := e.Online
			if h.b.update(t, &online, statusMap(e.Status), nil) {
				h.forgetError(epoch, "device "+e.ID)
			}
		}
		for _, id := range chunk {
			if !seen[id] { // a device the answer leaves out must not stay available for ever
				h.b.update(tickets[id], nil, nil, errMissing)
				h.failed(ctx, epoch, "device "+id, errMissing)
			}
		}
	}
	return listed, false
}

// syncDevices reads the specifications of devices that are new (or whose
// specifications failed before) and reports the devices.
func (h *handler) syncDevices(ctx context.Context, cl *client, list []deviceEntry, epoch int) {
	specs := map[string]*specSet{}
	for _, id := range h.b.needSpecs(list) {
		s, err := cl.specifications(ctx, id)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			h.failed(ctx, epoch, "specifications of device "+id, err)
			if rateLimited(err) {
				break
			}
			continue
		}
		h.forgetError(epoch, "specifications of device "+id)
		specs[id] = s
	}
	for _, id := range h.b.sync(epoch, list, specs) {
		h.forgetError(epoch, "device "+id) // never polled again
		h.forgetError(epoch, "specifications of device "+id)
	}
}

// reread reads one device after a command and reports the result. A failed
// read is only recorded: the command went through, the device is not
// unavailable because of it.
func (h *handler) reread(ctx context.Context, cl *client, id string, epoch int) {
	t := h.b.tickets([]string{id}, epoch)[id]
	status, err := cl.deviceStatus(ctx, id)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		h.failed(ctx, epoch, "device "+id, err)
		return
	}
	if h.b.update(t, nil, status, nil) {
		h.succeeded(epoch, "device "+id)
	}
}

// live says whether epoch is still the one that is meant to run.
func (h *handler) live(epoch int) bool { return h.b.currentEpoch() == epoch }

func (h *handler) succeeded(epoch int, source string) {
	if h.live(epoch) {
		h.health.ok(source, time.Now())
	}
}

func (h *handler) forgetError(epoch int, source string) {
	if h.live(epoch) {
		h.health.forget(source)
	}
}

func (h *handler) failed(ctx context.Context, epoch int, source string, err error) {
	if ctx.Err() == nil && h.live(epoch) && h.health.fail(source, err) {
		h.out.Logf("warn", "Tuya: reading the %s failed: %v", source, err)
	}
}
