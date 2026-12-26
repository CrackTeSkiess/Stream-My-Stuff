<script lang="ts">
  import { coverUrl } from '../lib/api'
  import { hash } from '../lib/format'

  interface Props {
    albumId: number
    title: string
    artist: string
    cover?: string
    size?: 300 | 1000
  }
  let { albumId, title, artist, cover, size = 300 }: Props = $props()

  // Image illisible : on revient à la pochette dessinée.
  let broken = $state('')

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
  const [back, front] = $derived(inks[hash(artist + title) % inks.length]!)
</script>

<div class="sleeve" aria-hidden="true" style:background={cover && cover !== broken ? undefined : back} style:color={front}>
  {#if cover && cover !== broken}
    <img src={coverUrl(albumId, cover, size)} alt="" loading="lazy" onerror={() => (broken = cover)} />
  {:else}
    <span>{title}</span>
  {/if}
</div>

<style>
  .sleeve {
    aspect-ratio: 1;
    overflow: hidden;
    border-radius: 3px;
    background: var(--hover);
    container-type: inline-size;
  }
  img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: cover;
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
