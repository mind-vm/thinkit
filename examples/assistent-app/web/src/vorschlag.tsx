import { useMutation, useQueryClient } from '@tanstack/react-query'
import type { Eigene, Zeile } from '@assistent/Bloecke'
import { Button } from '@/components/ui/button'
import { ruf } from '@/lib/api'

/** Der Assistent schlägt etwas vor, ein Mensch drückt den Knopf. Das Modell selbst kann nichts ändern. */
function Vorschlag({ daten }: { daten: Zeile }) {
  const qc = useQueryClient()
  const [id, kunde, bisher, stand] = ['id', 'kunde', 'bisher', 'stand'].map((k) => String(daten[k] ?? ''))
  const m = useMutation({
    mutationFn: () => ruf(`/api/auftraege/${encodeURIComponent(id!)}/stand/${encodeURIComponent(stand!)}`, 'PUT'),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['auftraege'] }),
  })
  return (
    <div className="space-y-2 rounded-lg border border-l-4 border-l-primary bg-background p-3">
      <p>Vorschlag: {id} von {kunde} auf <strong>{stand}</strong> setzen, bisher {bisher}.</p>
      {m.error && <p role="alert" className="text-bad">{m.error.message}</p>}
      {m.isSuccess ? <p role="status">Erledigt.</p> : <Button size="sm" disabled={m.isPending} onClick={() => m.mutate()}>Übernehmen</Button>}
    </div>
  )
}

export const eigene: Eigene = { vorschlag: Vorschlag }
