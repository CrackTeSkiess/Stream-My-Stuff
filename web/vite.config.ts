import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [svelte()],
  build: {
    // Le serveur Go intègre ce dossier à son exécutable.
    outDir: '../server/internal/webui/dist',
    emptyOutDir: true,
  },
  server: {
    // « npm run dev » s'appuie sur un serveur lancé à côté.
    proxy: { '/api': 'http://127.0.0.1:8080' },
  },
})
