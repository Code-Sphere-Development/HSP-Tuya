package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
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

// devices lists the devices linked to the cloud project's user.
func (c *client) devices(ctx context.Context) ([]deviceEntry, error) {
	tok, err := c.ensureToken(ctx)
	if err != nil {
		return nil, err
	}
	if !validID.MatchString(tok.uid) {
		return nil, errors.New("tuya token answer has no user ID")
	}
	data, err := c.call(ctx, http.MethodGet, "/v1.0/users/"+url.PathEscape(tok.uid)+"/devices", nil, nil)
	if err != nil {
		return nil, err
	}
	return safeDevices(decodeDevices(data))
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
