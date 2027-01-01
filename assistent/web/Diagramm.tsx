import { Area, Bar, CartesianGrid, ComposedChart, Line, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { type DiagrammDaten, zahl, zeige } from './Bloecke'

// In dieser Reihenfolge auch bei Farbschwäche unterscheidbar, geprüft für helle und dunkle Flächen.
const TOENE = ['light-dark(#257de0,#338ced)', 'light-dark(#f47230,#e76624)', 'light-dark(#00b894,#00a888)', 'light-dark(#f2a600,#d28e05)', 'light-dark(#ee7fac,#e24d8b)']
const kompakt = new Intl.NumberFormat('de-DE', { notation: 'compact', maximumFractionDigits: 1 })
const achse = { stroke: 'var(--border)', tick: { fill: 'var(--muted-foreground)', fontSize: 11 }, tickLine: false, axisLine: false } as const

/** Linien, Flächen und Balken über einer Achse. Eine zweite Achse gibt es bewusst nicht. */
export default function Diagramm({ d }: { d: DiagrammDaten }) {
  const daten = d.data.map((z) => ({ ...z, ...Object.fromEntries(d.series.map((s) => [s, zahl(z[s])])) }))
  const linie = d.variant === 'line' || d.variant === 'sparkline'
  // Teile eines Ganzen und lange Namen lesen sich als liegende Balken am besten.
  const liegend = d.variant !== 'area' && !linie && (!!d.horizontal || ['donut', 'pie', 'radialBar', 'funnel'].includes(d.variant) || (daten.length <= 12 && d.data.some((z) => String(z[d.x] ?? '').length > 12)))
  const art = (s: string) => d.types?.[s] ?? (linie ? 'line' : d.variant === 'area' ? 'area' : 'bar')
  return (
    <>
      {d.series.length > 1 && <p className="mb-2 flex flex-wrap gap-x-3 gap-y-1 text-xs">{d.series.map((s, i) => <span key={s} className="flex items-center gap-1.5"><span className="size-2.5 rounded-xs" style={{ background: TOENE[i] }} />{s}</span>)}</p>}
      <div style={{ height: liegend ? Math.min(480, 40 + daten.length * (12 + 14 * d.series.length)) : 220 }}>
        <ResponsiveContainer width="100%" height="100%">
          <ComposedChart data={daten} layout={liegend ? 'vertical' : 'horizontal'} margin={{ top: 4, right: 12, bottom: 0, left: 0 }} barGap={2} barCategoryGap="20%" accessibilityLayer>
            <CartesianGrid stroke="var(--border)" vertical={liegend} horizontal={!liegend} />
            {liegend
              ? <><XAxis {...achse} type="number" tickFormatter={(v: number) => kompakt.format(v)} /><YAxis {...achse} type="category" dataKey={d.x} width={120} tickFormatter={(v: unknown) => { const t = String(v); return t.length > 18 ? `${t.slice(0, 17)}…` : t }} /></>
              : <><XAxis {...achse} dataKey={d.x} interval="preserveStartEnd" minTickGap={16} /><YAxis {...achse} width={52} tickFormatter={(v: number) => kompakt.format(v)} /></>}
            <Tooltip
              cursor={{ fill: 'var(--muted)', stroke: 'var(--input)' }} contentStyle={{ background: 'var(--card)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12 }} itemStyle={{ color: 'var(--foreground)' }} labelStyle={{ fontWeight: 600 }}
              formatter={(v, name) => [`${zeige(v)}${d.unit ? ` ${d.unit}` : ''}`, name]}
            />
            {d.series.map((s, i) => {
              if (art(s) === 'line') return <Line key={s} dataKey={s} stroke={TOENE[i]} strokeWidth={2} dot={daten.length <= 2} isAnimationActive={false} />
              if (art(s) === 'area') return <Area key={s} dataKey={s} stroke={TOENE[i]} strokeWidth={2} fill={TOENE[i]} fillOpacity={0.1} isAnimationActive={false} />
              return <Bar key={s} dataKey={s} fill={TOENE[i]} maxBarSize={24} radius={liegend ? [0, 4, 4, 0] : [4, 4, 0, 0]} isAnimationActive={false} />
            })}
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </>
  )
}
