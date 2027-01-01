import { Code, ConnectError, createClient } from '@connectrpc/connect'
import { useMutation, useQuery, useTransport } from '@connectrpc/connect-query'
import { useQueryClient } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { ArrowUp, History, Plus, Sparkles, Square, Trash2, X } from 'lucide-react'
import { type KeyboardEvent, type ReactNode, useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { Bloecke, type Eigene } from './Bloecke'
import { AssistantService, type Block, type Call, type Turn } from './gen/assistent/v1/assistent_pb'
import { Text } from './Text'

const MERKEN = 'assistent-offen'
const wann = new Intl.DateTimeFormat('de', { dateStyle: 'short', timeStyle: 'short' })

// wie max-lg bei der Leiste
const schmal = () => !matchMedia('(min-width: 64rem)').matches

/** Ob die Leiste offen ist, merkt sich der Browser. enabled sagt, ob es den Assistenten hier gibt. */
export function useAssistent(angemeldet: boolean) {
  // Auf schmalen Bildschirmen deckt die Leiste alles zu. Dort geht sie erst auf, wenn man sie will, und bei einem Verweis zu.
  const [offen, setOffen] = useState(() => localStorage.getItem(MERKEN) === '1' && !schmal())
  const ort = useRouterState({ select: (s) => s.location.href })
  useEffect(() => { if (schmal()) setOffen(false) }, [ort])
  const { data } = useQuery(AssistantService.method.getAssistant, undefined, { enabled: angemeldet, staleTime: Infinity })
  const setze = (o: boolean) => { if (!schmal()) localStorage.setItem(MERKEN, o ? '1' : ''); setOffen(o) }
  return { gibt: !!data?.enabled && angemeldet, offen, setOffen: setze }
}

type Lauf = { frage: string; schritt: number; aufrufe: Call[]; bloecke: Block[]; abbruch: AbortController }

/** Die Seitenleiste. Sie bleibt beim Schließen und beim Wechsel der Seite bestehen, eine laufende Frage auch. */
export function Assistent({ offen, zu, eigene }: { offen: boolean; zu: () => void; eigene?: Eigene }) {
  const transport = useTransport()
  const qc = useQueryClient()
  const { data: info } = useQuery(AssistantService.method.getAssistant, undefined, { staleTime: Infinity })
  const [gespraech, setGespraech] = useState('')
  const [runden, setRunden] = useState<Turn[]>([])
  const [lauf, setLauf] = useState<Lauf>()
  const [fehler, setFehler] = useState('')
  const [verlauf, setVerlauf] = useState(false)
  const ende = useRef<HTMLDivElement>(null)
  useEffect(() => { ende.current?.scrollIntoView({ block: 'end' }) }, [runden.length, lauf?.aufrufe.length, lauf?.bloecke.length, offen, verlauf])

  const neu = () => { setGespraech(''); setRunden([]); setFehler(''); setVerlauf(false) }
  const sende = async (frage: string) => {
    if (lauf) return
    const abbruch = new AbortController()
    setFehler('')
    setVerlauf(false)
    setLauf({ frage, schritt: 0, aufrufe: [], bloecke: [], abbruch })
    const mehr = (f: (l: Lauf) => Partial<Lauf>) => setLauf((l) => l && { ...l, ...f(l) })
    let id = gespraech
    let fertig = false
    try {
      const page = location.pathname + location.search
      for await (const { event: e } of createClient(AssistantService, transport).ask({ conversationId: id, question: frage, timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone, page }, { signal: abbruch.signal })) {
        if (e.case === 'started') setGespraech((id = e.value.id))
        else if (e.case === 'step') mehr(() => ({ schritt: e.value }))
        else if (e.case === 'call') mehr((l) => ({ aufrufe: [...l.aufrufe, e.value] }))
        else if (e.case === 'blocks') mehr(() => ({ bloecke: e.value.blocks }))
        else if (e.case === 'done') { fertig = true; setRunden((r) => [...r, e.value]) }
      }
    } catch (e) {
      const c = ConnectError.from(e)
      if (c.code !== Code.Canceled) setFehler(c.rawMessage)
      // Auch nach einem Abbruch steht auf dem Server, wie weit es kam.
      if (!fertig && id) await lade(id, false).catch(() => undefined)
    } finally {
      setLauf(undefined)
      await qc.invalidateQueries()
    }
  }
  const lade = async (id: string, zeigen = true) => {
    const r = await createClient(AssistantService, transport).getConversation({ id })
    setGespraech(id)
    setRunden(r.turns)
    if (zeigen) { setFehler(''); setVerlauf(false) }
  }

  return (
    <aside id="assistent" aria-label="Assistent" className={cn('flex h-svh flex-col border-l bg-card text-sm max-lg:fixed max-lg:inset-0 max-lg:z-40 lg:sticky lg:top-0 lg:w-104 lg:shrink-0', !offen && 'hidden')}>
      <div className="flex h-12 shrink-0 items-center gap-1 border-b px-3">
        <h2 className="mr-auto flex items-center gap-2 font-semibold"><Sparkles className="size-4 text-primary" aria-hidden />Assistent</h2>
        <Button variant="ghost" size="icon-sm" title="Neues Gespräch" aria-label="Neues Gespräch" disabled={!!lauf} onClick={neu}><Plus /></Button>
        <Button variant="ghost" size="icon-sm" title="Frühere Gespräche" aria-label="Frühere Gespräche" aria-pressed={verlauf} disabled={!!lauf} onClick={() => setVerlauf(!verlauf)}><History /></Button>
        <Button variant="ghost" size="icon-sm" title="Schließen" aria-label="Assistent schließen" onClick={zu}><X /></Button>
      </div>
      {verlauf ? <Verlauf aktuell={gespraech} waehle={(id) => lade(id).catch((e) => setFehler(ConnectError.from(e).rawMessage))} geloescht={(id) => { if (id === gespraech) neu() }} /> : (
        <div className="min-h-0 flex-1 space-y-6 overflow-y-auto p-4">
          {!runden.length && !lauf && (
            <div className="space-y-3">
              <p className="text-muted-foreground">Frag in eigenen Worten. Der Assistent sieht nur, was du auch siehst.</p>
              {info?.examples.map((b) => <button key={b} type="button" onClick={() => void sende(b)} className="block w-full rounded-lg border bg-background px-3 py-2 text-left hover:bg-muted">{b}</button>)}
            </div>
          )}
          {runden.map((r) => (
            <Runde key={r.id} frage={r.question} bloecke={r.blocks} aufrufe={r.calls} eigene={eigene}>
              {r.answer && <Text>{r.answer}</Text>}
              {r.error && <p className="border-l-4 border-l-bad pl-3">{r.error}</p>}
            </Runde>
          ))}
          {lauf && (
            <Runde frage={lauf.frage} bloecke={lauf.bloecke} aufrufe={lauf.aufrufe} eigene={eigene}>
              <p role="status" className="flex items-center gap-2 text-muted-foreground"><span className="size-2 animate-pulse rounded-full bg-primary" aria-hidden />{lauf.aufrufe.length ? 'Wertet aus' : 'Denkt nach'}</p>
            </Runde>
          )}
          {fehler && <p role="alert" className="text-bad">{fehler}</p>}
          <div ref={ende} />
        </div>
      )}
      <Eingabe hinweis={info?.notice} offen={offen} laeuft={!!lauf} sende={sende} abbrechen={() => lauf?.abbruch.abort()} />
    </aside>
  )
}

function Runde({ frage, bloecke, aufrufe, eigene, children }: { frage: string; bloecke: Block[]; aufrufe: Call[]; eigene?: Eigene; children: ReactNode }) {
  return (
    <section className="space-y-3">
      <p className="ml-auto w-fit max-w-[85%] rounded-lg bg-primary-bg px-3 py-2 break-words whitespace-pre-wrap">{frage}</p>
      <Bloecke bloecke={bloecke} eigene={eigene} />
      {children}
      {aufrufe.length > 0 && (
        <details className="text-xs text-muted-foreground">
          <summary className="w-fit cursor-pointer">Woher das kommt</summary>
          <ol className="mt-2 space-y-1.5">{aufrufe.map((a, i) => <li key={i}><code className="block rounded-sm bg-muted px-2 py-1 break-all">{a.text}</code>{a.error && <span className="text-bad">{a.error}</span>}</li>)}</ol>
        </details>
      )}
    </section>
  )
}

function Verlauf({ aktuell, waehle, geloescht }: { aktuell: string; waehle: (id: string) => void; geloescht: (id: string) => void }) {
  const { data, error } = useQuery(AssistantService.method.listConversations)
  const loesche = useMutation(AssistantService.method.deleteConversation, { onSuccess: (_, v) => geloescht(v.id ?? '') })
  return (
    <ul className="min-h-0 flex-1 overflow-y-auto p-2">
      {error && <li className="p-2 text-bad">{error.rawMessage}</li>}
      {data?.conversations.length === 0 && <li className="p-2 text-muted-foreground">Noch keine Gespräche. Sie bleiben 90 Tage.</li>}
      {data?.conversations.map((c) => (
        <li key={c.id} className={cn('flex items-center rounded-md hover:bg-muted', c.id === aktuell && 'bg-primary-bg')}>
          <button type="button" onClick={() => waehle(c.id)} className="min-w-0 flex-1 px-2 py-1.5 text-left"><span className="block truncate">{c.title}</span><span className="text-xs text-muted-foreground">{wann.format(Number(c.timeMs))}</span></button>
          <Button variant="ghost" size="icon-sm" aria-label={`Gespräch löschen: ${c.title}`} disabled={loesche.isPending} onClick={() => loesche.mutate({ id: c.id })}><Trash2 /></Button>
        </li>
      ))}
    </ul>
  )
}

function Eingabe({ hinweis, offen, laeuft, sende, abbrechen }: { hinweis?: string; offen: boolean; laeuft: boolean; sende: (t: string) => void; abbrechen: () => void }) {
  const [wert, setWert] = useState('')
  const feld = useRef<HTMLTextAreaElement>(null)
  const erst = useRef(true)
  // Beim Öffnen gleich schreiben, aber nicht beim Laden der Seite.
  useEffect(() => { if (offen && !erst.current) feld.current?.focus(); erst.current = false }, [offen])
  const ab = () => { const t = wert.trim(); if (!t || laeuft) return; setWert(''); sende(t) }
  const taste = (e: KeyboardEvent) => { if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); ab() } }
  return (
    <form className="shrink-0 space-y-1.5 border-t p-3" onSubmit={(e) => { e.preventDefault(); ab() }}>
      <div className="flex items-end gap-2 rounded-lg border border-input bg-background p-1.5 focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50">
        <textarea ref={feld} value={wert} onChange={(e) => setWert(e.target.value)} onKeyDown={taste} maxLength={4000} rows={Math.min(8, Math.max(1, wert.split('\n').length, Math.ceil(wert.length / 42)))} aria-label="Frage an den Assistenten" placeholder="Frage stellen" className="min-w-0 flex-1 resize-none bg-transparent px-1.5 py-1 outline-none placeholder:text-muted-foreground" />
        {laeuft ? <Button type="button" variant="outline" size="icon-sm" aria-label="Abbrechen" title="Abbrechen" onClick={abbrechen}><Square /></Button> : <Button type="submit" size="icon-sm" aria-label="Senden" disabled={!wert.trim()}><ArrowUp /></Button>}
      </div>
      <p className="text-xs text-muted-foreground">{hinweis || 'Antworten können falsch sein. Prüfe, worauf es ankommt.'}</p>
    </form>
  )
}
