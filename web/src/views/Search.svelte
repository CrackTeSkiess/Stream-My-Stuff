<script lang="ts">
  import { api, type SearchResult } from '../lib/api'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import ArtistList from '../components/ArtistList.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { q }: { q: string } = $props()
  let result = $state.raw<SearchResult | null>(null)
  let error = $state('')

  $effect(() => {
    const text = q
    const abort = new AbortController()
    // Attend une pause dans la frappe. Les résultats précédents restent affichés.
    const timer = setTimeout(async () => {
      try {
        result = text.trim() ? await api.search(text, abort.signal) : null
        error = ''
      } catch (err) {
        if (!abort.signal.aborted) error = (err as Error).message
      }
    }, 180)
    return () => {
      clearTimeout(timer)
      abort.abort()
    }
  })

  const none = $derived(result && !result.artists.length && !result.albums.length && !result.tracks.length)
</script>

<h1 class="sr-only">Recherche</h1>
{#if error}
  <p class="error" role="alert">{error}</p>
{:else if none}
  <p class="muted">Aucun résultat. Essaie avec moins de mots.</p>
{:else if result}
  {#if result.artists.length}
    <section>
      <h2>Artistes</h2>
      <ArtistList artists={result.artists} />
    </section>
  {/if}
  {#if result.albums.length}
    <section>
      <h2>Albums</h2>
      <AlbumGrid albums={result.albums} />
    </section>
  {/if}
  {#if result.tracks.length}
    <section>
      <h2>Morceaux</h2>
      <TrackList tracks={result.tracks} />
    </section>
  {/if}
{:else}
  <p class="muted">Cherche un artiste, un album ou un morceau.</p>
{/if}

<style>
  section {
    margin-bottom: 2.2rem;
  }
  h2 {
    margin-bottom: 0.9rem;
  }
</style>
