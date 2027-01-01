import { queryOptions } from '@tanstack/react-query'

export type Auftrag = { id: string; kunde: string; tag: string; betrag: number; stand: string }

export async function ruf<T>(pfad: string, method = 'GET'): Promise<T> {
  const r = await fetch(pfad, { method })
  if (!r.ok) throw new Error((await r.text()).trim())
  return (r.status === 204 ? undefined : await r.json()) as T
}

export const ich = queryOptions({ queryKey: ['ich'], queryFn: () => ruf<{ id: string; name: string }>('/api/ich') })
export const auftraege = queryOptions({ queryKey: ['auftraege'], queryFn: () => ruf<Auftrag[]>('/api/auftraege') })

export const euro = (n: number) => n.toLocaleString('de-DE', { style: 'currency', currency: 'EUR' })
export const tag = (t: string) => t.split('-').reverse().join('.')
