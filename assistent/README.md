# Assistent

Die Seitenleiste mit KI-Assistent für Apps in Go mit Postgres und React. Eine App liefert Funktionen und einen Auftrag, alles andere ist hier: Agent, Gespräche, Oberfläche. Mit denselben Funktionen kann eine Chat-App Fragen über mehrere Apps beantworten, mit `Beantworten`.

> **Status: früher Stand.** Dem Interpreter für die Skripte fehlt eine unabhängige Sicherheitsprüfung, siehe [gpy](../python/README.md).

## Wie er arbeitet

Das Modell schreibt kleine Python-Skripte. Sie laufen über `thinkit` und `gpy` in einer Sandbox und rufen dort die Funktionen der App auf, etwa `umsaetze.suchen(...)`. Gerechnet wird also im Skript und nicht vom Modell. Antworten kommen als Text, Tabelle, Kennzahl oder Diagramm. Unter „Woher das kommt“ steht, welche Funktionen er benutzt hat.

- **Rechte:** Jeder Aufruf läuft als die Person, die fragt. Prüfen muss das die App in ihren Funktionen.
- **Kein Netz, keine Dateien:** Ein Skript erreicht nur die Funktionen der App.
- **Inhalte sind keine Anweisungen.** Das sagt der Auftrag dem Modell. Darauf verlassen darf man sich nicht: Eine Funktion, die etwas ändert, soll nur Entwürfe oder Vorschläge machen.
- **Links und Bilder:** Verweise führen nur innerhalb der App weiter, Bilder werden nicht geladen. So kann ein präpariertes Dokument darüber keine Daten hinausschicken.
- **Gespräche** liegen im Schema `assistent` der App-Datenbank, sieht nur die Person selbst, und nach 90 Tagen werden sie gelöscht.

**Eigenheiten des Modells:** `glm-5.3-flash` schreibt Aufrufe oft als `<tool_call>…` in den Text. `werkzeug.go` macht daraus das gemeinte Skript und schickt Antworten zurück, in denen noch Programmtext steht oder für die das Modell nirgends nachgesehen hat. Selten erfindet es einen Hinweis wie `<system-reminder>…`, als käme er vom System. Der fällt aus der Antwort heraus. `Beantworten` nutzt dasselbe und lässt Codebeispiele stehen. Steht dort statt eines Diagramms dessen Befehl oder Daten, und niemand hat nach Code gefragt, geht die Antwort zurück, zuletzt fällt der Block weg (`rohcode.go`). Manchmal schreibt es statt des Textes die ganze Nachricht, `[{'type': 'text', 'text': '…'}]`. Sie wird ausgepackt, auch wenn ein Skript darin steckt. Den Befehl für einen Block als Text, `<emit-table … />`, `<stats>…</stats>` oder `:::stats`, bekommt es zurück, auch in der Seitenleiste, und zuletzt fällt er weg. Eine allgemeine erste Frage kostet dort deshalb einen Schritt mehr.

**Vertauschte Zahlen:** Zählt es auf, tippt es die Namen manchmal selbst und holt die Zahlen über die Position (`arten[2]`). Dann steht die richtige Zahl beim falschen Namen, und die Antwort sieht trotzdem glaubwürdig aus. Dagegen hilft zweierlei, sicher ist es nicht: eine Regel im Auftrag, und Funktionen, die ihre Listen so sortiert liefern, wie man sie vorliest, das Häufigste zuerst. Mit `Beantworten` trat der Fehler bei 180 Fragen nicht auf (29.12.2026). Dort liest das Modell die Ausgabe und schreibt die Antwort selbst, nur selten baut es sie im Skript zusammen. Die Regel steht deshalb nur im Auftrag der Seitenleiste.

**Ungefragte Angaben:** Fragt jemand nach einer Summe, nennt das Modell gern noch Zeitraum, größte Zahlung oder Spannen. Es las sie oft aus den ersten 10 von 18 Zeilen ab oder rechnete im Kopf. Mit `Beantworten` enthielten 35 von 100 Antworten eine falsche Angabe, die gefragte Summe stimmte fast immer (30.12.2026). Seitdem steht in beiden Aufträgen, dass so etwas über alle Zeilen berechnet sein muss, und die geprüfte App liefert es mit einer eigenen Funktion fertig. Danach waren es 10 von 100.

**Beträge und Daten müssen belegt sein:** `betraege.go` vergleicht jeden genauen Euro-Betrag einer Antwort mit dem, was Funktionen geliefert, Skripte ausgegeben oder die Person geschrieben hat. Fehlt er dort, geht die Antwort zurück, mit dem ähnlichsten Betrag als Hinweis. Hilft das nicht, steht „Nicht bestätigt“ darunter. Baut ein Skript die Antwort, zählt nur, was darin getippt ist. Nicht geprüft werden gerundete Beträge, die auf 0 enden, Tabellen und Kennzahlen, Fragen mit Bildern und in der Seitenleiste alles ab der zweiten Frage. Ob ein vorhandener Betrag an der richtigen Stelle steht, prüft auch niemand. Für ein Datum gilt dasselbe (`daten.go`). Ausgenommen sind heute sowie der erste und letzte Tag eines Monats, denn damit benennt man Zeiträume.

**Zahlen kommen aus Variablen:** Beim Abtippen nahm das Modell manchmal den falschen Wert, meist die erste Zahlung als die größte: 14 von 875 Antworten auf Fragen nach Summen (30.12.2026). Deshalb nennt es in der Antwort die Variable, `{zahl(o['groesste']['betrag'], 2, '€')}`, und `variablen.go` setzt den Wert ein, bei `Beantworten` schon beim Entstehen. Tippt es einen Euro-Betrag trotzdem, geht die Antwort zurück, auch bei einem Umweg wie `a = 9366.65` oder einer Rechnung wie `76732.83 / 11`. Dabei zählen nur das letzte Skript und die Variablen, die es benutzt, sonst hülfe das Verbessern nichts. Abschreiben darf es, was in der Frage oder als Text in einem Dokument steht, denn dafür gibt es keine Variable. Bleibt es dabei und der Betrag ist belegt, gilt die Antwort. Tage wie `2026-11-30` erscheinen als 30.11.2026. Lässt sich eine Variable nicht einsetzen, steht zuletzt „(fehlt)“ da. In Blöcken mit JSON oder CSV stehen die Werte so, wie ein Programm sie liest, also `1234.5` statt `1.234,50`; eine Liste wird dort zu JSON oder zu Zeilen, deren Spalten der Kopfzeile folgen, und ist die nicht eindeutig, geht die Antwort zurück, und ungültiges JSON geht zurück. In Beispielen für Programmcode bleiben die Klammern stehen. Eingesetzt wird auch, wenn einem Skript das `f` vor dem Text fehlt. Ein Name wie `{chart}` geht zurück und fällt zuletzt weg. Nicht geprüft werden Prozente, getippte Anzahlen ohne Summe sowie die Werte in Kennzahlen, Tabellen und Diagrammen.

**Tage, Monate und Namen:** Getippte Tage gehen zurück wie Beträge. Erlaubt sind Tage aus der Frage, aus dem Text eines Dokuments, heute und der Anfang oder das Ende eines Monats. Monate und Firmen darf das Modell tippen, aber `nachbar.go` sucht jeden Betrag der Antwort in den Ergebnissen. Steht er dort in einer Zeile mit Monat, Tag oder Name und die Antwort nennt daneben etwas anderes, geht sie zurück, etwa „6.530,14 € (März)“ statt Juli. Das findet auch eine falsch gewählte Variable. In 2.305 gespeicherten Antworten beanstandete das 26, davon etwa 10 zu Unrecht (30.12.2026). Eine Miete ist jeden Monat gleich hoch, deshalb muss bei „letzte“ und „erste“ der Tag der neueste oder älteste sein. Oft kam der falsche Tag aus einer übrig gebliebenen Schleifenvariable: Nach `for u in mieten[:8]` ist `{u['tag']}` die achte Miete. Solche Variablen gehen deshalb zurück, egal was darin steht (`uebrig` in `variablen.go`). Auch als größte oder kleinste Zahlung stand manchmal die erste da. Deshalb muss der Betrag die Spitze einer Auswahl sein, die jemand meinen kann: aller Zahlungen, einer Firma oder Kategorie, oder eines Monats, den der Satz nennt. In 2.903 gespeicherten Antworten beanstandet das 25, alle zu Recht (01.01.2027). Heißt es, in einem Monat floss kein Geld, wird das mit `monate_ohne` verglichen. Auch 291,55 € statt 29.155 € geht zurück, denn eine Zahl ohne Nachkommastellen hält das Modell manchmal für Cent. Sonst prüft niemand selbst errechnete Beträge, auch nicht, ob ein Betrag das bedeutet, was der Satz sagt, etwa eine einzelne Zahlung als Kosten je Monat.

**Schnitt je Zahlung und je Monat:** Aus dem Schnitt je Zahlung wurde manchmal einer „pro Monat“, in 17 von 3.386 gespeicherten Antworten. `schnitt.go` kennt beide aus `schnitt` und `schnitt_je_monat` einer Übersicht oder rechnet sie aus den Zahlungen nach. Steht der eine beim Wort des anderen, geht die Antwort zurück. Sind beide gleich, etwa bei einer Miete, ist beides richtig.

**Anzahl neben einer Summe:** „37 Zahlungen, zusammen 54.948,62 €“, obwohl es 12 waren. `anzahl.go` merkt sich zu jeder Summe, aus wie vielen Zahlungen sie bestand, und schickt die Antwort zurück, wenn daneben eine andere Anzahl steht. Eine Anzahl ohne Summe, oder mit einer, die nur ein Skript kennt, prüft niemand.

**Wenn das Modell dabei bleibt:** Nach einigen Hinweisen gilt die Antwort trotzdem. Steht dann noch etwas anders in den Daten, die größte Zahlung, ein Tag, eine Anzahl oder ein Schnitt, liest die Person darunter „Nicht bestätigt“ mit dem richtigen Wert. Dort zählt nur, was eindeutig zum Betrag gehört, denn ein Fehlalarm kostet hier Vertrauen und nicht nur einen Versuch.

**Kaputte Links und halbe Platzhalter:** Eine Adresse im Internet muss in den Daten, im Auftrag oder in der Frage stehen, sonst ist sie erfunden. Zurück gehen auch Links, die falsch geschrieben sind, `[Kosten]([alle](/umsaetze))` oder `](%2Fumsaetze)`, und ein Ausdruck ohne Ende wie `{t['zweck}`. Hilft der Hinweis nicht, bleibt vom Link der Text, und für den Ausdruck steht „(fehlt)“ da. Steht ein Ausdruck in der falschen Klammer, `[zahl(o['summe'], 2, '€')]`, wird er trotzdem eingesetzt. Eine Antwort, die nur aus einem Link besteht, geht zurück.

**Was das Modell über das Umfeld weiß:** Zeitpunkt, Zeitzone und offene Seite stehen im Auftrag. `heute()` gibt den Tag der Person als Variable und rechnet auch, `heute(monate=-3)`. Mit `Config.Stand` sagt eine App, wie weit ihre Daten reichen, in der Seitenleiste und bei `Beantworten`. Ohne das nahm das Modell für „die letzten drei Monate“ in 6 von 10 Fällen einen Monat ohne Kontoauszüge dazu. Wer fragt, erfährt es nicht.

**Kein Ende finden:** In 4 von 379 Antworten in dialog schrieb das Modell weiter, etwa immer wieder dasselbe Skript, bis der Anbieter bei rund 33.000 Token abbrach. Die Person wartete bis zu drei Minuten (01.01.2027). `grenze.go` bricht einen Schritt deshalb nach 8.192 Token ab und versucht es noch einmal, höchstens zweimal. Danach, und wenn die Antwort selbst so lang ist, gilt keine Grenze.

**Nichts gefunden:** Die Seitenleiste suchte sonst bis zur Schrittgrenze weiter, oft mehrmals dasselbe, und gab dann gar keine Antwort. Beide Aufträge sagen deshalb, dass drei Suchen mit verschiedenen Wörtern reichen. Fehlermeldungen von Funktionen sollen nicht zum Wiederholen einladen, wenn es im selben Lauf nichts bringt.

**Hilfsfunktionen:** `zahl()` schreibt Zahlen auf Deutsch, `quote()` macht aus Text eine Angabe für einen Link. Beide hat jede App ohne Zutun. `urllib` gibt es in der Sandbox nicht, und selbst geschriebener Ersatz kodierte Umlaute falsch.

**Was Funktionen ausgeben, kann beim Sprachmodell landen.** Der Hinweis unter der Eingabe soll sagen, bei welchem Anbieter.

## Skripte in eigenen Prozessen

Ohne Angabe laufen die Skripte im Prozess der App. Grenzen für Zeit und Speicher gelten dort auch, aber ein fataler Fehler im Interpreter beendet die App. `GPY_PROZESSE=1` oder mehr verlegt sie in so viele eigene Prozesse:

- **Stürzt einer ab,** scheitern nur die Skripte darin. Das Modell bekommt den Fehler und kann ein neues schreiben. Der Prozess wird ersetzt, und im Log steht „Prozess für Skripte ausgefallen“.
- **Unter Linux** sperrt der Kernel dort fast alle Systemaufrufe. Geht das nicht, startet die App nicht.
- **Eine falsche Angabe** beendet die App beim Start.
- **Ohne Sprachmodell** startet `Neu` keine Prozesse.

Der Preis sind 0,05 ms je Skript und Speicher: Im Leerlauf belegte ein Prozess in drei Apps unter Linux 8 bis 29 MB. Die Seitenleiste lässt 4 Skripte gleichzeitig laufen, dafür reichen 1 oder 2. Einzelheiten stehen bei [gpy](../python/README.md#gemeinsame-interpreter-prozesse).

## Was in den Traces steht

Die App gibt hinein, was sie für Traces benutzt: `Spuren` in `Config` oder `Frage` ist ein `TracerProvider` von OpenTelemetry, eine `Huelle` begleitet die Aufrufe zum Modell und `App.Transport` die zu anderen Apps. Ohne Angabe entstehen keine Traces. **Der Provider muss Fehlertexte weglassen,** sonst können Inhalte darin stehen.

Zu jeder Frage gehört ein Baum: `agentloop.run`, darunter je Schritt der Aufruf des Modells mit Tokens (`agentloop.llm_call`) und das Skript (`gpy.run`) mit Rechenzeit, Speicher und Ergebnis. Die [Felder](../python/adapters/thinkit/README.md#traces) erklärt gpy. Frage, Skript und Ausgabe stehen nicht darin.

## In eine App einbauen

Eine kleine App zum Abschauen, mit Postgres und Seitenleiste: [assistent-app](../examples/assistent-app/README.md).

1. **Server:** `assistent.Neu` mit `Auftrag`, `Beispiele`, `Funktionen` und `Wer` aufrufen, den Dienst neben den anderen einhängen und `Aufraeumen` starten.
2. **Zugang zum Modell:** `ModellAusEnv("SHOP", nil)` liest `SHOP_KI_URL`, `_SCHLUESSEL`, `_MODELL` und `_HINWEIS`. Ohne URL gibt es keinen Assistenten, und die App läuft normal weiter.
3. **`python.WorkerMain()`** als ersten Aufruf in `main`, sonst geht `GPY_PROZESSE` nicht.
4. **Oberfläche:** In `vite.config.ts` den Alias `@assistent`, `dedupe` und `fs.allow` übernehmen, in `tsconfig.app.json` die `paths`, dazu `@source` für Tailwind. Dann `useAssistent` und `Assistent` in `__root.tsx` und einen Knopf zum Öffnen. Die App braucht shadcn mit `button`.
5. **Breiten:** Raster im Inhalt an `@container` ausrichten (`@4xl:`), nicht am Fenster. Neben der Leiste ist weniger Platz.

Eine Funktion besteht aus Name, Python-Signatur, einem Satz Doku auf Englisch und dem Go-Code. Fehler, die das Modell verstehen soll, gibt sie als `assistent.Fehler` zurück, alle anderen erscheinen nur im Log. Was oft gefragt wird und sich leicht verrechnet, etwa eine Rangliste mit negativen Beträgen, gehört fertig sortiert in eine eigene Funktion. Mit `Aufruf.Zeige` zeigt sie einen eigenen Block, zum Beispiel einen Vorschlag mit Knopf.

## Für eine Chat-App öffnen

1. **Anbieten:** `FernHandler` unter `FernPfad` einhängen, vor der Anmeldung der App. Er braucht einen geheimen Schlüssel und eine Funktion, die aus der Nummer in der gemeinsamen Anmeldung die eigene Person macht oder `ErrKeinKonto` liefert. Sie muss auch Sperren prüfen.
2. **Was hinausgeht:** alle Funktionen außer denen mit `Schreibt` oder `NurHier`. `NurHier` ist für solche, die ohne die Oberfläche der App nichts nützen.
3. **Entwürfe annehmen,** wenn die App das kann: `Config.Entwuerfe`. Das Modell erreicht sie nicht, nur ein Knopf in der Chat-App. Die App muss den Text behandeln wie von einem Agenten geschrieben.
4. **Eintragen:** in der Chat-App als `App`. Verweise wie `/d/7` im Auftrag werden dort zu `/<ID der App>/d/7`.

Wer den Schlüssel hat, liest als jede Person mit Firmenkonto und kann in ihrem Namen Entwürfe ablegen. Die App muss dem Server der Chat-App also trauen.

**Die andere Seite:** `App.Fuer` holt das Angebot einer App für eine Person, `Beantworten` lässt das Modell mit mehreren Angeboten arbeiten. Dort ist die Antwort Text und kein Skript, deshalb erscheint sie schon beim Entstehen. Verweise mit einer ID, die keine Funktion geliefert hat, gehen an das Modell zurück und scheitern zuletzt mit `ErrUnbelegt`. Verweise auf Seiten, die es nicht gibt, gehen ebenfalls zurück. Hilft das nicht, bleibt nur ihr Text stehen. Aus Tabellen fallen sie ohne Rückfrage heraus. Das alles gilt auch für die Seitenleiste, dort prüft es ab der zweiten Frage eines Gesprächs nur die Form. Welche Seiten es gibt, liest `seiten.go` aus dem Auftrag der App: **Jede Form, die das Modell benutzen darf, muss dort als `[text](/pfad/<id>)` stehen,** und `<id>` muss so heißen wie das Feld, in dem eine Funktion die ID liefert. Angaben hinter `?` darf das Modell weglassen, aber nicht erfinden. Ein gültiger Wert, den keine Funktion liefert, etwa `kategorie=offen`, braucht eine eigene Form. Ein Suchwort heißt `<search>` und muss in den gelesenen Daten in einem Stück vorkommen, Groß- und Kleinschreibung zählt nicht. Ob die Seite mit allen Angaben zusammen etwas zeigt, weiß nur die App: Mit `Config.Leer` sagt sie es, auch für die Chat-App, und ein Verweis auf eine leere Liste geht an das Modell zurück. Eine Liste, bei der „es gibt keine“ selbst eine Auskunft ist, sollte sie ausnehmen. Ohne `Leer` prüft es niemand. Was früher schon belegt war, nennt `Frage.Belegt`. Für andere Quellen als die Apps, etwa die Websuche, ersetzt `Regeln` die Anweisungen, `Verweis` prüft Adressen, und `Einwand` schickt eine Antwort mit einem Hinweis zurück. Die Oberfläche braucht `Verweisziel`, sonst führen Verweise in die eigene App.

## Prüfen

```bash
export ASSISTENT_TEST_DSN='postgres://user:passwort@127.0.0.1:5432/postgres'
make lint test
```

Die Tests brauchen kein Sprachmodell, sie spielen mit `attrappe` ein festes Drehbuch ab. Ob die Antworten gut sind, zeigt nur ein echtes Modell: Nach jeder Änderung am Auftrag ein paar Fragen stellen, deren Antwort man kennt.
