package main

import (
	"encoding/base64"
	"fmt"
	"math"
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
			for _, b := range bitSpecs(d, locale) {
				if taken[b.spec.cap.Key] { // fixed fallback, stable as the index is
					b.spec.cap.Key = fmt.Sprintf("%s_bit%d", d.Code, b.bit)
				}
				add(b.spec)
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

// bitSpec is the capability of one bit.
type bitSpec struct {
	spec capSpec
	bit  int
}

// keyPart turns a label into a key part: lower case, everything but
// [a-z0-9_] becomes "_", runs of "_" collapse, at most 32 characters. An
// empty result becomes "bit<N>".
func keyPart(label string, bit int) string {
	var b strings.Builder
	for _, r := range strings.ToLower(label) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
			b.WriteByte('_')
		}
	}
	k := b.String()
	if len(k) > 32 {
		k = k[:32]
	}
	k = strings.Trim(k, "_")
	if k == "" {
		return fmt.Sprintf("bit%d", bit)
	}
	return k
}

// bitState reads the bitmap value; ok is false for anything that is not a
// whole number from 0 to 2^63-1 (including NaN and infinity), so a broken
// value is "unknown" and never reads as "all bits off".
func bitState(v any) (uint64, bool) {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f >= 1<<63 {
		return 0, false
	}
	return uint64(f), true
}

// bitSpecs makes a binary sensor of every labelled bit (at most 64) of a
// bitmap DP; a set bit is a problem.
func bitSpecs(d *dpSpec, locale string) []bitSpec {
	base := humanize(d.Code)
	if n, ok := capName(locale, d.Code); ok {
		base = n
	}
	var out []bitSpec
	for bit, label := range d.Labels {
		if bit > 63 {
			break
		}
		label := strings.TrimSpace(label)
		if label == "" {
			continue
		}
		mask := uint64(1) << uint(bit)
		out = append(out, bitSpec{bit: bit, spec: capSpec{
			cap: pluginsdk.Capability{
				Key:  d.Code + "_" + keyPart(label, bit),
				Name: fmt.Sprintf("%s: %s", base, humanize(label)),
				Type: pluginsdk.TypeBinarySensor,
			},
			state: func(st map[string]any) map[string]any {
				v, ok := bitState(st[d.Code])
				if !ok {
					return map[string]any{}
				}
				on := v&mask != 0
				return map[string]any{"on": on, "problem": on}
			},
		}})
	}
	return out
}
