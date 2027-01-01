import { type ComponentType, lazy, type ReactNode, Suspense, useMemo, useState } from 'react'
import { cn } from '@/lib/utils'
import { Text } from './Text'

export type Zeile = Record<string, unknown>
export type Block = { id: string; type: string; json: string }
export type DiagrammDaten = { title?: string; variant: string; data: Zeile[]; x: string; series: string[]; types?: Record<string, string>; unit?: string; horizontal?: boolean }
type TabelleDaten = { title?: string; columns: string[]; rows: Zeile[]; truncated?: boolean; totalRows?: number }
type StatsDaten = { title?: string; items: { label: string; value: string; unit?: string; delta?: number; hint?: string }[] }
/** Blöcke, die nur eine App kennt, etwa ein Vorschlag mit Knopf. */
export type Eigene = Record<string, ComponentType<{ daten: Zeile }>>

// Die Diagrammbibliothek ist groß und wird nur hier gebraucht.
const Diagramm = lazy(() => import('./Diagramm'))

export const zahl = (v: unknown) => (typeof v === 'number' ? v : typeof v === 'string' && v.trim() !== '' && Number.isFinite(Number(v)) ? Number(v) : undefined)
export const zeige = (v: unknown) => (v === null || v === undefined || v === '' ? '–' : typeof v === 'number' ? v.toLocaleString('de-DE', { maximumFractionDigits: 2 }) : typeof v === 'object' ? JSON.stringify(v) : String(v))

export const Bloecke = ({ bloecke, eigene }: { bloecke: Block[]; eigene?: Eigene }) => bloecke.map((b, i) => <Einer key={b.id || i} b={b} eigene={eigene} />)

function Einer({ b, eigene }: { b: Block; eigene?: Eigene }) {
  const d = useMemo((): unknown => { try { return JSON.parse(b.json) } catch { return null } }, [b.json])
  if (!d) return null
  if (b.type === 'table') return <TabellenBlock d={d as TabelleDaten} />
  if (b.type === 'stats') return <Kennzahlen d={d as StatsDaten} />
  if (b.type === 'chart') return <DiagrammBlock d={d as DiagrammDaten} />
  const Eigener = eigene?.[b.type]
  return Eigener ? <Eigener daten={d as Zeile} /> : null
}

function Rahmen({ titel, knopf, children }: { titel?: string; knopf?: ReactNode; children: ReactNode }) {
  return (
    <figure className="min-w-0 rounded-lg border bg-background p-3">
      {(titel || knopf) && <div className="mb-2 flex items-start justify-between gap-3"><figcaption className="font-semibold">{titel}</figcaption>{knopf}</div>}
      {children}
    </figure>
  )
}

/** Auch in Tabellen darf ein Verweis innerhalb der App stehen. */
function Zelle({ v }: { v: unknown }) {
  return typeof v === 'string' && /\]\(\//.test(v) ? <Text>{v}</Text> : zeige(v)
}

function Tabelle({ spalten, zeilen }: { spalten: string[]; zeilen: Zeile[] }) {
  const leer = (v: unknown) => v === null || v === undefined || v === ''
  // Rechts steht, was eine Zahl ist, auch wenn sie schon als Text mit Euro kommt.
  const alsZahl = (v: unknown) => typeof v === 'number' || (typeof v === 'string' && /^[-+−]?[\d.,]+\s*[€%]?$/.test(v.trim()))
  const rechts = new Set(spalten.filter((s) => zeilen.some((z) => !leer(z[s])) && zeilen.every((z) => leer(z[s]) || alsZahl(z[s]))))
  return (
    <div className="max-h-80 overflow-auto">
      <table className="w-full border-collapse text-xs">
        <thead className="sticky top-0 bg-background"><tr>{spalten.map((s) => <th key={s} scope="col" className={cn('border-b px-1.5 py-1 text-left font-medium text-muted-foreground', rechts.has(s) && 'text-right')}>{s}</th>)}</tr></thead>
        <tbody>{zeilen.map((z, i) => <tr key={i} className="border-b last:border-0">{spalten.map((s) => <td key={s} className={cn('px-1.5 py-1 align-top break-words', rechts.has(s) && 'text-right whitespace-nowrap tabular-nums')}><Zelle v={z[s]} /></td>)}</tr>)}</tbody>
      </table>
    </div>
  )
}

function TabellenBlock({ d }: { d: TabelleDaten }) {
  return (
    <Rahmen titel={d.title}>
      <Tabelle spalten={d.columns} zeilen={d.rows} />
      {d.truncated && <p className="mt-1 text-xs text-muted-foreground">Die ersten {zeige(d.rows.length)} von {zeige(d.totalRows)} Zeilen.</p>}
    </Rahmen>
  )
}

function Kennzahlen({ d }: { d: StatsDaten }) {
  return (
    <Rahmen titel={d.title}>
      <dl className="flex flex-wrap gap-x-6 gap-y-3">
        {d.items.map((k, i) => (
          <div key={i}>
            <dt className="text-xs text-muted-foreground">{k.label}</dt>
            <dd><span className="text-lg font-semibold">{k.value}</span>{k.unit && !k.value.includes(k.unit) && ` ${k.unit}`}{typeof k.delta === 'number' && <span className="ml-1.5 text-xs text-muted-foreground">{k.delta > 0 ? '+' : ''}{(k.delta * 100).toLocaleString('de-DE', { maximumFractionDigits: 0 })} %</span>}</dd>
            {k.hint && <dd className="text-xs text-muted-foreground">{k.hint}</dd>}
          </div>
        ))}
      </dl>
    </Rahmen>
  )
}

// Was sich als Balken oder Linie nicht ehrlich zeichnen lässt, erscheint als Tabelle.
const NUR_TABELLE = new Set(['scatter', 'bubble', 'radar', 'heatmap'])

function DiagrammBlock({ d }: { d: DiagrammDaten }) {
  const zeichenbar = !NUR_TABELLE.has(d.variant) && d.series.length <= 5 && d.data.length > 0
  const [tabelle, setTabelle] = useState(false)
  return (
    <Rahmen titel={d.title} knopf={zeichenbar && <button type="button" onClick={() => setTabelle(!tabelle)} className="shrink-0 text-xs text-muted-foreground underline underline-offset-4">{tabelle ? 'Als Diagramm' : 'Als Tabelle'}</button>}>
      {tabelle || !zeichenbar ? <Tabelle spalten={[d.x, ...d.series.filter((s) => s !== d.x)]} zeilen={d.data} /> : <Suspense fallback={<div className="h-55" />}><Diagramm d={d} /></Suspense>}
    </Rahmen>
  )
}
