import { useRouter } from '@tanstack/react-router'
import { createContext, useContext } from 'react'
import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

/** Führt Verweise in eine andere App, für Oberflächen, die mehrere befragen. Liefert deren Adresse oder nichts. */
export const Verweisziel = createContext<((pfad: string) => string | undefined) | undefined>(undefined)

/** Antworten als Markdown. Verweise führen nur innerhalb der App weiter, Bilder gibt es nicht: Beides könnte sonst ein
 *  präpariertes Dokument nutzen, um Daten hinauszutragen. */
export function Text({ children }: { children: string }) {
  const router = useRouter()
  const ziel = useContext(Verweisziel)
  return (
    <div className="text">
      <Markdown remarkPlugins={[remarkGfm]} disallowedElements={['img']} components={{
        a: ({ href, children }) => ziel
          ? (href && ziel(href) ? <a href={ziel(href)} target="_blank" rel="noopener">{children}</a> : <span>{children}</span>)
          : href && /^\/(?![/\\])/.test(href)
          ? <a href={href} onClick={(e) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); router.history.push(href) }}>{children}</a>
          : <span>{children}</span>,
      }}>{children}</Markdown>
    </div>
  )
}
