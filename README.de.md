# netio.winSftpClient

[English](README.md) · [Türkçe](README.tr.md) · **Deutsch** · [Русский](README.ru.md) · [Azərbaycanca](README.az.md)

Ein nativer Windows-Client für **SFTP, FTP und FTPS**, mit **SSH-Terminal**. Er öffnet mehrere Server gleichzeitig in Registerkarten und bietet eine Übertragungswarteschlange, einen integrierten Editor für Textdateien auf dem Server und eine automatische Ordnersynchronisierung.

![Hauptfenster](docs/images/main-de.png)

Version **1.1** · Windows 10/11, Windows Server 2016 oder neuer · eine einzige `.exe`, ohne .NET, WebView2 oder eine andere Laufzeitumgebung, die installiert werden müsste

## Funktionen

- **Protokolle**

  | Protokoll | Standardport | Hinweise |
  | --- | --- | --- |
  | SFTP | 22 | Über SSH. Kennwort oder privater OpenSSH-Schlüssel (mit oder ohne Passphrase). |
  | FTP | 21 | Unverschlüsselt: Kennwort und Dateien werden im Klartext über das Netzwerk übertragen. |
  | FTPS, explizit (AUTH TLS) | 21 | Beginnt unverschlüsselt und wechselt dann zu TLS. |
  | FTPS, implizit | 990 | TLS von Anfang an. |
  | SSH (Terminal) | 22 | Nur eine Shell in einem Konsolenfenster, keine Dateiübertragung. Kennwort oder privater OpenSSH-Schlüssel. |

- **Mehrere Sitzungen gleichzeitig.** Jede Verbindung öffnet sich in einer eigenen Registerkarte mit eigener Übertragungswarteschlange, eigenen Synchronisierungsregeln und eigenem Protokoll. Derselbe Server kann in mehreren Registerkarten geöffnet sein.
- **Dateimanager mit zwei Bereichen.** Links ist dieser Computer, rechts der Server. Sie können umbenennen, löschen, Ordner erstellen und Pfade kopieren. Unter SFTP ist außerdem `chmod` möglich.
- **Übertragungswarteschlange.** Dateien und Ordner hoch- und herunterladen, mit Fortschritt, Geschwindigkeit und Restzeit. Aufträge lassen sich abbrechen oder wiederholen. Dateien, die am Ziel bereits mit gleicher Größe vorhanden sind, können übersprungen werden; das ist praktisch, um eine abgebrochene Ordnerübertragung fortzusetzen. Änderungszeiten bleiben erhalten. Aus dem Explorer gezogene Dateien werden hochgeladen.
- **Remote-Editor.** Jede Textdatei auf dem Server bearbeiten und zurückspeichern: `.php`, `.asp`, `.aspx`, `.py`, `.go`, `.txt`, `.json`, `.xml`, `.config` und andere. Codierung und Zeilenenden bleiben erhalten. Siehe [Remote-Editor](#remote-editor).
- **Automatische Ordnersynchronisierung.** Änderungen in einem Ordner auf diesem Computer werden sofort an einen Ordner auf dem Server gesendet. Siehe [Automatische Ordnersynchronisierung](#automatische-ordnersynchronisierung).
- **SSH-Terminal.** Eine Shell auf dem Server in einem Konsolenfenster: als eigene Verbindung oder über die Schaltfläche **Terminal** einer SFTP-Verbindung, die deren Anmeldung mitbenutzt. Siehe [SSH-Terminal](#ssh-terminal).
- **Automatische Wiederverbindung.** Bricht eine Verbindung ab, versucht das Programm es nach 2 s erneut und verdoppelt die Wartezeit jedes Mal, bis höchstens 1 min. Nach einem falschen Kennwort oder einem abgelehnten Schlüssel gibt es keinen neuen Versuch.
- **Serverüberprüfung.** SSH-Hostschlüssel und nicht vertrauenswürdige FTPS-Zertifikate werden bei der ersten Verwendung bestätigt. Ändern sie sich später, erscheint eine Warnung, und die Standardantwort ist „Nein“.
- **Geschützte Einstellungen.** Kennwörter werden mit DPAPI verschlüsselt. Ein optionales Hauptkennwort verschlüsselt die gesamte Verbindungsliste. Hostnamen in den Vertrauensdateien werden als Hash gespeichert. Siehe [Sicherheit](#sicherheit).
- **Fünf Sprachen.** Türkçe, English, Deutsch, Русский und Azərbaycanca, unter *Einstellungen > Sprache*. Beim ersten Start wird die Windows-Sprache übernommen.
- **Befehlszeilenmodus** für Skripte, kompatibel mit Version 1.0.

## Screenshots

| Remote-Editor (UTF-8-Datei mit türkischem Text) | Automatische Ordnersynchronisierung |
| --- | --- |
| ![Editor](docs/images/editor.png) | ![Synchronisierung](docs/images/sync.png) |
| **Verbindungseinstellungen** | **Abfrage des Hauptkennworts** |
| ![Verbindung](docs/images/connection.png) | ![Entsperren](docs/images/unlock.png) |

**SSH-Terminal**: die Registerkarte einer SSH-Verbindung und eines ihrer Terminalfenster

![SSH-Terminal](docs/images/terminal.png)

Hauptfenster in anderen Sprachen: [English](docs/images/main-en.png) · [Türkçe](docs/images/main-tr.png) · [Русский](docs/images/main-ru.png) · [Azərbaycanca](docs/images/main-az.png)

## Erste Schritte

1. [Kompilieren](#kompilieren) Sie das Programm, oder laden Sie `netio.winSftpClient.exe` aus einem Release herunter.
2. Starten Sie es, und klicken Sie auf **Neue Verbindung...**. Wählen Sie das Protokoll, und geben Sie dann Server, Benutzer und Kennwort (oder Schlüssel) ein.
3. Doppelklicken Sie auf eine gespeicherte Verbindung, um sie in einer neuen Registerkarte zu öffnen.
4. Wählen Sie auf einer der beiden Seiten Dateien aus, und klicken Sie auf **Hochladen** oder **Herunterladen** (oder drücken Sie Enter). Mit **F4** bearbeiten Sie eine Datei auf dem Server.

| Taste | Aktion |
| --- | --- |
| Enter / Doppelklick | Ordner öffnen oder Datei auf die andere Seite übertragen |
| Backspace | Übergeordneter Ordner |
| F2 | Umbenennen |
| F4 | Ausgewählte Datei auf dem Server bearbeiten |
| F5 | Aktualisieren |
| F7 | Neuer Ordner |
| Del | Löschen (in der Übertragungsliste: abbrechen) |
| Ctrl+N | Neue Verbindung |
| Ctrl+W | Registerkarte schließen |
| Ctrl+T | Terminal für die aktive Verbindung öffnen |

## Remote-Editor

Wählen Sie im Serverbereich eine Datei aus, und drücken Sie **F4**, klicken Sie auf **Bearbeiten**, oder klicken Sie mit der rechten Maustaste darauf und wählen **Bearbeiten**. Die Datei öffnet sich in einem eigenen Fenster. Sie können mehrere Dateien gleichzeitig bearbeiten.

- **Die Codierung wird erkannt und beibehalten.** Unterstützt werden: UTF-8 (mit oder ohne BOM), UTF-16 LE/BE, Windows-1254 und ISO-8859-9 (Türkisch), Windows-1252, ISO-8859-1 und ISO-8859-15 (Westeuropäisch), Windows-1251, KOI8-R und CP866 (Kyrillisch), Windows-1250 und Windows-1257. Dateien, die kein gültiges UTF-8 sind, werden mit der Windows-Codepage gelesen (zum Beispiel Windows-1254 auf einem türkischen System). Die Datei wird in derselben Codierung gespeichert, sodass `ç ğ ı İ ö ş ü` und alle anderen Zeichen unverändert bleiben.
- **Zeilenenden werden beibehalten.** CRLF, LF und das alte Mac-CR werden unterstützt. Gemischte Zeilenenden werden in der Statusleiste gemeldet.
- **Menü „Codierung“.** *Mit anderer Codierung erneut öffnen* liest die Datei neu ein, falls die Codierung falsch erkannt wurde. *Codierung beim Speichern* konvertiert die Datei, zum Beispiel von Windows-1254 nach UTF-8. *Zeilenende* konvertiert zwischen CRLF und LF.
- **Schutzmaßnahmen.**
  - Gibt es ein Zeichen in der gewählten Codepage nicht (etwa `ə` in Windows-1254), wird das Speichern abgebrochen, und Zeile und Spalte werden angezeigt.
  - Wurde die Datei auf dem Server geändert, nachdem Sie sie geöffnet haben, werden Sie vor dem Überschreiben gefragt.
  - Lässt sich eine Datei nicht Byte für Byte decodieren und wieder codieren, warnt die Statusleiste.
  - Binärdateien und Dateien über 10 MB werden nicht geöffnet.
- **Speichern an Ort und Stelle.** Die Datei wird direkt überschrieben, sodass Berechtigungen und Besitzer auf dem Server gleich bleiben. Schlägt das Speichern fehl, bleibt Ihr Text im Fenster, und Sie können es erneut versuchen.
- **Tastenkombinationen.** Ctrl+S Speichern · Ctrl+F Suchen/Ersetzen · F3 Weitersuchen · Ctrl+G Gehe zu Zeile · Ctrl+R Vom Server neu laden · Ctrl+Z Rückgängig.

## Automatische Ordnersynchronisierung

Öffnen Sie in der Registerkarte einer Verbindung **Automatische Synchronisierung**, und klicken Sie auf **Regel hinzufügen**.

- **Lokaler Ordner**: der Ordner, der überwacht wird.
- **Serverordner**: das Ziel der Änderungen. Er wird erstellt, falls er fehlt.
- **Vollständige Spiegelung** (optional): Lokal gelöschte oder umbenannte Elemente werden auch auf dem Server gelöscht oder umbenannt.
- **Ausschlüsse**: Namensmuster, durch `;` getrennt, zum Beispiel `*.tmp; .git; node_modules`. Passt ein Ordner, wird sein gesamter Inhalt übersprungen. Temporäre Dateien von Office und Browsern werden standardmäßig übersprungen.
- **Beim Öffnen dieser Verbindung automatisch starten**: Die Regel startet, sobald die Verbindung geöffnet wird.

Beim Start vergleicht eine Regel zuerst die beiden Ordner und sendet, was auf dem Server fehlt oder abweicht. Danach überwacht sie den lokalen Ordner. Eine Änderung wird etwa eine Sekunde, nachdem die Datei geschrieben wurde, gesendet. Eine Datei, die sich ständig ändert, wird mindestens alle 10 Sekunden gesendet.

- Die Synchronisierung erfolgt **in eine Richtung**, von diesem Computer zum Server.
- Ohne vollständige Spiegelung wird auf dem Server nie etwas gelöscht.
- Bricht die Verbindung ab, werden die Änderungen gesammelt. Nach dem erneuten Verbinden werden die Ordner noch einmal verglichen, sodass nichts verloren geht.
- Dateien, die ein anderes Programm gesperrt hat, werden gesendet, sobald sie freigegeben sind.
- Ist der lokale Ordner scheinbar leer, der Serverordner aber nicht, wird nichts gelöscht. Das schützt den Server, wenn zum Beispiel ein Netzlaufwerk getrennt wurde. Eine vollständige Spiegelung kann nicht auf `/` oder den Basisordner zielen.

## SSH-Terminal

- **Zwei Wege.** Eine Verbindung vom Typ *SSH — Terminal (Befehlszeile)* öffnet gleich nach dem Verbinden eine Shell; sie hat keine Dateibereiche. Bei einer SFTP-Verbindung öffnet die Schaltfläche **Terminal** (oder *Verbindung > Terminal öffnen*, Ctrl+T) eine Shell über dieselbe SSH-Verbindung, ohne erneute Anmeldung. Eine Verbindung kann mehrere Terminals haben.
- **Ein eigenes Konsolenfenster.** Jedes Terminal ist ein Windows-Konsolenfenster im VT-Modus (virtuelles Terminal). Farben, UTF-8-Text, Ctrl+C, die Pfeiltasten und Vollbildprogramme wie `nano`, `vim` und `htop` funktionieren, und der Server erfährt jede neue Fenstergröße. Kopieren und Einfügen funktionieren wie in jedem Konsolenfenster.
- **Wenn die Shell endet**, nennt das Fenster den Grund: `exit`, den Exit-Code oder eine getrennte Verbindung. Die Eingabetaste öffnet eine neue Shell, Esc schließt das Fenster. Nach einem Verbindungsabbruch verbindet sich das Programm neu und öffnet im selben Fenster eine neue Shell.
- **Schließen.** Wird ein Terminalfenster geschlossen, endet seine Shell. Wird die Registerkarte geschlossen, schließen sich nach einer Rückfrage auch ihre Terminalfenster. Die Registerkarte einer SSH-Verbindung listet ihre Terminals auf; ein Doppelklick holt das jeweilige Fenster in den Vordergrund.

## Sicherheit

Die Einstellungen liegen in `%APPDATA%\netio.winSftpClient` (*Einstellungen > Einstellungsordner öffnen*). Einstellungen früherer Versionen (`%APPDATA%\winSftpClient`) werden beim ersten Start hierher kopiert.

| Was | Wie es geschützt ist |
| --- | --- |
| Der Ordner | Seine Berechtigungen erlauben nur Ihrem Windows-Konto und SYSTEM den Zugriff. |
| Gespeicherte Kennwörter und Passphrasen | Mit Windows **DPAPI** verschlüsselt und an Ihr Windows-Konto auf diesem Computer gebunden. Eine kopierte Datei ist anderswo nutzlos. Kennwörter werden nur gespeichert, wenn Sie das Kontrollkästchen aktivieren; andernfalls werden Sie jedes Mal gefragt, und nichts wird gespeichert. |
| Verbindungsliste (`sessions.json`) mit Servern, Benutzern und Ordnern | Standardmäßig lesbares JSON. Mit einem **Hauptkennwort** (*Einstellungen > Hauptkennwort festlegen*) wird die gesamte Datei mit **AES-256-GCM** verschlüsselt; den Schlüssel leitet **Argon2id** aus dem Kennwort ab. Das Programm fragt bei jedem Start nach dem Kennwort. |
| Vertrauenswürdige SSH-Schlüssel und FTPS-Zertifikate (`known_hosts`, `known_certs`) | Hostnamen werden **als Hash** gespeichert, wie es OpenSSH mit `HashKnownHosts` tut. |

*Einstellungen > Gespeicherte Kennwörter löschen* entfernt alle gespeicherten Kennwörter in einem Schritt. *Hilfe > Sicherheit und Datenschutz* fasst den aktuellen Zustand zusammen.

Terminalfenster sind über anonyme Pipes mit dem Programm verbunden; sie öffnen weder einen Netzwerkport noch eine Named Pipe.

Verbleibende Risiken: Schadsoftware, die unter Ihrem eigenen Windows-Konto läuft, kann alles entschlüsseln, was Sie entschlüsseln können, oder Ihre Tastatureingaben aufzeichnen. Einfaches FTP sendet das Kennwort unverschlüsselt; verwenden Sie besser SFTP oder FTPS. Ein vergessenes Hauptkennwort lässt sich nicht wiederherstellen. Das Programm kann die verschlüsselte Datei beiseitelegen und mit einer leeren Liste starten.

## Befehlszeile

Mit Parametern gestartet, arbeitet das Programm wie der Befehlszeilen-Uploader von Version 1.0 (nur SFTP), sodass vorhandene Skripte weiter funktionieren.

```bat
netio.winSftpClient-cli.exe -u deploy -s example.com:22 -l "C:\site" -r /var/www/site
```

| Parameter | Bedeutung |
| --- | --- |
| `-u` | Benutzername |
| `-p` | Kennwort. Besser weglassen: Dann wird es aus der Umgebungsvariablen `NETIO_SFTP_PASSWORD` gelesen oder ohne Anzeige abgefragt und erscheint so weder in der Prozessliste noch im Shell-Verlauf. |
| `-s` | Server, `host:port` |
| `-l` | Lokale Datei oder lokaler Ordner zum Hochladen |
| `-r` | Serverordner |
| `-hostkey` | Erwarteter Fingerabdruck des Hostschlüssels, `SHA256:...` |
| `-debug` | Ausführliche Ausgabe |
| `-version` | Version ausgeben und beenden |

**Geändert in 1.1:** Version 1.0 akzeptierte jeden Hostschlüssel. Jetzt wird der Schlüssel mit derselben Datei `known_hosts` abgeglichen, die auch die Desktop-App verwendet. Einem neuen Server wird bei der ersten Verwendung vertraut, und ein geänderter Schlüssel bricht den Upload ab. Um einen neu installierten Server zu akzeptieren, prüfen Sie seinen Fingerabdruck und übergeben ihn mit `-hostkey`.

Verwenden Sie in Skripten `netio.winSftpClient-cli.exe`: Ausgabe und Exitcode (`0` Erfolg, `1` Fehler) verhalten sich wie gewohnt. Die Desktop-`.exe` akzeptiert dieselben Parameter, aber `cmd` wartet nicht auf sie.

## Kompilieren

Erfordert Go 1.26 oder neuer.

```bat
build.bat
```

Dadurch entstehen `bin\netio.winSftpClient.exe` (Desktop-App) und `bin\netio.winSftpClient-cli.exe` (Konsolenversion desselben Programms, für Skripte). Ein einfaches `go build ./cmd/netio.winSftpClient` funktioniert ebenfalls, weil die Windows-Ressourcen (Manifest, Symbol, Versionsinformationen) als `.syso`-Datei eingecheckt sind. Führen Sie nach Änderungen an `build/app.ico`, am Manifest oder an `versioninfo.json` den Befehl `go generate ./cmd/netio.winSftpClient` aus.

Die Tests starten echte SSH/SFTP- und FTP/FTPS-Server im selben Prozess:

```bat
go test ./...
```

### Projektstruktur

```text
cmd/netio.winSftpClient/   Einstiegspunkt, Windows-Ressourcen (Manifest, Symbol, Version)
internal/ui/               Desktop-Oberfläche (lxn/walk, natives Win32)
internal/remote/           SFTP-/FTP-/FTPS-Dateisysteme, SSH-Shell, Prüfung von Hostschlüsseln und Zertifikaten
internal/transfer/         Übertragungsaufträge und Warteschlange
internal/termwin/          SSH-Terminalfenster (Konsole im VT-Modus, über Pipes mit dem Programm verbunden)
internal/syncer/           automatische Ordnersynchronisierung (ReadDirectoryChangesW)
internal/textenc/          Codierung und Zeilenenden für den Editor
internal/config/           gespeicherte Verbindungen, DPAPI, Hauptkennwort, Einstellungen
internal/i18n/             Übersetzungen (catalog_*.go) und Textextraktion
internal/cli/              Befehlszeilenmodus
internal/appinfo/          Name, Version, Einstellungsordner
build/                     Symbol und Manifest
tools/                     Symbolgenerator, Übersetzungshilfe
```

### Übersetzungen

Der türkische Text im Quellcode ist der Schlüssel der Meldung, wie bei gettext. So listen Sie die Meldungen auf, für die es noch keine deutsche Übersetzung gibt:

```bat
go run ./tools/i18n missing de
```

Tragen Sie die Übersetzungen in `internal/i18n/catalog_de.go` ein. `go test ./internal/i18n` schlägt fehl bei fehlenden oder unbenutzten Einträgen, bei abweichenden `%`-Verben und bei türkischem Oberflächentext, der nicht zur Übersetzung markiert ist.

## Einschränkungen

- PuTTY-Schlüssel (`.ppk`) werden nicht direkt gelesen. Konvertieren Sie sie in PuTTYgen mit *Conversions > Export OpenSSH key*.
- Unter FTP und FTPS können Berechtigungen weder geändert noch angezeigt werden.
- FTP verwendet nur den passiven Modus. Datenverbindungen gehen an die Adresse, mit der Sie sich verbunden haben, nicht an die vom Server angekündigte; das vermeidet NAT-Probleme.
- Lokale Dateien werden beim Löschen endgültig entfernt und nicht in den Papierkorb verschoben. Vor jedem Löschen wird nachgefragt.

## Lizenz

netio.winSftpClient steht unter der [Apache License 2.0 mit der Commons Clause](LICENSE).

- Sie dürfen das Programm kostenlos nutzen, kopieren und ändern, auch innerhalb eines Unternehmens.
- Das Recht zum Verkauf ist nicht enthalten. Wer die Software selbst oder ein kostenpflichtiges Produkt bzw. eine kostenpflichtige Dienstleistung verkaufen möchte, deren Wert ganz oder überwiegend auf ihr beruht (einschließlich bezahltem Hosting oder Support), benötigt eine gesonderte Genehmigung des Autors. Kontakt: <https://alptekin.sunnetci.net>

Verbindlich ist der Lizenztext; diese Zusammenfassung dient nur der Orientierung. Vom Programm verwendete Bibliotheken Dritter unterliegen ihren eigenen Lizenzen.

---

© 2026 Alptekin Sünnetci · <https://alptekin.sunnetci.net>
