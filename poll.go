package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

const defaultListEvery = 10 * time.Minute

// health is what the status action reports about the polling.
type health struct {
	mu      sync.Mutex
	lastErr string
	lastOK  time.Time
}

func (s *health) ok(at time.Time) {
	s.mu.Lock()
	s.lastOK = at
	s.mu.Unlock()
}

// fail records err and says whether it differs from the last one (to log
// each problem once).
func (s *health) fail(err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	text := err.Error()
	changed := text != s.lastErr
	s.lastErr = text
	return changed
}

func (s *health) get() (string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastErr, s.lastOK
}

// rateLimited says whether err is the cloud's request to slow down.
func rateLimited(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.rateLimited()
}

// run polls until ctx ends: every poll interval and whenever refresh is
// signaled; the device list is fetched again every listEvery. After the
// cloud asked to slow down, the next round is skipped.
func (h *handler) run(ctx context.Context, cl *client, refresh <-chan struct{}) {
	h.mu.Lock()
	every, listEvery := h.cfg.pollEvery(), h.listEvery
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
			listed, limited := h.cycle(ctx, cl, listDue)
			if listed && listDue {
				listedAt = time.Now()
			}
			skip = limited
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-refresh:
		}
	}
}

// cycle reads all devices (in blocks of maxBatch), after fetching the
// device list if listDue. It reports whether the list is up to date and
// whether the cloud asked to slow down.
func (h *handler) cycle(ctx context.Context, cl *client, listDue bool) (listed, limited bool) {
	listed = !listDue
	if listDue {
		list, err := cl.devices(ctx)
		if err != nil {
			h.failed(ctx, "device list", err)
			if rateLimited(err) {
				return false, true
			}
		} else {
			h.syncDevices(ctx, cl, list)
			listed = true
		}
	}
	ids := h.b.ids()
	for start := 0; start < len(ids); start += maxBatch {
		if ctx.Err() != nil {
			return listed, false
		}
		chunk := ids[start:min(start+maxBatch, len(ids))]
		entries, err := cl.batchStatus(ctx, chunk)
		if ctx.Err() != nil {
			return listed, false
		}
		if err != nil {
			for _, id := range chunk {
				h.b.update(id, nil, nil, err)
			}
			h.failed(ctx, "device status", err)
			if rateLimited(err) {
				return listed, true
			}
			continue
		}
		for _, e := range entries {
			online := e.Online
			h.b.update(e.ID, &online, statusMap(e.Status), nil)
		}
		h.health.ok(time.Now())
	}
	return listed, false
}

// syncDevices reads the specifications of devices that are new (or whose
// specifications failed before) and reports the devices.
func (h *handler) syncDevices(ctx context.Context, cl *client, list []deviceEntry) {
	specs := map[string]*specSet{}
	for _, id := range h.b.needSpecs(list) {
		s, err := cl.specifications(ctx, id)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			h.failed(ctx, "specifications of device "+id, err)
			if rateLimited(err) {
				break
			}
			continue
		}
		specs[id] = s
	}
	h.b.sync(list, specs)
}

// pollDevice reads one device (after a command) and reports the result.
func (h *handler) pollDevice(ctx context.Context, cl *client, id string) {
	status, err := cl.deviceStatus(ctx, id)
	if ctx.Err() != nil {
		return
	}
	h.b.update(id, nil, status, err)
	if err != nil {
		h.failed(ctx, "device "+id, err)
		return
	}
	h.health.ok(time.Now())
}

func (h *handler) failed(ctx context.Context, what string, err error) {
	if ctx.Err() == nil && h.health.fail(err) {
		h.out.Logf("warn", "Tuya: reading the %s failed: %v", what, err)
	}
}
