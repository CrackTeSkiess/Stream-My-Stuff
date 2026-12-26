# Interface web

Svelte et TypeScript, compilés avec Vite puis intégrés à l'exécutable du serveur.

```bash
npm ci
npm run dev     # développement, avec un serveur lancé sur 127.0.0.1:8080
npm run check   # types et accessibilité
npm test
npm run build   # écrit dans server/internal/webui/dist
```

Le lecteur est dans `src/lib/player.svelte.ts`. Pendant qu'un morceau est converti, on ne peut pas avancer dans le
flux : il est redemandé à partir de la position voulue. Le reste du temps, l'avance est celle du navigateur.
