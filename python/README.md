# gpy

*A sandboxed Python interpreter in pure Go for scripts written by AI agents: no cgo, no file or network access, limits per run. Early stage, not independently reviewed for security. The documentation is in German.*

Ein Python-Interpreter in reinem Go. Er führt Skripte von KI-Agenten in einer Sandbox aus, als Bibliothek in einer Go-Anwendung oder auf der Kommandozeile.

- **Kein Zugriff nach außen:** keine Dateien, kein Netzwerk, keine Umgebungsvariablen. Skripte erreichen nur die Funktionen, die die Anwendung bereitstellt.
- **Limits pro Lauf:** Speicher, Schritte, Rechenzeit, Gesamtzeit, Rekursion, Ausgabe und Host-Aufrufe
- **Prüfung vor dem Start:** Lint und Typen
- **Pool:** Worker-Prozesse, Grenzen pro Mandant, faire Warteschlange, Sitzungen
- **Ein Binary:** ausführen, prüfen, kompilieren und testen

> **Status: früher Stand.** Der Pool führt Skripte in getrennten Worker-Prozessen aus. Ein Absturz des Interpreters trifft dann nur den einen Lauf. `Program.Run` läuft dagegen im Prozess der Anwendung und ist nur für vertrauenswürdige Skripte gedacht. Unter Linux sperrt ein seccomp-Filter dem Worker Dateien, Netzwerk und neue Prozesse. Vor dem Einsatz mit fremdem Code mehrerer Mandanten fehlt noch eine unabhängige Sicherheitsprüfung. Details im [Fachkonzept](docs/fachkonzept.md).

## Kommandozeile

```bash
go install github.com/mind-vm/thinkit/python/cmd/gpy@latest

gpy run script.py --input name=Anna --max-memory 64MB --stats
gpy check script.py            # auch --json und --strict
gpy build script.py            # erzeugt script.gpyc mit allen lokalen Modulen
gpy test ./tests               # führt test_*-Funktionen aus, jede in eigener Sandbox
```

Exit-Codes: 0 in Ordnung, 1 Skriptfehler, 2 Prüf- oder Syntaxfehler, 3 Limit erreicht.

## In einer Go-Anwendung

```go
host := python.NewHost()
host.Func("def list_tasks(done: bool | None = None) -> list[dict]", app.ListTasks)
host.Func("def create_task(title: str) -> int", app.CreateTask)

if findings := python.Check("script.py", src, python.CheckOptions{Host: host}); len(findings) > 0 {
    // an den Agenten zurückgeben
}

prog, err := python.Compile("script.py", src, python.CompileOptions{Host: host})
res, err := prog.Run(ctx, python.RunOptions{
    Host:   host,
    Inputs: map[string]any{"project": 42},
    Limits: python.Limits{Memory: 32 << 20, ExecTime: time.Second},
})
// res.Value, res.Output, res.HostCalls, res.Usage
```

- `app.ListTasks` ist eine normale Go-Funktion, zum Beispiel `func(ctx context.Context, done *bool) ([]Task, error)`. Structs werden über ihre `json`-Namen zu Dicts.
- Den Mandanten legt die Anwendung in den `context`. Er darf nie aus einem Argument des Skripts kommen.
- Ein `Program` ist unveränderlich und darf gleichzeitig in vielen Goroutinen laufen. Jeder Lauf bekommt eine neue Sandbox.
- `res` ist auch bei Fehlern gefüllt. So ist sichtbar, welche Host-Funktionen schon gelaufen sind.
- **`Timeout` knapp setzen**, wenn fremde Skripte laufen. `ExecTime` und `Steps` zählen erst ab der Ausführung. Prüfen und Übersetzen begrenzt nur `Timeout`, ohne Angabe eine Minute. Ein bösartiges Skript kam dort auf rund 3 Sekunden Rechenzeit. Auch Aufrufe der Anwendung zählen zum `Timeout`.
- Fehlertexte von Host-Funktionen sieht das Skript. Sie dürfen keine internen Details enthalten.
- `.gpyc`-Dateien nur laden, wenn sie selbst erzeugt wurden. Die Prüfsumme schützt nicht vor Manipulation.

## Pool für viele Mandanten

```go
func main() {
    python.WorkerMain() // muss der erste Aufruf in main sein

    pool, err := python.NewPool(python.PoolConfig{
        MaxConcurrent:    8,
        MemoryBudget:     512 << 20,     // Summe der Speicherlimits aller Läufe
        TenantConcurrent: 2,
        TenantSteps:      2_000_000_000, // pro Minute
    })
    // ...
    defer pool.Close(shutdownCtx)

    res, err := pool.Run(ctx, python.Job{
        Tenant: tenantID, Name: "script.py", Source: src, Check: true,
        RunOptions: python.RunOptions{Host: host},
    })
}
```

- Die Worker sind dasselbe Programm, das sich selbst noch einmal startet. `WorkerMain` erkennt das und kehrt im Worker nie zurück. Davor darf nichts anderes passieren.
- Host-Funktionen laufen weiterhin direkt in der Anwendung. Der Worker schickt nur Name und Argumente über eine Pipe.
- Der Pool startet, überwacht und ersetzt die Worker. Nach `Close` ist keiner mehr übrig. Stirbt die Anwendung ohne `Close`, beenden sich die Worker selbst.
- Fremde Skripte als `Source` mit `Check: true` übergeben, nicht als `Program`. Dann lesen und prüfen erst die Worker sie.
- Ohne Angabe bekommt ein Mandant höchstens die Hälfte der Plätze und des Speichers für Sitzungen. Negative Werte heben das auf. Für den leeren Namen gilt es nicht.
- `MaxRuns: 1` gibt jedem Lauf einen neuen Prozess. Das kostet rund 5 ms pro Lauf, ein wiederverwendeter Worker rund 0,03 ms (gemessen auf einem Mac).
- `pool.Session` öffnet eine Sitzung, deren Variablen zwischen Läufen erhalten bleiben. Jede Sitzung hat einen eigenen Prozess. Ein erreichtes Limit beendet sie.
- `Keep` und `Vars` geben Variablen von einem Skript an das nächste weiter, ohne einen Prozess zu belegen (siehe unten).
- Eigene Fehler: `ErrBusy`, `ErrClosed`, `ErrSessionLost`, `*QuotaError`, `*CheckError`, `*WorkerError`
- `pool.Stats()` und `PoolConfig.OnRun` liefern Messwerte für das Monitoring.
- In Tests gehört `python.WorkerMain()` in `TestMain`.

### Variablen zwischen Skripten erhalten

Modelle schreiben Skripte wie in einem Notebook und erwarten, dass Variablen aus dem vorigen Skript noch da sind:

```go
var vars []byte // je Agent, darf auch in einer Datenbank liegen
for _, src := range scripts {
    res, err := pool.Run(ctx, python.Job{Name: "script.py", Source: src, Check: true,
        RunOptions: python.RunOptions{Host: host, Keep: true, Vars: vars}})
    vars = res.Vars // immer übernehmen, auch bei Fehlern
}
```

- **Bleibt erhalten:** Zahlen, Texte, Listen, Tupel, Sets, Dicts, `Counter`, `defaultdict`, `deque`, Datumswerte, `Decimal` und Importe, jeweils mit genauem Typ. Zeigen zwei Namen auf dieselbe Liste, ist es danach auch noch dieselbe.
- **Geht verloren:** eigene Funktionen und Klassen, deren Objekte, Generatoren und Variablen über `Limits.Exchange` (8 MB). Benutzt ein späteres Skript so einen Namen, nennt die Prüfung den Grund.
- **Nach einem Fehler:** Eine Python-Ausnahme behält den Stand bis dahin. Nach einem Limit, Abbruch oder Prüffehler gilt der Stand vor dem Skript.
- **Speichern:** Nur eigene, unveränderte Daten laden. Beschädigte oder von einer unpassenden gpy-Version stammende Daten ergeben `ErrVars`, dann ohne Variablen neu beginnen.

| | `Keep` und `Vars` | `pool.Session` |
|---|---|---|
| Belegt zwischen den Skripten | nur die gespeicherten Bytes | einen Prozess und sein Speicherbudget |
| Funktionen und Klassen | nein | ja |
| Übersteht Limits und Neustarts | ja | nein |

Für Notebooks, in denen Zellen voneinander abhängen:

- `python.Names` sagt, welche globalen Namen ein Skript setzt und benutzt, ohne es auszuführen.
- `python.MergeVars` stellt aus den Variablen mehrerer Skripte die zusammen, die das nächste braucht.
- Skripte, die nur Funktionen, Klassen und Importe enthalten (`Definitions`), stellt man den abhängigen voran.

### Worker-Prozess oder im Prozess?

Beides nutzt dieselbe API, dieselben Limits und dieselbe Warteschlange. Umgeschaltet wird nur mit `PoolConfig.Isolation`.

| | `WorkerProcess` (Vorgabe) | `InProcess` |
|---|---|---|
| Gedacht für | Server mit vielen Mandanten | Desktop-App für eine Person, eigene Skripte |
| Fataler Fehler im Interpreter | trifft nur einen Lauf | beendet die ganze App |
| Kosten pro Lauf | rund 0,03 ms | rund 0,005 ms |
| Sperren durch den Kernel | ja, unter Linux | nein |
| `WorkerMain` nötig | ja | nein |

Auch im Prozess haben Skripte keinen Zugriff auf Dateien oder Netzwerk, und Speicher- und Zeitlimits greifen. Müll, den Go noch nicht aufgeräumt hat, kommt zum Limit hinzu: `GOMEMLIMIT` für die App setzen. Worker funktionieren ebenso in Desktop-Apps, wenn ein Absturz die App nie mitreißen darf. Unter Windows sind sie noch nicht getestet.

```go
pool, err := python.NewPool(python.PoolConfig{
    Isolation:     python.InProcess,
    MaxConcurrent: 4,    // so viele Jobs gleichzeitig
    Queue:         1000, // die übrigen warten
    TenantQueue:   1000, // nur ein Nutzer, also keine kleinere Grenze
})
```

### Gemeinsame Interpreter-Prozesse

`Processes` holt die Skripte eines `InProcess`-Pools aus der App heraus. In jedem dieser Prozesse laufen viele Skripte gleichzeitig:

```go
python.WorkerMain() // auch hier der erste Aufruf in main

pool, err := python.NewPool(python.PoolConfig{
    Isolation: python.InProcess,
    Processes: 2, // 0: in der App, wie ohne die Angabe
})
```

| | `Processes: 0` (Vorgabe) | `Processes: 2` | `WorkerProcess` |
|---|---|---|---|
| Fataler Fehler im Interpreter | beendet die App | beendet die Skripte in einem der beiden Prozesse | trifft ein Skript |
| Speicher für 50 leere Skripte | rund 20 MB in der App | rund 10 MB und 6 MB je Prozess | rund 390 MB |
| Kosten pro Lauf | rund 0,006 ms | rund 0,05 ms | rund 0,04 ms |
| Sperren durch den Kernel (Linux) | nein | ja | ja |

- **Nach einem Absturz** startet der Pool den Prozess neu. Die betroffenen Läufe enden mit `*WorkerError`. Der Pool wiederholt sie nicht, denn sie können schon Host-Funktionen aufgerufen haben. Welche, steht in `Result.HostCalls`.
- **Verdächtige Skripte:** Jedes Skript, das bei einem Absturz lief, bekommt eine Stunde lang einen eigenen Prozess. Erkannt wird es am Quelltext. Ein Skript, das sich bei jedem Mal ändert, fällt nicht auf.
- **Hängt eine Operation,** endet nur dieses Skript mit seinem Limit. Der Prozess bekommt keine neuen mehr und endet, wenn die übrigen fertig sind.
- **Speicher:** Überschreiten alle Skripte eines Prozesses zusammen ihre Grenzen bei Weitem, endet der ganze Prozess.
- **Sitzungen** haben immer einen eigenen Prozess.
- `Usage.CPUTime` bleibt leer, `Observe` geht nicht.

### Dateien

Von sich aus hat ein Skript keine Dateien, nur Pfade berechnen geht immer. Die Anwendung kann ein Dateisystem anmelden. Skripte benutzen es mit `open()`, `os`, `os.path` und `pathlib` wie gewohnt:

```go
files, err := python.NewMemFS(map[string]string{"daten/a.csv": "n,v\n"})
host := python.NewHost()
err = host.Files(files, "/projekt") // was os.getcwd() zeigt
```

- **`MemFS`** liegt im Speicher und begrenzt seine Größe selbst (`MaxBytes`). Für alles andere gibt es die Schnittstelle `python.FileSystem` mit sieben Methoden. gpy selbst fasst die Platte nie an.
- **Namen** kommen bereinigt und relativ zur Wurzel an. Was hinausführt, lehnt gpy mit `PermissionError` ab.
- **Jeder Zugriff** zählt als Aufruf einer Host-Funktion, `Limits.Exchange` begrenzt die Größe einer Datei.
- **Geschrieben** wird beim Schließen oder `flush()`. Vergisst ein Skript das, geschieht es vor dem nächsten Aufruf einer Host-Funktion und am Ende.
- **Es fehlen** Links, Rechte, `shutil`, `glob` und `tempfile`. `errno` hat die Werte von Linux.

### Betrieb in Docker

- **Leeres Image:** gpy läuft in `FROM scratch`, nur mit dem Go-Binary. Das [Dockerfile](Dockerfile) zeigt es für die Kommandozeile (rund 9 MB). Braucht die App HTTPS nach außen, müssen CA-Zertifikate mit ins Image.
- **Sperren verlangen:** `RequireSeccomp: true` setzen. Dann startet der Pool nicht, wenn der Filter fehlt. Er braucht Linux auf amd64 oder arm64, aber keine Sonderrechte.
- **Container einschränken:** `--read-only --cap-drop ALL --security-opt no-new-privileges --user 65534`
- **CPU:** `MaxConcurrent` nicht über die CPU-Zahl des Containers setzen. Im Lasttest mit 2 CPUs reagierte die App bei 4 parallelen Läufen bis zu 49 ms verspätet (p99), bei 2 Läufen rund 3 ms.
- **Speicher:** Für die Worker das Doppelte von `MemoryBudget` einplanen, dazu den Bedarf der App. Gemessen: 8 Läufe an der Grenze von je 64 MB belegten zusammen 1.008 MB.
- **Speichermangel:** Der Kernel beendet zuerst Worker, nicht die App.
- **Monitoring:** Die Worker heißen in Prozesslisten `gpy-worker`. Werte pro Mandant liefern `OnRun` und `pool.Stats()`.
- **Traces:** Mit dem Adapter für thinkit entsteht je Skript der Span `gpy.run` und je Aufruf der Anwendung `gpy.call`, siehe [dort](adapters/thinkit/README.md#traces).

### Ablauf als Diagramm

Das Paket `flow` macht aus einem Skript ein Diagramm: Schritte, Filter, Verzweigungen, Schleifen und die Aufrufe der Anwendung. Es entsteht aus dem Syntaxbaum und zeigt deshalb genau das, was der Code tut. Bedingungen stehen in Worten da, auf Deutsch oder Englisch.

```go
g, err := flow.Of("skript.py", src, flow.Options{
	Words: &flow.German,
	Calls: map[string]flow.Call{"tasks.add": {Kind: flow.Act, Label: "Aufgabe anlegen"}},
})
```

- Mit `Count: true` in `CompileOptions` oder `Job` zählt der Lauf, wie oft jede Stelle erreicht wurde. `g.SetCounts(res.Counts)` trägt das ein: „3 von 12 Zeilen“, „ja 2, nein 1“. So fällt ein falscher Filter auch jemandem auf, der kein Python liest. Ohne `Count` kostet das nichts.
- Funktionen des Skripts stehen als eigene Abläufe daneben. Die Wege durch eine Verzweigung sind nur genau, wenn keine Bedingung mit einem Fehler abbrach.
- Das Paket ordnet die Knoten nicht an. Das macht ein Editor für Graphen, zum Beispiel [Flowit](https://github.com/mind-vm/flowit).

## Sprachumfang

Unterstützt werden Funktionen, Closures, Klassen mit Mehrfachvererbung, Generatoren, Comprehensions, `match`, `with`, Dekoratoren, f-Strings und lokale Module. Eigene Klassen können von `dict`, `list`, `str`, `int` und anderen eingebauten Typen erben. `typing.Protocol` und die Protokolle über Methoden wie `__iter__` oder `__len__` funktionieren wie in CPython.

Module: `abc`, `base64`, `bisect`, `collections`, `contextlib` (Auszug), `copy`, `csv`, `dataclasses`, `datetime`, `decimal`, `enum`, `fractions`, `functools`, `hashlib`, `heapq`, `html`, `io` (`StringIO` und `BytesIO`), `itertools`, `json`, `math`, `operator`, `os` und `os.path` (Auszug), `pathlib`, `random`, `re`, `statistics`, `string`, `sys` (Auszug), `textwrap`, `time`, `types`, `typing`, `zoneinfo`

**Bewusst nicht enthalten:** `async`/`await`, `eval`/`exec`, Threads, Prozesse, Umgebungsvariablen, Netz, PyPI-Pakete

**Wichtige Abweichungen von CPython**

- Es fehlen `uuid`, komplexe Zahlen, `memoryview`, Metaklassen und reguläre Ausdrücke auf Bytes.
- `decimal` verhält sich wie in CPython, auch bei Rundung und Signalen. Ausnahmen sind seltene Fälle von `**` mit extremem Unterlauf. Werte vom Typ `Decimal` kommen in der Anwendung als Text an, damit keine Stelle verloren geht.
- `csv.Sniffer` arbeitet einfacher als in CPython.
- `random` liefert bei gleichem Startwert andere Zahlen als CPython.
- Mengen behalten die Reihenfolge des Einfügens.
- Ganzzahlen sind auf rund eine Million Bit begrenzt.
- `x ** y` mit Kommazahlen kann in der letzten Stelle abweichen.
- Annotationen einer Klasse stehen zur Laufzeit nur als Text bereit.
- `time.sleep` wartet nur, wenn die Anwendung es erlaubt.
- Die Zeitzone der Sandbox ist UTC.

## Entwicklung

Es gibt keine CI auf GitHub. Vor jedem Push laufen die Prüfungen lokal:

```bash
make          # listet alle Ziele
make ci       # alles, rund 4 Minuten, braucht Docker
make quick    # rund 20 Sekunden, ohne Docker, Race-Prüfung und Fuzzing
```

`make amd64` startet virtuelle Maschinen mit einem echten amd64-Kernel, auch auf einem Mac mit ARM-Prozessor. Nur so lässt sich der seccomp-Filter dort prüfen. Zeitgrenzen in den Tests sind darin verlängert, weil der Prozessor nachgebildet wird.

Vergleich mit der Testsammlung von Monty (MIT-Lizenz, nicht im Repo):

```bash
git clone --depth 1 https://github.com/pydantic/monty /tmp/monty
GPY_CORPUS=/tmp/monty/crates/monty/test_cases go test -run Corpus -v .
```

| Paket | Aufgabe |
|---|---|
| `gpy` | öffentliche API |
| `cmd/gpy` | Kommandozeile |
| `syntax` | Lexer, Parser, AST; öffentlich für Werkzeuge, die Skripte lesen, ohne sie auszuführen |
| `syntax/text` | schreibt Ausdrücke als Python oder in Worten, für Diagramme |
| `internal/compile` | Scope-Analyse, Compiler, Bytecode, `.gpyc` |
| `internal/vm` | VM, Limits, Speicher-Tracer, eingebaute Typen und Module |
| `internal/check` | Lint und Typprüfung |
| `adapters/thinkit` | Prototyp: Packs von thinkit in Python (eigenes Go-Modul) |

## Lizenz

[MIT](LICENSE). Hinweise zu fremden Teilen stehen in [THIRD_PARTY.md](THIRD_PARTY.md).
