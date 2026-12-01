package main

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// defaultLocale is used when the core sends no or an unknown language.
const defaultLocale = "de"

// normalizeLocale reduces the system language sent by the core ("de", "en",
// perhaps "de-DE") to a supported one; anything else becomes "de".
func normalizeLocale(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	if l == "de" || l == "en" {
		return l
	}
	return defaultLocale
}

// nameDE and nameEN are the capability names by capability key. The key is
// the DP code, or "light", "cover" and "climate" for the grouped devices.
var nameDE = map[string]string{
	// grouped capabilities and switches
	"light": "Licht", "cover": "Rollo", "climate": "Thermostat",
	"camera": "Kamera", "switch": "Schalter", "switch_led": "Licht", "switch_usb": "USB",
	// measurements and sensors
	"cur_power": "Leistung", "cur_voltage": "Spannung", "cur_current": "Strom", "add_ele": "Energie",
	"va_temperature": "Temperatur", "temp_current": "Temperatur",
	"va_humidity": "Luftfeuchtigkeit", "humidity_value": "Luftfeuchtigkeit",
	"battery_percentage": "Batterie", "battery_state": "Batteriezustand",
	"doorcontact_state": "Tür", "pir": "Bewegung", "presence_state": "Anwesenheit",
	"watersensor_state": "Wasseralarm", "smoke_sensor_status": "Rauch",
	"smoke_sensor_state": "Rauchzustand", "co_state": "CO",
	// fountain
	"filter_life": "Filter-Restlaufzeit", "filter_reset": "Filter zurücksetzen",
	"pump_reset": "Pumpe zurücksetzen", "pump_time": "Pumpenlaufzeit",
	"uv": "UV-Licht", "uv_runtime": "UV-Laufzeit", "water_level": "Wasserstand",
	"water_reset": "Wasser zurücksetzen", "water_time": "Wasserlaufzeit",
	// smart plug
	"child_lock": "Kindersicherung", "countdown": "Countdown", "cycle_time": "Zeitplan",
	"electric_coe": "Strom-Kalibrierung", "electricity_coe": "Energie-Kalibrierung",
	"fault": "Störung", "light_mode": "Anzeigemodus", "overcharge_switch": "Überladeschutz",
	"power_coe": "Leistungs-Kalibrierung", "random_time": "Zufallszeit",
	"relay_status": "Zustand beim Einschalten", "switch_inching": "Tippbetrieb",
	"voltage_coe": "Spannungs-Kalibrierung",
	// camera
	"alarm_message": "Alarmnachricht", "basic_anti_flicker": "Flackerunterdrückung",
	"basic_flip": "Bild spiegeln", "basic_nightvision": "Nachtsicht", "basic_osd": "Zeitstempel im Bild",
	"basic_private": "Privatmodus", "decibel_sensitivity": "Lautstärke-Empfindlichkeit",
	"decibel_switch": "Geräuscherkennung", "decibel_upload": "Geräuschmeldung",
	"humanoid_filter": "Personenfilter", "initiative_message": "Aktive Nachricht",
	"motion_area": "Bewegungsbereich", "motion_area_switch": "Bewegungsbereich aktiv",
	"motion_sensitivity": "Bewegungsempfindlichkeit", "motion_switch": "Bewegungserkennung",
	"movement_detect_pic": "Bewegungsfoto", "record_mode": "Aufnahmemodus", "record_switch": "Aufnahme",
	"sd_format": "SD-Karte formatieren", "sd_format_state": "SD-Formatierung", "sd_status": "SD-Karte",
	"sd_storge": "SD-Speicher", "siren_switch": "Sirene",
}

var nameEN = map[string]string{
	"light": "Light", "cover": "Cover", "climate": "Thermostat",
	"camera": "Camera", "switch": "Switch", "switch_led": "Light", "switch_usb": "USB",
	"cur_power": "Power", "cur_voltage": "Voltage", "cur_current": "Current", "add_ele": "Energy",
	"va_temperature": "Temperature", "temp_current": "Temperature",
	"va_humidity": "Humidity", "humidity_value": "Humidity",
	"battery_percentage": "Battery", "battery_state": "Battery state",
	"doorcontact_state": "Door", "pir": "Motion", "presence_state": "Presence",
	"watersensor_state": "Water leak", "smoke_sensor_status": "Smoke",
	"smoke_sensor_state": "Smoke state", "co_state": "CO",
	"filter_life": "Filter life", "filter_reset": "Reset filter",
	"pump_reset": "Reset pump", "pump_time": "Pump run time",
	"uv": "UV light", "uv_runtime": "UV run time", "water_level": "Water level",
	"water_reset": "Reset water", "water_time": "Water run time",
	"child_lock": "Child lock", "countdown": "Countdown", "cycle_time": "Schedule",
	"electric_coe": "Current calibration", "electricity_coe": "Energy calibration",
	"fault": "Fault", "light_mode": "Indicator mode", "overcharge_switch": "Overcharge protection",
	"power_coe": "Power calibration", "random_time": "Random timer",
	"relay_status": "Power-on behavior", "switch_inching": "Inching",
	"voltage_coe":   "Voltage calibration",
	"alarm_message": "Alarm message", "basic_anti_flicker": "Anti-flicker",
	"basic_flip": "Flip image", "basic_nightvision": "Night vision", "basic_osd": "Timestamp overlay",
	"basic_private": "Privacy mode", "decibel_sensitivity": "Sound sensitivity",
	"decibel_switch": "Sound detection", "decibel_upload": "Sound notification",
	"humanoid_filter": "Person filter", "initiative_message": "Proactive message",
	"motion_area": "Motion area", "motion_area_switch": "Motion area enabled",
	"motion_sensitivity": "Motion sensitivity", "motion_switch": "Motion detection",
	"movement_detect_pic": "Motion photo", "record_mode": "Recording mode", "record_switch": "Recording",
	"sd_format": "Format SD card", "sd_format_state": "SD format state", "sd_status": "SD card",
	"sd_storge": "SD storage", "siren_switch": "Siren",
}

// numbered matches a code or value with a trailing number: switch_2,
// switch_usb1, countdown_1, level_3.
var numbered = regexp.MustCompile(`^(.*?)_?([0-9]+)$`)

// splitNumber splits a trailing number off a code: "switch_usb1" becomes
// "switch_usb" and "1". The base is empty if there is no number or nothing
// but the number.
func splitNumber(code string) (base, num string) {
	m := numbered.FindStringSubmatch(code)
	if m == nil || m[1] == "" {
		return "", ""
	}
	if n, err := strconv.Atoi(m[2]); err == nil {
		return m[1], strconv.Itoa(n)
	}
	return m[1], m[2]
}

// capName returns the name of the capability with the given key in the
// locale (normalized here), and false for a code the table does not know;
// the caller then keeps its readable fallback. A numbered variant of a
// known code gets its number behind the name ("Schalter 2", "USB 1").
func capName(locale, key string) (string, bool) {
	table := nameDE
	if normalizeLocale(locale) == "en" {
		table = nameEN
	}
	if n, ok := table[key]; ok {
		return n, true
	}
	if base, num := splitNumber(key); base != "" {
		if n, ok := table[base]; ok {
			return n + " " + num, true
		}
	}
	return "", false
}

// localizeNames gives the capabilities their name in the locale where the
// code is known, and the options of selects and thermostat modes their
// labels ("option_labels", "mode_labels": value to label; options without a
// label are left out and show their raw value). It runs before the keys
// are made unique, while a key is still the DP code.
func localizeNames(specs []capSpec, locale string) {
	for i := range specs {
		c := &specs[i].cap
		if n, ok := capName(locale, c.Key); ok {
			c.Name = n
		}
		switch c.Type {
		case pluginsdk.TypeSelect:
			if opts, ok := c.Attributes["options"].([]string); ok {
				if l := optionLabels(locale, c.Key, opts); l != nil {
					c.Attributes["option_labels"] = l
				}
			}
		case pluginsdk.TypeClimate:
			if modes, ok := c.Attributes["modes"].([]string); ok {
				if l := optionLabels(locale, "mode", modes); l != nil {
					c.Attributes["mode_labels"] = l
				}
			}
		}
	}
}
