<script lang="ts">
  import { untrack } from 'svelte'
  import { api, ApiError, type Album, type Track } from '../lib/api'
  import { count, length } from '../lib/format'
  import { player } from '../lib/playback'
  import AlbumEditor from '../components/AlbumEditor.svelte'
  import Sleeve from '../components/Sleeve.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { id, isAdmin }: { id: number; isAdmin: boolean } = $props()
  let data = $state.raw<{ album: Album; tracks: Track[] } | null>(null)
  let error = $state('')
  let editing = $state(false)

  async function load() {
    try {
      data = await api.album(id)
      error = ''
    } catch (err) {
      // Tous ses morceaux ont été supprimés ou déplacés.
      if (data && err instanceof ApiError && err.status === 404) location.replace('#/albums')
      else error = (err as Error).message
    }
  }
  untrack(load)

  /** albumId vaut 0 si rien n'a changé. */
  async function edited(albumId: number) {
    if (albumId) api.album(albumId).then((now) => player.refresh(now.tracks), () => {})
    if (albumId && albumId !== id) {
      location.replace(`#/albums/${albumId}`)
      return
    }
    if (albumId) await load()
    editing = false
  }
</script>

{#if error}
  <p class="error" role="alert">{error}</p>
{:else if data}
  <div class="page">
    <div class="cover"><Sleeve albumId={data.album.id} title={data.album.title} artist={data.album.artist} cover={data.album.cover} size={1000} /></div>
    <div>
      {#if editing}
        <h1 class="sr-only">Modifier {data.album.title}</h1>
        <AlbumEditor album={data.album} tracks={data.tracks} ondone={edited} />
      {:else}
        <h1>{data.album.title}</h1>
        <p class="by"><a href="#/artists/{data.album.artistId}">{data.album.artist}</a></p>
        <p class="muted">
          {data.album.year ? `${data.album.year}, ` : ''}{count(data.album.tracks, 'morceau', 'morceaux')}, {length(data.album.durationMs)}
        </p>
        <div class="actions buttons">
          <button class="primary" onclick={() => player.playAll(data!.tracks)}>Écouter l'album</button>
          {#if isAdmin}<button class="secondary" onclick={() => (editing = true)}>Modifier</button>{/if}
        </div>
        <TrackList tracks={data.tracks} numbered />
      {/if}
    </div>
  </div>
{/if}

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(8rem, 20rem) minmax(0, 1fr);
    gap: 2.5rem;
    align-items: start;
  }
  .by {
    margin-top: 0.3rem;
    font-size: 1.15rem;
  }
  .buttons {
    margin: 1.2rem 0 1.5rem;
  }
  @media (max-width: 48rem) {
    .page {
      grid-template-columns: minmax(0, 1fr);
      gap: 1.2rem;
    }
    .cover {
      width: 9rem;
    }
  }
</style>
