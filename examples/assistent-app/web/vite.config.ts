import path from 'node:path'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: { '@': path.resolve(import.meta.dirname, 'src'), '@assistent': path.resolve(import.meta.dirname, '../../../../assistent/web') },
    // Der Assistent liegt außerhalb und benutzt die Pakete dieser App.
    dedupe: ['react', 'react-dom', 'react-markdown', 'remark-gfm', 'recharts', 'lucide-react', '@bufbuild/protobuf', '@connectrpc/connect', '@connectrpc/connect-query', '@tanstack/react-query', '@tanstack/react-router'],
  },
})
