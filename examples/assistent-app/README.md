# Beispiel: App mit Assistent

Ein kleines Auftragsbuch mit Postgres und KI-Assistent in der Seitenleiste. Es ist als Vorlage gedacht, um den Assistenten in eine eigene App einzubauen. Was er kann und wie er arbeitet, steht beim [Assistenten](../../assistent/README.md).

## Starten

Braucht Go 1.27, Node, pnpm und eine leere Datenbank in Postgres.

```bash
(cd web && pnpm install && pnpm build)
DATABASE_URL='postgres://user:passwort@127.0.0.1:5432/beispiel' go run .
```

Die Adresse steht danach in der Ausgabe. Melde dich als Anna an, öffne den Assistenten und frag nach den größten Kunden. Danach dasselbe als Ben: Er sieht andere Aufträge und andere Gespräche.

**Ohne Sprachmodell** antwortet ein fester Ersatz auf jede Frage mit derselben Auswertung. Alles andere ist echt. Mit einem Modell, das die Schnittstelle von OpenAI spricht:

```bash
export BEISPIEL_KI_URL=https://... BEISPIEL_KI_SCHLUESSEL=... BEISPIEL_KI_MODELL=...
```

## Was wo steht

| Datei | Inhalt |
|---|---|
| [assistent.go](assistent.go) | was der Assistent kann: zwei Funktionen und die Beschreibung der App für das Modell |
| [auftraege.go](auftraege.go) | alle Zugriffe auf die Daten, jeder auf die Person beschränkt |
| [anmeldung.go](anmeldung.go) | **gespielte Anmeldung ohne Passwort**, in einer echten App zu ersetzen |
| [ohnemodell.go](ohnemodell.go) | der Ersatz für das Sprachmodell |
| [server.go](server.go) | Schnittstelle und Seiten |
| [web/src/main.tsx](web/src/main.tsx) | Oberfläche mit Seitenleiste |
| [web/src/vorschlag.tsx](web/src/vorschlag.tsx) | ein eigener Block: Vorschlag mit Knopf |

## Worauf es ankommt

- **Ein Weg zu den Daten.** Oberfläche und Assistent benutzen dieselben Funktionen. Die Person kommt aus der Sitzung, nie aus einem Argument: Was das Modell schreibt, kann sie nicht ändern.
- **Das Modell ändert nichts.** Es schlägt vor, und die Person drückt den Knopf. Der Knopf ruft die normale Schnittstelle auf, und die prüft die Rechte noch einmal. Die Funktion meldet dem Modell, dass noch nichts geändert ist. Ohne diese Rückgabe schreibt es leicht, die Änderung sei erledigt.
- **Fehler für das Modell** sind `assistent.Fehler`. Alle anderen stehen nur im Log, denn sie können Interna enthalten.
- **Daten gehen an das Sprachmodell,** soweit ein Skript sie ausgibt. Vor dem Einsatz klären, ob das mit dem Anbieter erlaubt ist.
- **Der Interpreter** ist noch nicht unabhängig auf Sicherheit geprüft. Mit `GPY_PROZESSE=2` laufen die Skripte in eigenen Prozessen, unter Linux zusätzlich ohne fast alle Systemaufrufe.

Zum Übernehmen in eine eigene App genügen `assistent.go`, die Zeilen zum Dienst in `server.go`, `python.WorkerMain()` in `main` und in der Oberfläche `useAssistent` und `Assistent`. In `vite.config.ts`, `tsconfig.json` und `index.css` steht, wie man die Seitenleiste einbindet. Sie liegt im Ordner `assistent/web` und braucht einen Button von shadcn und die Farben `bad` und `primary-bg`.

## Testen

```bash
BEISPIEL_TEST_DSN='postgres://user:passwort@127.0.0.1:5432/postgres' go test ./...
```

Die Tests legen eigene Datenbanken an und löschen sie wieder. Ohne die Angabe werden sie übersprungen. Ein Sprachmodell brauchen sie nicht.
