// Command plugin-tuya mirrors Tuya and Smart Life devices into HomeSphere
// through the Tuya cloud OpenAPI (see plugin/plugin.yaml). It needs a cloud
// project of the Tuya IoT Platform, linked to the user's Smart Life account.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

type handler struct {
	mu         sync.Mutex
	out        sink
	ctx        context.Context
	b          *bridge
	cfg        config
	configured bool
	cl         *client
	stop       context.CancelFunc // of the polling loop
	refresh    chan struct{}      // asks the loop to poll now
	health     health
	cycles     atomic.Int64 // polling rounds finished (for tests)
	locale     string       // system language from Welcome ("" means German)

	// Seams (zero values select the real ones).
	baseURL   string        // instead of the region's address
	pollEvery time.Duration // instead of poll_seconds
	listEvery time.Duration // device list interval (10 min)
}

func main() { pluginsdk.Run("tuya", &handler{}) }

func (h *handler) Start(ctx context.Context, c *pluginsdk.Client, raw json.RawMessage) error {
	h.mu.Lock()
	h.locale = c.Locale()
	h.mu.Unlock()
	return h.start(ctx, c, raw)
}

// start returns at once; the first poll happens in the background, so the
// plugin is Ready even while the cloud is unreachable. Without a valid
// configuration nothing is called.
func (h *handler) start(ctx context.Context, out sink, raw json.RawMessage) error {
	h.mu.Lock()
	h.out, h.ctx = out, ctx
	h.b = newBridge(out)
	h.b.locale = h.locale
	h.mu.Unlock()
	cfg, err := parseConfig(raw)
	if err != nil {
		out.Logf("warn", "Tuya plugin not configured: %v", err)
		return nil
	}
	h.begin(cfg)
	return nil
}

// begin (re)starts the polling loop with a new client.
func (h *handler) begin(cfg config) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stop != nil {
		h.stop()
	}
	base := h.baseURL
	if base == "" {
		base = baseURLs[cfg.Region]
	}
	h.cfg, h.configured = cfg, true
	epoch := h.b.nextEpoch() // what the previous loop still reads is dropped ...
	h.health.reset()         // ... so it cannot add an old error after this
	h.cl = newClient(base, cfg.AccessID, cfg.AccessSecret)
	rctx, cancel := context.WithCancel(h.ctx)
	h.stop = cancel
	h.refresh = make(chan struct{}, 1)
	go h.run(rctx, h.cl, h.refresh, epoch, cfg)
}

// unconfigure stops polling; the known devices become unavailable.
func (h *handler) unconfigure() {
	h.mu.Lock()
	if h.stop != nil {
		h.stop()
		h.stop = nil
	}
	h.cl, h.configured = nil, false
	h.b.nextEpoch() // reads and commands in flight must not report any more
	h.health.reset()
	h.mu.Unlock()
	h.b.markAll("not_configured")
}

// ConfigChanged applies a new configuration: polling restarts with a new
// client (and so a new token).
func (h *handler) ConfigChanged(_ context.Context, raw json.RawMessage) error {
	cfg, err := parseConfig(raw)
	if err != nil {
		h.unconfigure()
		return err
	}
	h.mu.Lock()
	same := h.configured && h.cfg == cfg
	h.mu.Unlock()
	if !same {
		h.begin(cfg)
	}
	return nil
}

func (h *handler) Snapshot(context.Context, string) ([]byte, string, error) {
	return nil, "", pluginsdk.Errorf("unsupported", "the Tuya plugin has no snapshots")
}

// Command translates a command of the core into DP commands, sends them
// and reads the device again at once, so the new state is reported.
func (h *handler) Command(ctx context.Context, extCapID, name string, args map[string]any) error {
	h.mu.Lock()
	cl, epoch := h.cl, h.b.currentEpoch() // bound together: begin and unconfigure change both
	h.mu.Unlock()
	if cl == nil {
		return pluginsdk.ErrUnavailable
	}
	t, ok := h.b.lookup(extCapID)
	if !ok {
		return pluginsdk.Errorf("unknown_capability", "unknown capability %q", extCapID)
	}
	if t.spec.command == nil {
		return pluginsdk.Errorf("invalid_args", "capability %q takes no commands", extCapID)
	}
	if !t.online {
		return pluginsdk.ErrUnavailable
	}
	cmds, err := t.spec.command(name, args, t.status)
	if err != nil {
		return err
	}
	if err := cl.sendCommands(ctx, t.id, cmds); err != nil {
		return commandError(err)
	}
	h.b.commanded(t.id, epoch, cmds)
	h.reread(ctx, cl, t.id, epoch)
	return nil
}

// Stream allocates a live stream URL of a camera: RTSP first, HLS if that
// fails. The URL is never logged; the error texts do not contain it. The
// URL is valid for a while (documentation unknown), so the source is
// declared expired after streamLifetime and the core asks again.
func (h *handler) Stream(ctx context.Context, extCapID string) (pluginsdk.StreamSource, error) {
	h.mu.Lock()
	cl := h.cl
	h.mu.Unlock()
	if cl == nil {
		return pluginsdk.StreamSource{}, pluginsdk.ErrUnavailable
	}
	t, ok := h.b.lookup(extCapID)
	if !ok || t.spec.cap.Type != pluginsdk.TypeCamera {
		return pluginsdk.StreamSource{}, pluginsdk.Errorf("unknown_capability", "unknown camera %q", extCapID)
	}
	if !t.online {
		return pluginsdk.StreamSource{}, pluginsdk.ErrUnavailable
	}
	var lastErr error
	for _, st := range []struct{ typ, kind string }{{streamTypeRTSP, pluginsdk.StreamRTSP}, {streamTypeHLS, pluginsdk.StreamHLS}} {
		u, err := cl.allocateStream(ctx, t.id, st.typ)
		if err == nil {
			return pluginsdk.StreamSource{URL: u, Kind: st.kind, ExpiresAt: time.Now().Add(streamLifetime)}, nil
		}
		lastErr = err
		if ctx.Err() != nil || !streamFallbackOK(err) {
			break
		}
	}
	return pluginsdk.StreamSource{}, streamError(lastErr)
}

// streamLifetime is how long an allocated URL counts as valid (conservative).
const streamLifetime = 5 * time.Minute

// streamFallbackOK says whether another stream type may work after err:
// not if the service is missing or the device cannot be reached.
func streamFallbackOK(err error) bool {
	var ae *apiError
	if errors.As(err, &ae) {
		return !ae.notSubscribed() && ae.Code != codeDeviceOffline
	}
	return true
}

// streamError gives the core a code and a plain text for a failed allocation.
func streamError(err error) error {
	var ae *apiError
	if errors.As(err, &ae) {
		switch {
		case ae.notSubscribed():
			return pluginsdk.Errorf("not_subscribed", "subscribe \"IoT Video Live Stream\" in the Tuya cloud project to watch cameras")
		case ae.Code == codeDeviceOffline:
			return pluginsdk.ErrUnavailable
		}
		return pluginsdk.Errorf("api_error", "%v", err)
	}
	if errors.Is(err, errStreamShape) || strings.Contains(err.Error(), "unexpected URL scheme") {
		return pluginsdk.Errorf("plugin_error", "%v", err)
	}
	return pluginsdk.Errorf("unavailable", "%v", err)
}

// commandError gives the core a code for a failed API call.
func commandError(err error) error {
	var ae *apiError
	if errors.As(err, &ae) {
		if ae.Code == codeBadCommand {
			return pluginsdk.Errorf("command_failed", "the device does not support this command or value")
		}
		return pluginsdk.Errorf("api_error", "%v", err)
	}
	return pluginsdk.Errorf("unavailable", "%v", err)
}
