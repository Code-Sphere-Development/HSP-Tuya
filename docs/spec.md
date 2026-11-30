# HSP-Tuya – Spezifikation

HomeSphere-Plugin (Go, `pluginsdk`) für Tuya-/Smart-Life-Geräte über die
**Tuya-Cloud-OpenAPI** (Tuya IoT Development Platform, Cloud-Projekt mit
Access ID / Access Secret, mit dem Smart-Life-Konto des Nutzers verknüpft).
Lokale Steuerung (LAN-Protokoll) ist ausdrücklich nicht Teil von v0.1.
Vorbild für Aufbau, Makefile, Tests und Manifest ist `HSP-Philips-Hue`
(`/Users/colilg/PhpstormProjects/HSP-Philips-Hue`).

## Ziele und Grenzen

- Volle Gerätefunktionalität: jede Funktion (Data Point, „DP“) eines Geräts
  wird abgebildet. Bekannte DP-Codes werden passende Funktionen (Licht,
  Schalter, Rollladen, Sensoren …). Unbekannte DPs werden **generisch**
  abgebildet (siehe unten); was sich gar nicht abbilden lässt, wird eine
  Diagnose-Funktion (`Capability.Diagnostic = true`).
- Zugangsdaten nur in der Plugin-Konfiguration (Secret als
  `format: password`, der Kern versiegelt es). Secret und Token nie loggen.
- Tests sprechen **nie** die echte Tuya-Cloud an: ein `httptest`-Server
  bildet die API nach.

## Konfiguration (`plugin/schema.json`)

| Feld | Typ | Bedeutung |
|---|---|---|
| `region` | enum `cn`, `us`, `us-east`, `eu`, `eu-west`, `in`, `sg`; Standard `eu` | Rechenzentrum |
| `access_id` | string, Pflicht | Access ID (Client ID) des Cloud-Projekts |
| `access_secret` | string, `format: password`, Pflicht | Access Secret |
| `poll_seconds` | integer 10–600, Standard 30 | Abfrageintervall |

Basis-URLs: `cn` https://openapi.tuyacn.com, `us` https://openapi.tuyaus.com,
`us-east` https://openapi-ueaz.tuyaus.com, `eu` https://openapi.tuyaeu.com,
`eu-west` https://openapi-weaz.tuyaeu.com, `in` https://openapi.tuyain.com,
`sg` https://openapi-sg.iotbing.com. Im Code überschreibbar (Tests).

## Signatur (verbindlich)

Header jedes Aufrufs: `client_id`, `sign`, `sign_method: HMAC-SHA256`,
`t` (13-stelliger Millisekunden-Zeitstempel), `lang: en`; bei Geschäfts-
aufrufen zusätzlich `access_token`; `nonce` (zufällige UUID ohne Bindestriche)
wird gesendet und signiert. POST mit `Content-Type: application/json`.

```
stringToSign = METHOD + "\n" + sha256hex(body) + "\n" + "" + "\n" + URL
URL          = Pfad [+ "?" + Query-Paare nach Schlüssel sortiert, "&"-verbunden]
Token:       str = client_id + t + nonce + stringToSign
Geschäft:    str = client_id + access_token + t + nonce + stringToSign
sign         = HEX(HMAC-SHA256(str, access_secret)) in GROSSBUCHSTABEN
```

`sha256hex("")` = `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`.
Der mittlere Block ist leer (keine `Signature-Headers`).

Pflicht-Testvektor aus der Tuya-Doku (mit Signature-Headers `area_id:call_id`;
die Signaturfunktion muss den Header-Block als Parameter annehmen, damit der
Test ihn setzen kann): Token-Aufruf `GET /v1.0/token?grant_type=1`,
client_id `1KAD46OrT9HafiKdsXeg`, secret `4OHBOnWOqaEC1mWXOpVL3yV50s0qGSRC`,
t `1588925778000`, nonce `5138cc3a9033d69856923fd07b491173`,
Header-Block `area_id:29a33e8796834b1efa6\ncall_id:8afdb70ab2ed11eb85290242ac130003\n`
→ sign `9E48A3E93B302EEECC803C7241985D0A34EB944F40FB573C7B5C2A82158AF13E`.
(Falls der Vektor mit diesen Header-Werten nicht aufgeht: die Werte stammen
aus der Doku-Seite „Sign Requests for Cloud Authorization“; den Test dann mit
einem eigenen, im Test nachgerechneten Vektor ersetzen und das im Bericht
vermerken.)

## API

- Antwort `{"success": bool, "code": int, "msg": str, "result": any, "t": int}`.
- Token: `GET /v1.0/token?grant_type=1` → `result.access_token`,
  `result.refresh_token`, `result.expire_time` (Sekunden), `result.uid`.
  Erneuern: `GET /v1.0/token/{refresh_token}`; proaktiv 60 s vor Ablauf.
  `code 1010` (abgelaufen): Token verwerfen, neu holen, Aufruf einmal
  wiederholen. 1011/1012/1400 ebenso einmal neu holen.
- Fehler mit Klartext für den Status:
  1004 Signatur ungültig, 1005 Client-ID ungültig, 1106 keine Berechtigung
  (Gerät/Konto nicht verknüpft), 1114 IP nicht freigegeben, 1199/1110
  zu viele Anfragen (Abfrage für eine Runde aussetzen), 28841001/28841002/
  28841003/28841004 Cloud-Abo fehlt/abgelaufen („im Tuya-Konto verlängern“),
  28841101–28841106 API nicht abonniert.
- Geräte: `GET /v1.0/users/{uid}/devices` → `result` ist eine Liste von
  Geräten mit `id`, `name`, `category`, `product_id`, `product_name`,
  `online`, `uuid`, `ip`, `sub`, `status` ([{code, value}]). `local_key`
  wird nie gespeichert, geloggt oder gemeldet.
- Funktionen: `GET /v1.0/devices/{id}/specifications` → `result.category`,
  `result.functions` ([{code, type, values}], schreibbar),
  `result.status` ([{code, type, values}], lesbar). `values` ist ein
  JSON-String: Integer `{"min","max","scale","step","unit"}`, Enum
  `{"range": [...]}`, Boolean `{}`, sonst (Json/String/Raw) beliebig.
  Tolerant parsen (fehlende Felder → Standardwerte; scale ist Zehnerpotenz:
  Anzeigewert = Rohwert / 10^scale).
- Status: `GET /v1.0/devices/{id}/status` → [{code, value}]; für viele
  Geräte `GET /v1.0/devices?device_ids=a,b,…` (höchstens 20 je Aufruf),
  Status je Gerät in `status`.
- Befehle: `POST /v1.0/devices/{id}/commands` `{"commands": [{"code", "value"}]}`.

## Abbildung

Gerät: `ExternalID = id`, Name `name`, Hersteller „Tuya“, Modell
`product_name`, Identifier `uuid`. Verfügbarkeit aus `online`.

Bekannte DP-Codes (Präfixe/Zahlen-Suffixe wie `switch_1…switch_6`
berücksichtigen; Integer-Werte mit `scale` umrechnen):

| DP-Codes | Funktion |
|---|---|
| `switch_led` (+ `bright_value`/`bright_value_v2`, `temp_value`/`temp_value_v2`, `colour_data`/`colour_data_v2`, `work_mode`) | light (an/aus, Helligkeit 0–100 % aus min/max, Farbtemperatur auf Kelvin 2700–6500 abgebildet, Farbe HSV) |
| `switch`, `switch_1`…`switch_n`, `switch_usb1`… | switch (je ein Schalter, bei Steckdosen Hint `outlet`) |
| `control` (open/close/stop) + `percent_control`/`percent_state` | cover |
| `cur_power` (W), `cur_voltage` (V), `cur_current` (mA), `add_ele` (kWh) | sensor |
| `va_temperature`, `temp_current` | sensor Hint `temperature`, `°C` |
| `va_humidity`, `humidity_value` | sensor Hint `humidity`, `%` |
| `battery_percentage`, `battery_state` | sensor Hint `battery` |
| `doorcontact_state` | binary_sensor Hint `door` |
| `pir`, `presence_state` | binary_sensor Hint `motion` |
| `watersensor_state` | binary_sensor Hint `water` |
| `smoke_sensor_status`, `smoke_sensor_state` | binary_sensor Hint `smoke` |
| `co_state` | binary_sensor Hint `co` |
| `temp_set` + `mode` + `switch` (Kategorie `wk`/`wkf`) | climate (Solltemperatur, Modi) |

Generische Abbildung aller übrigen DPs (nichts geht verloren):
- schreibbar (in `functions`), Boolean → `switch`
- schreibbar, Integer → `number` (min/max/step aus `values`, Einheit)
- schreibbar, Enum → `select` (Optionen aus `range`)
- nur lesbar (nur in `status`), Boolean → `binary_sensor`; Integer → `sensor`
  mit Einheit; Enum/String → `sensor` (Text)
- Json/Raw/unbekannter Typ → `sensor` als Diagnose-Funktion mit Rohwert
Name der Funktion: DP-Code in lesbarer Form (z. B. `child_lock` →
„Child lock“); Key = DP-Code.

Befehle: Kern-Befehle (`turn_on`, `turn_off`, `toggle`, `set_brightness`,
`set_color_temp`, `set_color`, `open`, `close`, `stop`, `set_position`,
`set_value`, `select_option`, `set_temperature`, `set_hvac_mode` – genaue
Namen und Argumente aus `pluginsdk`/den Kern-Befehlen übernehmen) werden auf
DP-Befehle umgesetzt (Werte zurück auf Rohwerte mit `scale`, auf min/max
begrenzt). Nach einem Befehl das Gerät sofort neu abfragen; Schalter/Licht
`ConfirmsState: true`.

## Ablauf

- Start/Konfiguration: Token holen, Geräteliste, je Gerät Spezifikation
  (einmalig, bei neuen Geräten erneut), Geräte melden, dann Abfrage.
- Abfrage alle `poll_seconds`: Status in Blöcken zu 20 Geräten
  (`/v1.0/devices?device_ids=`), Geräteliste alle 10 Minuten.
- Zustände nur bei Änderung melden.
- Plugin-Aktionen (admin): `status` (verbunden, Anzahl Geräte, letzter
  Fehler mit Klartext, letzte erfolgreiche Abfrage) und `refresh`.

## Tests (Pflicht, ohne echte Cloud)

1. Signatur: Doku-Testvektor; Geschäftsaufruf mit access_token; Query
   sortiert; leerer Body = sha256("").
2. Token: holen, proaktiv erneuern, `1010` → neu holen und genau ein
   Wiederholungsversuch; Abo-abgelaufen-Code → Klartext im Status, keine
   Endlosschleife.
3. Mapping: Licht (Helligkeit mit min 10/max 1000 → %, Farbtemperatur,
   Farbe), Mehrfachsteckdose `switch_1..3` + `cur_power` mit scale 1,
   Rollladen, Temperatur-/Feuchtesensor mit scale, Tür-, Bewegungs-,
   Wassermelder, generische DPs (bool/int/enum schreibbar und lesbar),
   Json-DP als Diagnose.
4. Befehle: Rückrechnung mit scale und Begrenzung, Rollladen-Steuerung,
   Enum-Auswahl, Fehlercode 2008 → Befehlsfehler.
5. Offline → unavailable; Status in 20er-Blöcken.
6. Konfiguration: Pflichtfelder, Region, Secret nie in Logs/Fehlern;
   `local_key` nie gemeldet.
7. Manifest/Dateien wie `plugin_files_test.go` bei Hue.

## Lieferumfang

`main.go`, `client.go` (Signatur, Token, Aufrufe), `mapping.go`,
`commands.go`, `poll.go`/`bridge.go`, Tests, `plugin/plugin.yaml` (id `tuya`,
Name „Tuya“, Version 0.1.0, protocol 1, executable `plugin-tuya`,
`config_schema: schema.json`, `translations: i18n`, Aktionen `status` und
`refresh` min admin), `plugin/schema.json`, `plugin/i18n/{de,en}.json`,
`Makefile`, `go.mod` (Modul `github.com/Code-Sphere-Development/HSP-Tuya`),
`go.work` wie bei Hue, `README.md` (deutsch: Einrichtung inkl. Tuya-Projekt
anlegen, App-Konto verknüpfen, Region, Hinweis auf die Verlängerung des
Cloud-Abos alle 6 Monate; Grenzen; Entwicklung).
