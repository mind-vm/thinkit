import './index.css'
import { TransportProvider } from '@connectrpc/connect-query'
import { createConnectTransport } from '@connectrpc/connect-web'
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { createRootRoute, createRoute, createRouter, Link, Outlet, RouterProvider } from '@tanstack/react-router'
import { Sparkles } from 'lucide-react'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { Assistent, useAssistent } from '@assistent/Assistent'
import { Button } from '@/components/ui/button'
import { auftraege, euro, ich, ruf, tag } from '@/lib/api'
import { eigene } from './vorschlag'

const wurzel = createRootRoute({ component: Wurzel, notFoundComponent: () => <p>Diese Seite gibt es nicht.</p> })
const liste = createRoute({ getParentRoute: () => wurzel, path: '/', component: Liste })
const einer = createRoute({ getParentRoute: () => wurzel, path: '/auftraege/$id', component: Einer })
const router = createRouter({ routeTree: wurzel.addChildren([liste, einer]) })

declare module '@tanstack/react-router' {
  interface Register { router: typeof router }
}

// Nach dem Wechsel der Person neu laden: So bleibt nichts von der vorigen im Speicher.
const anmelden = (person: string) => void ruf(`/api/anmelden/${person}`, 'POST').then(() => location.assign('/'))
const Personen = () => <>{['anna', 'ben'].map((p) => <Button key={p} variant="outline" onClick={() => anmelden(p)}>Als {p === 'anna' ? 'Anna' : 'Ben'}</Button>)}</>

function Wurzel() {
  const person = useQuery(ich)
  const assistent = useAssistent(!!person.data?.id)
  if (person.error) return <p role="alert" className="p-6 text-bad">{person.error.message}</p>
  if (!person.data) return null
  if (!person.data.id) return <main className="mx-auto max-w-sm space-y-4 p-6"><h1 className="text-xl font-semibold">Auftragsbuch</h1><p>Wer bist du? Das Beispiel hat keine echte Anmeldung.</p><div className="flex gap-2"><Personen /></div></main>
  return (
    <div className="flex">
      <div className="min-w-0 flex-1">
        <header className="flex min-h-12 flex-wrap items-center gap-2 border-b bg-card px-4 py-2">
          <Link to="/" className="mr-auto font-semibold">Auftragsbuch von {person.data.name}</Link>
          <Personen />
          {assistent.gibt && <Button aria-expanded={assistent.offen} aria-controls="assistent" onClick={() => assistent.setOffen(!assistent.offen)}><Sparkles />Assistent</Button>}
        </header>
        <main className="mx-auto max-w-4xl p-4"><Outlet /></main>
      </div>
      {assistent.gibt && <Assistent offen={assistent.offen} zu={() => assistent.setOffen(false)} eigene={eigene} />}
    </div>
  )
}

function Liste() {
  const { data, error } = useQuery(auftraege)
  if (error) return <p role="alert" className="text-bad">{error.message}</p>
  return (
    <div className="overflow-x-auto rounded-lg border bg-card">
      <table className="w-full text-sm">
        <thead><tr className="border-b text-left text-muted-foreground">{['Auftrag', 'Kunde', 'Tag', 'Stand'].map((s) => <th key={s} className="px-3 py-2 font-medium">{s}</th>)}<th className="px-3 py-2 text-right font-medium">Betrag</th></tr></thead>
        <tbody>{data?.map((a) => (
          <tr key={a.id} className="border-b last:border-0">
            <td className="px-3 py-2"><Link to="/auftraege/$id" params={{ id: a.id }} className="text-primary underline underline-offset-4">{a.id}</Link></td>
            <td className="px-3 py-2">{a.kunde}</td><td className="px-3 py-2">{tag(a.tag)}</td><td className="px-3 py-2">{a.stand}</td>
            <td className="px-3 py-2 text-right tabular-nums">{euro(a.betrag)}</td>
          </tr>
        ))}</tbody>
      </table>
    </div>
  )
}

function Einer() {
  const { id } = einer.useParams()
  const { data, error } = useQuery(auftraege)
  const a = data?.find((x) => x.id === id)
  if (error) return <p role="alert" className="text-bad">{error.message}</p>
  if (!data) return null
  if (!a) return <p>Diesen Auftrag gibt es nicht.</p>
  return (
    <article className="space-y-2 rounded-lg border bg-card p-4">
      <h1 className="text-xl font-semibold">Auftrag {a.id}</h1>
      <p>{a.kunde}, {tag(a.tag)}</p>
      <p>{euro(a.betrag)}, {a.stand}</p>
    </article>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <TransportProvider transport={createConnectTransport({ baseUrl: location.origin })}>
      <QueryClientProvider client={new QueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </TransportProvider>
  </StrictMode>,
)
