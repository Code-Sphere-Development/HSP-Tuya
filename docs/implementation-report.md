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

## Review fixes
Vorbild war HSP-Petlibro (Anmeldung ohne Sperre, Tickets, Epochen, Fehler je Quelle).
- **Token ohne Sperre:** `client.mu` ist ein RWMutex und wird nie über Netzwerkzugriffe gehalten; Token-Anfragen laufen über `tokSem` (wartende beachten den Context); `connected()` wartet nie. Test: Status antwortet, während eine Token-Anfrage hängt.
- **Health je Quelle:** Fehler pro Quelle (Geräteliste, Status, je Gerät/Spezifikation), nach Erfolg der Quelle gelöscht, bei entfernten Geräten vergessen, in `begin`/`unconfigure` zurückgesetzt; `last_success` auch nach der Geräteliste.
- **Tickets:** Jeder Zyklus nimmt vor der Anfrage geräteübergreifend zählende Tickets; `update` verwirft ältere Ergebnisse als den letzten Befehl/Lesevorgang. Zusätzlich gilt nach einem Befehl 3 s Schonfrist: die Befehlswerte werden sofort gemeldet und überdecken veralteten Cloud-Status (Tuya liefert direkt nach Befehlen oft den alten Stand).
- **Epochen:** Befehl und Zyklus binden die Epoche beim Start (Befehl zusammen mit `cl` unter `h.mu`); `run` bekommt die Konfiguration übergeben; `begin` und `unconfigure` erhöhen die Epoche. Veraltete Lesevorgänge, Befehle, Geräte-Listen und Health-Einträge werden verworfen.
- **Binary** `HSP-Tuya` aus dem Repo entfernt (`git rm --cached`, `.gitignore`); die Historie (Commit 68b7d2a) ist nicht umgeschrieben.
- **Kleinere Punkte:** uid bleibt bei Erneuerung ohne uid; Mindestlaufzeit 5 min bei fehlendem `expire_time`; keine Weiterleitungen (`ErrUseLastResponse`); fehlgeschlagenes Nachlesen nach Befehl macht das Gerät nicht unavailable; Batch-/Netzfehler und Rate-Limit lassen den Zustand stehen, erst 3 Fehlschläge in Folge markieren unavailable (Reason `cloud_error`); in der Batch-Antwort fehlende Geräte zählen als Fehlschlag; DP mit Namen `light`/`cover`/`climate` wird als `dp_<code>` behalten; Rohwert ohne Grenzen gegen Überlauf geschützt (`invalid_args`); Tests ohne Sleeps (Rundenzähler `h.cycles`).
- **Nachkorrekturen:** Ein zweiter Befehl innerhalb der Schonfrist führt die Werte des ersten weiter und verlängert die Frist. Rate-Limit (1199/1110) zählt nicht zur 3-Fehler-Schwelle (Zustand bleibt). `begin`/`unconfigure`: erst neue Epoche, dann Health-Reset. Token-Laufzeit auf 5 min bis 30 Tage begrenzt (auch winzige/riesige `expire_time`). Capability-Schlüssel eindeutig über alle Funktionen (`dp_<code>`, bei Kollision mit Nummer). Nicht umgesetzt: stabile Schlüsselzuteilung für DPs, die nur im Status auftauchen (L3); die Schlüssel entstehen deterministisch aus den sortierten DP-Codes, können sich aber verschieben, wenn später ein kollidierender DP dazukommt.
- **Drosselung begrenzt:** Bei Rate-Limit behält ein Gerät seinen Zustand nur, solange der letzte erfolgreiche Lesevorgang jünger als 10 min ist; danach zählt eine gedrosselte Runde wie ein Fehlschlag (3 in Folge: unavailable, Reason `cloud_error`), ein Erfolg setzt zurück.
- **Drosselung, Nachbesserung:** Neue Geräte haben kein Frischefenster (`lastOK` null, bis ein Lesevorgang gelingt); für noch nicht abgefragte Geräte wird die Drosselung ohne neue Tickets gezählt, damit ein gleichzeitiges Nachlesen nach einem Befehl nicht verworfen wird.
