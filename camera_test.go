package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

const (
	camRTSP       = "rtsp://203.0.113.9:8554/SECRET-rtsp-token"
	camHLS        = "https://stream.example.invalid/SECRET-hls-token.m3u8"
	routeAllocate = "POST /v1.0/devices/cam1/stream/actions/allocate"
)

func fxCamera() fixture {
	st := []m{boolDP("basic_private"), boolDP("motion_switch")}
	return newFixture("cam1", "Living room camera", "sp", "LSC mini camera", st, st,
		"basic_private", false, "motion_switch", true)
}

func cameraSetup(t *testing.T, streams map[string]string) (*handler, *recSink, *fakeAPI) {
	t.Helper()
	api := newFakeAPI(t)
	api.streams = streams
	api.load(fxCamera(), fxLight())
	h, out := startedHandler(t, api, nil)
	waitFor(t, "first poll", func() bool { return h.cycles.Load() >= 1 })
	return h, out, api
}

func TestCameraHasCameraCapability(t *testing.T) {
	_, out, _ := cameraSetup(t, nil)
	d, ok := out.device("cam1")
	if !ok {
		t.Fatal("camera not reported")
	}
	found := false
	for _, c := range d.Capabilities {
		if c.Type == pluginsdk.TypeCamera {
			found = true
			if c.ExternalID != "cam1/camera" || c.Name != "Kamera" {
				t.Errorf("camera cap = %+v", c)
			}
		}
	}
	if !found {
		t.Error("no camera capability")
	}
	if st := out.state("cam1/camera"); st.Avail != pluginsdk.Available {
		t.Errorf("camera state = %+v", st)
	}
	// other DPs stay available
	if _, ok := out.device("cam1"); !ok || out.state("cam1/motion_switch").Avail != pluginsdk.Available {
		t.Error("camera DPs lost")
	}
}

func TestNonCameraHasNoCameraCapability(t *testing.T) {
	_, out, _ := cameraSetup(t, nil)
	d, _ := out.device("light1")
	for _, c := range d.Capabilities {
		if c.Type == pluginsdk.TypeCamera {
			t.Errorf("light has camera capability %+v", c)
		}
	}
}

func TestStreamAllocatesRTSP(t *testing.T) {
	h, out, api := cameraSetup(t, map[string]string{"rtsp": camRTSP, "hls": camHLS})
	src, err := h.Stream(context.Background(), "cam1/camera")
	if err != nil {
		t.Fatal(err)
	}
	if src.URL != camRTSP || src.Kind != pluginsdk.StreamRTSP || src.ExpiresAt.IsZero() {
		t.Errorf("source = %+v", src)
	}
	if n := len(api.callsTo(routeAllocate)); n != 1 {
		t.Errorf("%d allocate calls", n)
	}
	if strings.Contains(out.allLogs()+out.everything(), "SECRET") {
		t.Error("stream URL leaked into logs")
	}
}

func TestStreamFallsBackToHLS(t *testing.T) {
	h, _, _ := cameraSetup(t, map[string]string{"hls": camHLS}) // rtsp refused by the fake
	src, err := h.Stream(context.Background(), "cam1/camera")
	if err != nil || src.URL != camHLS || src.Kind != pluginsdk.StreamHLS {
		t.Errorf("src=%+v err=%v", src, err)
	}
}

func TestStreamNotSubscribed(t *testing.T) {
	h, _, api := cameraSetup(t, map[string]string{"rtsp": camRTSP})
	api.force(routeAllocate, 28841105)
	_, err := h.Stream(context.Background(), "cam1/camera")
	var pe *pluginsdk.Error
	if !errors.As(err, &pe) || pe.Code != "not_subscribed" || !strings.Contains(pe.Message, "IoT Video Live Stream") {
		t.Errorf("err = %v", err)
	}
	if n := len(api.callsTo(routeAllocate)); n != 1 {
		t.Errorf("no fallback expected, %d calls", n)
	}
}

func TestStreamOffline(t *testing.T) {
	h, _, api := cameraSetup(t, map[string]string{"rtsp": camRTSP})
	api.force(routeAllocate, codeDeviceOffline)
	_, err := h.Stream(context.Background(), "cam1/camera")
	var pe *pluginsdk.Error
	if !errors.As(err, &pe) || pe.Code != "unavailable" {
		t.Errorf("cloud says offline: err = %v", err)
	}
	// known offline: no call at all
	api.force(routeAllocate, 0)
	api.setOnline("cam1", false)
	h.requestRefresh()
	waitFor(t, "unavailable", func() bool { return !h.camOnline() })
	before := len(api.callsTo(routeAllocate))
	if _, err := h.Stream(context.Background(), "cam1/camera"); !errors.As(err, &pe) || pe.Code != "unavailable" {
		t.Errorf("offline: err = %v", err)
	}
	if len(api.callsTo(routeAllocate)) != before {
		t.Error("offline camera was asked for a stream")
	}
}

func TestStreamRejectsUnexpectedScheme(t *testing.T) {
	h, out, _ := cameraSetup(t, map[string]string{"rtsp": "ftp://203.0.113.9/SECRET-a", "hls": "http://host.invalid/SECRET-b"})
	src, err := h.Stream(context.Background(), "cam1/camera")
	if err == nil || src.URL != "" {
		t.Fatalf("accepted: %+v", src)
	}
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(out.allLogs()+out.everything(), "SECRET") {
		t.Errorf("URL leaked: %v", err)
	}
}

func TestStreamRejectsOtherCapabilities(t *testing.T) {
	h, _, _ := cameraSetup(t, map[string]string{"rtsp": camRTSP})
	if _, err := h.Stream(context.Background(), "light1/light"); err == nil {
		t.Error("light accepted as camera")
	}
	if _, err := h.Stream(context.Background(), "../x/camera"); err == nil {
		t.Error("unknown ID accepted")
	}
}

func (h *handler) camOnline() bool {
	t, _ := h.b.lookup("cam1/camera")
	return t.online
}
