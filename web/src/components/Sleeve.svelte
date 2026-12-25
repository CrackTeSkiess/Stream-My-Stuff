<script lang="ts">
  import type { Album } from '../lib/api'
  import { hash } from '../lib/format'

  // Remplace la pochette tant que le serveur ne les fournit pas.
  let { album }: { album: Pick<Album, 'title' | 'artist'> } = $props()

  const inks = [
    ['#1d3b53', '#f4d35e'],
    ['#d1495b', '#fff1e6'],
    ['#2e5e4e', '#e3f2c1'],
    ['#edae49', '#2b2118'],
    ['#5b4b8a', '#f7d6e0'],
    ['#00798c', '#f2f7f5'],
    ['#c9d6df', '#1e2a35'],
    ['#30343f', '#ff9f80'],
  ] as const
  const [back, front] = $derived(inks[hash(album.artist + album.title) % inks.length]!)
</script>

<div class="sleeve" aria-hidden="true" style:background={back} style:color={front}>
  <span>{album.title}</span>
</div>

<style>
  .sleeve {
    aspect-ratio: 1;
    overflow: hidden;
    border-radius: 3px;
    container-type: inline-size;
  }
  span {
    display: block;
    padding: 7cqw;
    font-size: 19cqw;
    font-weight: 800;
    line-height: 0.98;
    letter-spacing: -0.04em;
    overflow-wrap: anywhere;
  }
</style>
