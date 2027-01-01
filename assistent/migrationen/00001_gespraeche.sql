-- +goose Up
CREATE TABLE assistent.gespraech (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    person    text NOT NULL,           -- wem es gehört, vergibt die App
    titel     text NOT NULL,
    zustand   json,                    -- Variablen der Skripte
    geaendert timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON assistent.gespraech (person, geaendert DESC);

CREATE TABLE assistent.runde (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    gespraech uuid NOT NULL REFERENCES assistent.gespraech (id) ON DELETE CASCADE,
    frage     text NOT NULL,
    antwort   text NOT NULL,
    fehler    text NOT NULL,
    bloecke   json NOT NULL,
    aufrufe   json NOT NULL,
    dauer_ms  bigint NOT NULL,
    tokens    bigint NOT NULL,
    angelegt  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON assistent.runde (gespraech, angelegt);

-- Was das Modell geschrieben und zurückbekommen hat, für die nächste Frage.
CREATE TABLE assistent.schritt (
    seq       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    gespraech uuid NOT NULL REFERENCES assistent.gespraech (id) ON DELETE CASCADE,
    schritt   json NOT NULL
);
CREATE INDEX ON assistent.schritt (gespraech, seq);
