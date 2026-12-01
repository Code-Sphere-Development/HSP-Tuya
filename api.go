package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// maxBatch is the most devices the cloud returns the status of per call.
const maxBatch = 20

// dpValue is one status entry: a DP code with its current raw value.
type dpValue struct {
	Code  string `json:"code"`
	Value any    `json:"value"`
}

// deviceEntry is a device of the device list or the batch status. It has
// no field for the device's local_key: that never leaves the decoder.
type deviceEntry struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	ProductID   string    `json:"product_id"`
	ProductName string    `json:"product_name"`
	UUID        string    `json:"uuid"`
	Online      bool      `json:"online"`
	Sub         bool      `json:"sub"`
	Status      []dpValue `json:"status"`
}

// statusMap turns the status entries into a map by DP code.
func statusMap(values []dpValue) map[string]any {
	m := make(map[string]any, len(values))
	for _, v := range values {
		if v.Code != "" {
			m[v.Code] = v.Value
		}
	}
	return m
}

// decodeDevices reads a device list, which is either a plain list or an
// object holding it under "devices" (the two endpoints differ).
func decodeDevices(data json.RawMessage) ([]deviceEntry, error) {
	var list []deviceEntry
	if err := json.Unmarshal(data, &list); err == nil {
		return list, nil
	}
	var wrapped struct {
		Devices []deviceEntry `json:"devices"`
	}
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return nil, errors.New("tuya device list has an unexpected shape")
	}
	return wrapped.Devices, nil
}

// safeDevices drops entries whose ID is not a plain ID: it becomes part of
// request paths.
func safeDevices(list []deviceEntry, err error) ([]deviceEntry, error) {
	if err != nil {
		return nil, err
	}
	out := list[:0]
	for _, e := range list {
		if validID.MatchString(e.ID) {
			out = append(out, e)
		}
	}
	return out, nil
}

var errInvalidID = errors.New("invalid device ID")

// devicePath is the path below a device, or an error for an invalid ID.
func devicePath(id, tail string) (string, error) {
	if !validID.MatchString(id) {
		return "", errInvalidID
	}
	return "/v1.0/devices/" + url.PathEscape(id) + tail, nil
}

// devicePageSize and maxDevicePages bound the device list: 100 per page,
// at most 50 pages (5000 devices) per round.
const (
	devicePageSize = 100
	maxDevicePages = 50
)

// devices lists the devices of all app accounts linked to the cloud project
// (Devices -> Link App Account), page by page. The uid in the token of the
// simple mode is the developer account, not the app account: its
// /v1.0/users/{uid}/devices answers 1106.
func (c *client) devices(ctx context.Context) ([]deviceEntry, error) {
	var all []deviceEntry
	lastKey := ""
	for page := 0; page < maxDevicePages; page++ {
		q := url.Values{"size": {strconv.Itoa(devicePageSize)}}
		if lastKey != "" {
			q.Set("last_row_key", lastKey)
		}
		data, err := c.call(ctx, http.MethodGet, "/v1.0/iot-01/associated-users/devices", q, nil)
		if err != nil {
			return nil, err
		}
		var res struct {
			Devices    []deviceEntry `json:"devices"`
			HasMore    bool          `json:"has_more"`
			LastRowKey string        `json:"last_row_key"`
		}
		if err := json.Unmarshal(data, &res); err != nil {
			return nil, errors.New("tuya device list has an unexpected shape")
		}
		if len(res.Devices) > devicePageSize {
			return nil, errors.New("tuya device list page is larger than requested")
		}
		all = append(all, res.Devices...)
		if !res.HasMore {
			return safeDevices(all, nil)
		}
		// An incomplete list must not count as the whole list (devices
		// missing from it are removed), and a repeated key would page forever.
		if res.LastRowKey == "" || res.LastRowKey == lastKey {
			return nil, errors.New("tuya device list paging does not advance")
		}
		lastKey = res.LastRowKey
	}
	return nil, errors.New("tuya device list has too many pages")
}

// specifications reads the DPs of one device.
func (c *client) specifications(ctx context.Context, id string) (*specSet, error) {
	path, err := devicePath(id, "/specifications")
	if err != nil {
		return nil, err
	}
	data, err := c.call(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	set, err := parseSpecifications(data)
	if err != nil {
		return nil, errors.New("tuya specifications have an unexpected shape")
	}
	return set, nil
}

// batchStatus reads online state and status of up to maxBatch devices.
func (c *client) batchStatus(ctx context.Context, ids []string) ([]deviceEntry, error) {
	if len(ids) > maxBatch {
		return nil, errors.New("too many devices for one status call")
	}
	for _, id := range ids {
		if !validID.MatchString(id) {
			return nil, errInvalidID
		}
	}
	data, err := c.call(ctx, http.MethodGet, "/v1.0/devices", url.Values{"device_ids": {strings.Join(ids, ",")}}, nil)
	if err != nil {
		return nil, err
	}
	return safeDevices(decodeDevices(data))
}

// deviceStatus reads the status of one device.
func (c *client) deviceStatus(ctx context.Context, id string) (map[string]any, error) {
	path, err := devicePath(id, "/status")
	if err != nil {
		return nil, err
	}
	data, err := c.call(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	var values []dpValue
	if err := json.Unmarshal(data, &values); err != nil {
		return nil, errors.New("tuya device status has an unexpected shape")
	}
	return statusMap(values), nil
}

// dpCommand is one DP to set; Value is the raw value.
type dpCommand struct {
	Code  string `json:"code"`
	Value any    `json:"value"`
}

// sendCommands sets DPs of one device.
func (c *client) sendCommands(ctx context.Context, id string, cmds []dpCommand) error {
	path, err := devicePath(id, "/commands")
	if err != nil {
		return err
	}
	_, err = c.call(ctx, http.MethodPost, path, nil, map[string]any{"commands": cmds})
	return err
}

// Stream types of the IPC stream API and the URL scheme each must come
// back with. The core takes rtsp:// (not rtsps://) for kind rtsp and
// http(s):// for hls; the plugin accepts only https for hls.
const (
	streamTypeRTSP = "rtsp"
	streamTypeHLS  = "hls"
)

var errStreamShape = errors.New("tuya stream answer has an unexpected shape")

// allocateStream asks for a time-limited live stream URL of a camera
// (IoT Video Live Stream service). The URL is a bearer-like secret: it is
// returned to the caller only, never put into an error or a log line. It
// is accepted only if its scheme fits the type.
//
// UNVERIFIED: the path is in Tuya's API list; body and answer ({"url": ...})
// follow the usual shape and are adjustable here.
func (c *client) allocateStream(ctx context.Context, id, streamType string) (string, error) {
	path, err := devicePath(id, "/stream/actions/allocate")
	if err != nil {
		return "", err
	}
	data, err := c.call(ctx, http.MethodPost, path, nil, map[string]any{"type": streamType})
	if err != nil {
		return "", err
	}
	var res struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(data, &res) != nil || res.URL == "" {
		return "", errStreamShape
	}
	u, err := url.Parse(res.URL)
	if err != nil || u.Host == "" {
		return "", errStreamShape
	}
	want := map[string]string{streamTypeRTSP: "rtsp", streamTypeHLS: "https"}[streamType]
	if want == "" || strings.ToLower(u.Scheme) != want {
		return "", errors.New("tuya stream answer has an unexpected URL scheme")
	}
	return res.URL, nil
}
