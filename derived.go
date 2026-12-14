package main

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// Derived capabilities: values packed into one raw or bitmap DP are
// additionally reported as capabilities of their own. The packed DP keeps
// its diagnostic text sensor, so existing keys stay as they are.

// phaseCodes are the raw DPs of energy meters with the packed values of one
// phase.
var phaseCodes = map[string]bool{"phase_a": true, "phase_b": true, "phase_c": true}

// phaseLen is the size of a decoded phase value. Assumption (Tuya's
// standard for energy meters, as also read by other integrations): the
// value is base64 of 8 bytes, big endian: bytes 0-1 voltage in 0.1 V,
// bytes 2-4 current in mA, bytes 5-7 power in W.
const phaseLen = 8

// decodePhase unpacks a phase value; ok is false for anything but a base64
// string of exactly phaseLen bytes.
func decodePhase(v any) (volt, amp, watt float64, ok bool) {
	s, isStr := v.(string)
	if !isStr {
		return 0, 0, 0, false
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != phaseLen {
		return 0, 0, 0, false
	}
	volt = float64(int(b[0])<<8|int(b[1])) / 10
	amp = float64(int(b[2])<<16|int(b[3])<<8|int(b[4])) / 1000
	watt = float64(int(b[5])<<16 | int(b[6])<<8 | int(b[7]))
	return volt, amp, watt, true
}

// derivedSpecs adds the single values of packed DPs: voltage, current and
// power of the phase DPs, one binary sensor per labelled bit of a bitmap.
// existing are the capabilities already assigned; a derived key that is
// taken (by a DP code or an earlier derived key) is left out, so a derived
// capability never shifts or replaces another one.
func derivedSpecs(dps map[string]*dpSpec, existing []capSpec, locale string) []capSpec {
	taken := map[string]bool{}
	for _, s := range existing {
		taken[s.cap.Key] = true
	}
	for code := range dps { // a DP code is reserved even if its key was renamed
		taken[code] = true
	}
	var out []capSpec
	add := func(s capSpec) {
		if taken[s.cap.Key] {
			return
		}
		taken[s.cap.Key] = true
		out = append(out, s)
	}
	de := normalizeLocale(locale) == "de"
	for _, code := range sortedCodes(dps) {
		d := dps[code]
		switch {
		case d.Type == "raw" && phaseCodes[code]:
			for _, s := range phaseSpecs(d, de) {
				add(s)
			}
		case d.Type == "bitmap":
			for _, s := range bitSpecs(d, locale) {
				add(s)
			}
		}
	}
	return out
}

func phaseSpecs(d *dpSpec, de bool) []capSpec {
	phase := "Phase " + strings.ToUpper(strings.TrimPrefix(d.Code, "phase_"))
	names := [3]string{"Voltage", "Current", "Power"}
	if de {
		names = [3]string{"Spannung", "Strom", "Leistung"}
	}
	suffix := [3]string{"voltage", "current", "power"}
	unit := [3]string{"V", "A", "W"}
	var out []capSpec
	for i := range suffix {
		i := i
		out = append(out, capSpec{
			cap: pluginsdk.Capability{
				Key:        d.Code + "_" + suffix[i],
				Name:       names[i] + " " + phase,
				Type:       pluginsdk.TypeSensor,
				Attributes: map[string]any{"unit": unit[i]},
			},
			state: func(st map[string]any) map[string]any {
				v, a, w, ok := decodePhase(st[d.Code])
				if !ok {
					return map[string]any{}
				}
				return map[string]any{"value": [3]float64{v, a, w}[i]}
			},
		})
	}
	return out
}

// bitSpecs makes a binary sensor of every labelled bit of a bitmap DP; a
// set bit is a problem.
func bitSpecs(d *dpSpec, locale string) []capSpec {
	base := humanize(d.Code)
	if n, ok := capName(locale, d.Code); ok {
		base = n
	}
	var out []capSpec
	for bit, label := range d.Labels {
		label := strings.TrimSpace(label)
		if label == "" {
			continue
		}
		mask := uint64(1) << uint(bit)
		out = append(out, capSpec{
			cap: pluginsdk.Capability{
				Key:  d.Code + "_" + label,
				Name: fmt.Sprintf("%s: %s", base, humanize(label)),
				Type: pluginsdk.TypeBinarySensor,
			},
			state: func(st map[string]any) map[string]any {
				f, ok := st[d.Code].(float64)
				if !ok || f < 0 {
					return map[string]any{}
				}
				on := uint64(f)&mask != 0
				return map[string]any{"on": on, "problem": on}
			},
		})
		if bit == 63 {
			break
		}
	}
	return out
}
