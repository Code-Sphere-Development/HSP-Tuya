# HSP-Tuya: Umsetzungsbericht

## Gebaut
Go-Plugin `tuya` (v0.1.0) nach Spezifikation: `sign.go` (Signatur), `client.go` (Token holen/erneuern 60 s vor Ablauf, 1010/1011/1012/1400 genau eine Wiederholung, Klartext-Fehler), `api.go` (Geräteliste, Spezifikationen, Batch-Status je 20, Einzelstatus, Befehle), `dp.go` (tolerantes Parsen, scale/step/min/max), `mapping.go` (Licht, Schalter, Rollladen, Klima, bekannte Sensoren, generische Abbildung, Diagnose), `commands.go`, `bridge.go`, `poll.go`, `actions.go` (`status`, `refresh`, admin), `main.go`, `config.go`, Manifest/Schema/i18n, Makefile, README.

## Entscheidungen
- Befehlsnamen aus dem Kern-Vertrag: `set_mode` und `set_target_temperature` (nicht `set_hvac_mode`/`set_temperature` aus der Spec); Farbe `set_color` mit `rgb` "#rrggbb", `set_color_temp` mit `kelvin`.
- Helligkeit linear zwischen min und max (min 10/max 1000: 10 = 0 %, 1000 = 100 %); `set_brightness` 0 schaltet aus, >0 schaltet ein. Farbtemperatur linear warm (min) bis kalt (max) auf 2700-6500 K.
- `colour_data` wird als JSON-Text gesendet (`{"h","s","v"}`); s/v-Maximum aus der Spezifikation, sonst 1000 (`_v2`) bzw. 255. Gemeldete Farbe ist H/S bei vollem Wert; die Helligkeit im Farbmodus ist v.
- Licht nur, wenn `switch_led` laut Spezifikation schreibbar ist; ohne lesbare Spezifikationen wird das Gerät aus dem Status typisiert (nur lesend) und die Spezifikation bei der nächsten Geräteliste erneut gelesen.
- Thermostat nur bei Kategorie `wk`/`wkf` mit `temp_set`; Modi `off` + Bereich von `mode`; `off` schaltet `switch`.
- Steckdosen-Hint `outlet` bei Kategorie `cz`/`pc` oder vorhandenem `cur_power`.
- Rollladen: Position unverändert (0-100); bei nur `percent_control` öffnet/schließt der Befehl auf 100/0.
- Nach Befehlen: Einzelstatus `/status` (online bleibt wie zuletzt bekannt). Befehl an offline-Gerät: `unavailable`. Fehler 2008 -> Code `command_failed`.
- 1199/1110: laufende Runde abbrechen, nächste Runde ausgesetzt. 1004/1005 stoppen den Client nicht (Neuversuch je Intervall).
- Geräte-IP wird nicht gemeldet; Identifier ist die `uuid` (Kind serial). `local_key` hat kein Feld im Decoder.
- Sicherheitsfunde (nachträglich): Geräte-IDs, User-ID und Refresh-Token werden gegen `^[A-Za-z0-9_-]{1,128}$` geprüft (Geräteliste verwirft andere Einträge, Token mit ungültiger uid wird abgelehnt, Aufrufe mit ungültiger ID scheitern vor dem Netz), Pfadsegmente mit `url.PathEscape`. Die Query wird einmal kanonisch gebaut (Schlüssel sortiert, alle Werte, escaped, Kommas bleiben) und derselbe Text für Signatur und `RawQuery` verwendet. Tests: ungültige IDs, ungültige uid, Query auf der Leitung = signierter Text.

## Unsicherheiten
- Der Doku-Testvektor ging mit den Header-Werten der Spec auf (kein Ersatzvektor nötig).
- Richtung von `percent_control` (0 = offen oder zu) ist je Gerät verschieden; nicht umgerechnet.
- `/v1.0/devices?device_ids=` wird als Liste oder `{"devices": [...]}` akzeptiert (Form nicht verifiziert); Fixtures sind handgeschrieben.
- Kommas in `device_ids` werden unescaped gesendet und signiert (wie in der Doku); gegen die echte Cloud ungetestet.
- Echte Cloud nie angesprochen.

## Tests
`go test -race ./...` grün (Signatur inkl. Doku-Vektor, Token/Erneuerung/1010, Abo-Codes, Mapping-Tabelle über 9 Gerätefixtures, Befehle mit Skalierung/Begrenzung, Offline, 20er-Blöcke, Rate-Limit, Konfiguration, kein Leck von Secret/Token/local_key, Manifest/Schema/Texte).
