CREATE SCHEMA IF NOT EXISTS beispiel;
CREATE TABLE IF NOT EXISTS beispiel.auftrag (
    id      text PRIMARY KEY,
    person  text NOT NULL,
    kunde   text NOT NULL,
    tag     date NOT NULL,
    betrag  numeric(12, 2) NOT NULL,
    stand   text NOT NULL CHECK (stand IN ('offen', 'geliefert', 'bezahlt'))
);
CREATE INDEX IF NOT EXISTS auftrag_person ON beispiel.auftrag (person, tag DESC);
INSERT INTO beispiel.auftrag VALUES
    ('A-1', 'anna', 'Hallbach GmbH', '2026-10-06', 1200.00, 'bezahlt'),
    ('A-2', 'anna', 'Falkenrath KG', '2026-10-21', 805.50, 'bezahlt'),
    ('A-3', 'anna', 'Hallbach GmbH', '2026-11-12', 640.00, 'geliefert'),
    ('A-4', 'anna', 'Seifert & Co', '2026-12-03', 2310.00, 'offen'),
    ('A-5', 'anna', 'Falkenrath KG', '2026-12-15', 480.90, 'offen'),
    ('B-1', 'ben', 'Nordlicht AG', '2026-11-02', 9900.00, 'offen'),
    ('B-2', 'ben', 'Hallbach GmbH', '2026-12-09', 150.00, 'bezahlt')
ON CONFLICT DO NOTHING;
