<script lang="ts">
  import { api } from '../lib/api'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { id }: { id: number } = $props()

  const load = (artist: number) => Promise.all([api.artist(artist), api.albums(0, 500, artist), api.tracks(0, 500, artist)])
</script>

{#await load(id) then [artist, albums, tracks]}
  <h1>{artist.name}</h1>
  {#if albums.length}
    <section>
      <h2>Albums</h2>
      <AlbumGrid {albums} />
    </section>
  {/if}
  {#if tracks.length}
    <section>
      <h2>Morceaux</h2>
      <TrackList {tracks} />
    </section>
  {/if}
{:catch err}
  <p class="error" role="alert">{err.message}</p>
{/await}

<style>
  section {
    margin-top: 2rem;
  }
  h2 {
    margin-bottom: 0.9rem;
  }
</style>
