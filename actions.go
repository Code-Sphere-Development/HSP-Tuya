package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

func (h *handler) Action(_ context.Context, action string, _ json.RawMessage) (json.RawMessage, error) {
	switch action {
	case "status":
		return json.Marshal(h.status())
	case "refresh":
		return json.Marshal(map[string]any{"requested": h.requestRefresh()})
	}
	return nil, pluginsdk.Errorf("unknown_action", "unknown action %q", action)
}

// status is {configured, connected, devices, last_error, last_success}.
// last_error is the plain-text message of the last failure.
func (h *handler) status() map[string]any {
	h.mu.Lock()
	configured, cl := h.configured, h.cl
	h.mu.Unlock()
	lastErr, lastOK := h.health.get()
	st := map[string]any{"configured": configured, "connected": cl != nil && cl.connected(),
		"devices": h.b.count(), "last_error": lastErr, "last_success": ""}
	if !lastOK.IsZero() {
		st["last_success"] = lastOK.UTC().Format(time.RFC3339)
	}
	return st
}

// requestRefresh asks the polling loop to poll now; false if the plugin is
// not configured.
func (h *handler) requestRefresh() bool {
	h.mu.Lock()
	ch := h.refresh
	configured := h.configured
	h.mu.Unlock()
	if !configured {
		return false
	}
	select {
	case ch <- struct{}{}:
	default: // a poll is already requested
	}
	return true
}
