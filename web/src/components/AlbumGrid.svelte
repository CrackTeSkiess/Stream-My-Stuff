<script lang="ts">
  import type { Album } from '../lib/api'
  import Sleeve from './Sleeve.svelte'

  let { albums }: { albums: Album[] } = $props()
</script>

<ul>
  {#each albums as album (album.id)}
    <li>
      <a class="album" href="#/albums/{album.id}">
        <Sleeve albumId={album.id} title={album.title} artist={album.artist} cover={album.cover} />
        <strong>{album.title}</strong>
      </a>
      <a class="artist muted" href="#/artists/{album.artistId}">{album.artist}</a>
    </li>
  {/each}
</ul>

<style>
  ul {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(10rem, 42vw), 1fr));
    gap: 1.6rem 1.2rem;
  }
  li {
    min-width: 0;
  }
  .album,
  .artist {
    display: block;
  }
  strong {
    display: block;
    margin-top: 0.5rem;
    line-height: 1.25;
  }
  strong,
  .artist {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .artist {
    font-size: 0.92rem;
  }
</style>
