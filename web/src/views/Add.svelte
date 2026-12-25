<script lang="ts">
  import type { Pending, Track } from '../lib/api'
  import { bytes, count } from '../lib/format'
  import { droppedFiles, uploads } from '../lib/uploads.svelte'
  import PendingAlbum from '../components/PendingAlbum.svelte'

  let over = $state(false)
  let error = $state('')
  let added = $state.raw<{ n: number; album: Track } | null>(null)
  uploads.refresh().catch((err: Error) => (error = err.message))

  // Les groupes suivent les tags d'origine : corriger un nom ne déplace rien.
  const groups = $derived.by(() => {
    const map = new Map<string, Pending[]>()
    for (const p of uploads.pending) {
      const key = JSON.stringify([p.track.albumArtist, p.track.album])
      map.set(key, [...(map.get(key) ?? []), p])
    }
    return [...map].map(([key, items]) => ({
      key,
      items: items.sort((a, b) => (a.track.discNo ?? 1) - (b.track.discNo ?? 1) || (a.track.trackNo ?? 0) - (b.track.trackNo ?? 0)),
    }))
  })
  const failed = $derived(uploads.sending.filter((s) => s.error))
  const current = $derived(uploads.active[0])

  async function drop(event: DragEvent) {
    event.preventDefault()
    over = false
    if (!event.dataTransfer) return
    try {
      uploads.add(await droppedFiles(event.dataTransfer))
    } catch {
      error = 'Ces fichiers ne peuvent pas être lus.'
    }
  }

  function pick(event: Event & { currentTarget: HTMLInputElement }) {
    uploads.add([...(event.currentTarget.files ?? [])])
    event.currentTarget.value = ''
  }
</script>

<!-- Un fichier lâché à côté de la zone ne doit pas remplacer la page. -->
<svelte:window ondragover={(e) => e.preventDefault()} ondrop={(e) => e.preventDefault()} />

<h1>Ajouter de la musique</h1>
<label
  class={['zone', { over }]}
  ondragover={(e) => {
    e.preventDefault()
    over = true
  }}
  ondragleave={() => (over = false)}
  ondrop={drop}
>
  <strong>Dépose des fichiers ou des dossiers ici</strong>
  <span class="muted">ou clique pour choisir des fichiers FLAC ou MP3</span>
  <input class="sr-only" type="file" multiple accept=".flac,.mp3" onchange={pick} />
</label>

{#if error}<p class="error" role="alert">{error}</p>{/if}
{#if uploads.ignored}
  <p class="muted">{count(uploads.ignored, 'fichier ignoré', 'fichiers ignorés')} : seuls les FLAC et les MP3 sont acceptés.</p>
{/if}
{#if current}
  <div class="sending">
    <p>
      Envoi de {current.file.name}
      <span class="muted">{bytes(current.sent)} sur {bytes(current.file.size)}{uploads.active.length > 1 ? `, encore ${uploads.active.length - 1} ensuite` : ''}</span>
    </p>
    <progress max={current.file.size} value={current.sent}>{current.file.name}</progress>
  </div>
{/if}
{#if failed.length}
  <div class="failed" role="alert">
    <ul>
      {#each failed as s (s.key)}<li>{s.file.name} : <span class="error">{s.error}</span></li>{/each}
    </ul>
    <div class="actions">
      <button class="secondary" onclick={() => uploads.retry()}>Réessayer</button>
      <button class="secondary" onclick={() => uploads.dismissErrors()}>Masquer</button>
    </div>
  </div>
{/if}
{#if added}
  <p class="added" role="status">
    {count(added.n, 'morceau ajouté', 'morceaux ajoutés')} : <a href="#/albums/{added.album.albumId}">{added.album.album}</a>
  </p>
{/if}

{#each groups as group (group.key)}
  <PendingAlbum items={group.items} onadded={(tracks) => (added = { n: tracks.length, album: tracks[0]! })} />
{/each}

<style>
  .zone {
    display: grid;
    justify-items: center;
    gap: 0.3rem;
    margin: 1.2rem 0;
    padding: 2.5rem 1rem;
    text-align: center;
    background: var(--raised);
    border: 2px dashed var(--line);
    border-radius: 8px;
    cursor: pointer;
  }
  .zone:hover,
  .over {
    border-color: var(--accent);
  }
  .zone:has(:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .sending,
  .failed,
  .added {
    margin: 1rem 0;
  }
  progress {
    width: 100%;
    accent-color: var(--accent);
  }
  .failed {
    display: grid;
    gap: 0.7rem;
  }
  .added a {
    font-weight: 600;
    text-decoration: underline;
  }
</style>
