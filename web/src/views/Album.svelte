<script lang="ts">
  import { api } from '../lib/api'
  import { count, length } from '../lib/format'
  import { player } from '../lib/playback'
  import Sleeve from '../components/Sleeve.svelte'
  import TrackList from '../components/TrackList.svelte'

  let { id }: { id: number } = $props()
</script>

{#await api.album(id) then { album, tracks }}
  <div class="page">
    <div class="cover"><Sleeve {album} /></div>
    <div>
      <h1>{album.title}</h1>
      <p class="by"><a href="#/artists/{album.artistId}">{album.artist}</a></p>
      <p class="muted">
        {album.year ? `${album.year}, ` : ''}{count(album.tracks, 'morceau', 'morceaux')}, {length(album.durationMs)}
      </p>
      <button class="primary" onclick={() => player.playAll(tracks)}>Écouter l'album</button>
      <TrackList {tracks} numbered />
    </div>
  </div>
{:catch err}
  <p class="error" role="alert">{err.message}</p>
{/await}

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
  button {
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
