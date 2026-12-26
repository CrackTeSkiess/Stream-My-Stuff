<script lang="ts">
  import type { Artist } from '../lib/api'
  import { count } from '../lib/format'

  let { artists }: { artists: Artist[] } = $props()
</script>

<ul>
  {#each artists as artist (artist.id)}
    <li>
      <a href="#/artists/{artist.id}">
        <strong>{artist.name}</strong>
        <span class="muted">
          {artist.albums ? count(artist.albums, 'album', 'albums') : count(artist.tracks, 'morceau', 'morceaux')}
        </span>
      </a>
    </li>
  {/each}
</ul>

<style>
  ul {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(18rem, 100%), 1fr));
    column-gap: 2rem;
  }
  a {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.65rem 0;
    border-bottom: 1px solid var(--line);
  }
  strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  span {
    flex: none;
    font-size: 0.92rem;
  }
</style>
