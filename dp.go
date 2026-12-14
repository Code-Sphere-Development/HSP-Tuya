package main

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// dpSpec describes one data point (DP) of a device, from its
// specifications; Tuya calls the writable ones "functions" and the readable
// ones "status".
type dpSpec struct {
	Code     string
	Type     string // lower case: boolean, integer, enum, string, json, raw, bitmap ...
	Writable bool

	// Integer: raw limits and step (display value = raw / 10^Scale).
	Min, Max, Step float64
	Scale          int
	Unit           string
	// Enum: the allowed values.
	Range []string
	// Bitmap: the label of each bit, lowest bit first.
	Labels []string
	// Values is the parsed "values" of the specification (nil if empty or
	// unreadable); json DPs keep their sub-specification there.
	Values map[string]any
}

// hasRange says whether the integer limits are known.
func (d *dpSpec) hasRange() bool { return d.Max > d.Min }

func (d *dpSpec) factor() float64 { return math.Pow(10, float64(d.Scale)) }

// display converts a raw value to what is shown (scale is a power of ten).
func (d *dpSpec) display(raw float64) float64 { return raw / d.factor() }

// toRaw converts a display value back: scaled, snapped to the step and
// limited to min/max where those are known.
func (d *dpSpec) toRaw(display float64) float64 {
	raw := math.Round(display * d.factor())
	if d.Step > 1 {
		raw = d.Min + math.Round((raw-d.Min)/d.Step)*d.Step
	}
	if d.hasRange() {
		raw = math.Min(math.Max(raw, d.Min), d.Max)
	}
	return raw
}

// maxExactRaw is the largest raw value that is exact as a float64 (2^53);
// without limits in the specification nothing else bounds a value.
const maxExactRaw = 1 << 53

// rawValue is toRaw as an integer for the command; a value that cannot be
// represented (without known limits) is refused.
func (d *dpSpec) rawValue(display float64) (int64, error) {
	raw := d.toRaw(display)
	if math.IsNaN(raw) || math.Abs(raw) > maxExactRaw {
		return 0, invalidArgs("the value is out of range")
	}
	return int64(raw), nil
}

func (d *dpSpec) inRange(option string) bool {
	if len(d.Range) == 0 {
		return true // unknown range: let the cloud decide
	}
	for _, r := range d.Range {
		if r == option {
			return true
		}
	}
	return false
}

// specSet is the parsed answer of /specifications: all DPs by code.
type specSet struct {
	Category string
	DPs      map[string]*dpSpec
}

// rawDP is one entry of "functions" or "status" in the specifications.
type rawDP struct {
	Code   string `json:"code"`
	Type   string `json:"type"`
	Values string `json:"values"`
}

// parseSpecifications reads the result of /specifications. It is tolerant:
// values may be empty or unreadable, fields missing (defaults), types are
// matched in any case.
func parseSpecifications(raw json.RawMessage) (*specSet, error) {
	var in struct {
		Category  string  `json:"category"`
		Functions []rawDP `json:"functions"`
		Status    []rawDP `json:"status"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	set := &specSet{Category: in.Category, DPs: map[string]*dpSpec{}}
	for _, f := range in.Functions {
		if f.Code != "" {
			set.DPs[f.Code] = newDPSpec(f, true)
		}
	}
	for _, s := range in.Status {
		if s.Code == "" {
			continue
		}
		if have := set.DPs[s.Code]; have != nil {
			if have.Values == nil && s.Values != "" { // the status entry knows more
				set.DPs[s.Code] = newDPSpec(s, true)
			}
			continue
		}
		set.DPs[s.Code] = newDPSpec(s, false)
	}
	return set, nil
}

func newDPSpec(r rawDP, writable bool) *dpSpec {
	d := &dpSpec{Code: r.Code, Type: strings.ToLower(r.Type), Writable: writable, Step: 1}
	if r.Values != "" {
		_ = json.Unmarshal([]byte(r.Values), &d.Values)
	}
	switch d.Type {
	case "integer":
		d.Min, _ = toNumber(d.Values["min"])
		d.Max, _ = toNumber(d.Values["max"])
		if s, ok := toNumber(d.Values["step"]); ok && s > 0 {
			d.Step = s
		}
		if s, ok := toNumber(d.Values["scale"]); ok && s >= 0 && s <= 9 {
			d.Scale = int(s)
		}
		d.Unit, _ = d.Values["unit"].(string)
	case "bitmap":
		if list, ok := d.Values["label"].([]any); ok {
			for _, v := range list {
				s, _ := v.(string)
				d.Labels = append(d.Labels, s)
			}
		}
	case "enum":
		if list, ok := d.Values["range"].([]any); ok {
			for _, v := range list {
				if s, ok := v.(string); ok {
					d.Range = append(d.Range, s)
				}
			}
		}
	}
	return d
}

// inferDP types a DP the specifications do not know from its current
// value. It is read-only: nothing is known about how to write it.
func inferDP(code string, v any) *dpSpec {
	d := &dpSpec{Code: code, Step: 1}
	switch v.(type) {
	case bool:
		d.Type = "boolean"
	case float64:
		d.Type = "integer"
	case string:
		d.Type = "string"
	default:
		d.Type = "json"
	}
	return d
}

// mergeDPs is the set of DPs of a device: those of the specifications plus
// those that only show up in the status (typed from their value). The
// result is never nil.
func mergeDPs(specs *specSet, status map[string]any) map[string]*dpSpec {
	dps := map[string]*dpSpec{}
	if specs != nil {
		for code, d := range specs.DPs {
			dps[code] = d
		}
	}
	for code, v := range status {
		if dps[code] == nil {
			dps[code] = inferDP(code, v)
		}
	}
	return dps
}

// sortedCodes returns the DP codes in order.
func sortedCodes(dps map[string]*dpSpec) []string {
	codes := make([]string, 0, len(dps))
	for c := range dps {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	return codes
}

// toNumber reads a JSON number, or a number in a string (some specifications
// quote their limits).
func toNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}
