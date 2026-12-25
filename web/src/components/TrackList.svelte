<script lang="ts">
  import type { Track } from '../lib/api'
  import { clock } from '../lib/format'
  import { player } from '../lib/playback'

  /** numbered : ordre d'un album, avec les numéros et sans rappeler l'album. */
  let { tracks, numbered = false }: { tracks: Track[]; numbered?: boolean } = $props()

  const disc = (t?: Track) => t && (t.discNo ?? 1) // sans numéro : le premier
  const discs = $derived(new Set(tracks.map(disc)).size > 1)
  let added = $state('')

  function enqueue(track: Track) {
    player.enqueue(track)
    added = `« ${track.title} » ajouté à la file d'attente.`
  }
</script>

<ol>
  {#each tracks as track, i (track.id)}
    {#if numbered && discs && disc(track) !== disc(tracks[i - 1])}
      <li class="disc muted">Disque {disc(track)}</li>
    {/if}
    <li class={['track', { current: player.track?.id === track.id }]}>
      {#if numbered}<span class="no muted">{track.trackNo ?? ''}</span>{/if}
      <button class="play" onclick={() => player.playAll(tracks, i)} aria-label="Écouter {track.title}">
        <strong>{track.title}</strong>
      </button>
      <span class="from muted">
        <a href="#/artists/{track.artistId}">{track.artist}</a>
        {#if !numbered}<span aria-hidden="true">/</span> <a href="#/albums/{track.albumId}">{track.album}</a>{/if}
      </span>
      <span class="time muted">{clock(track.durationMs / 1000)}</span>
      <button class="add" onclick={() => enqueue(track)} aria-label="Ajouter {track.title} à la file d'attente">
        <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M3 5h14M3 10h7M3 15h7M15 9v8M11 13h8" /></svg>
      </button>
    </li>
  {/each}
</ol>
<p class="sr-only" role="status">{added}</p>

<style>
  .disc {
    padding: 1rem 0 0.4rem;
    font-weight: 600;
  }
  .track {
    position: relative;
    display: grid;
    grid-template-columns: 1fr auto auto;
    grid-template-areas: 'title time add' 'from time add';
    align-items: center;
    column-gap: 0.9rem;
    padding: 0.5rem 0.6rem;
    margin: 0 -0.6rem;
    border-radius: 6px;
  }
  .track:has(.no) {
    grid-template-columns: 1.8rem 1fr auto auto;
    grid-template-areas: 'no title time add' 'no from time add';
  }
  .track:hover {
    background: var(--hover);
  }
  .no {
    grid-area: no;
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .play {
    grid-area: title;
    min-width: 0;
    text-align: left;
  }
  /* Toute la ligne lance l'écoute, sauf les liens et l'ajout. */
  .play::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: 6px;
  }
  .from a,
  .add {
    position: relative;
    z-index: 1;
  }
  strong {
    font-weight: 600;
  }
  strong,
  .from {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .current strong {
    color: var(--accent);
  }
  .from {
    grid-area: from;
    font-size: 0.92rem;
  }
  .time {
    grid-area: time;
    font-variant-numeric: tabular-nums;
  }
  .add {
    grid-area: add;
    display: grid;
    padding: 0.5rem;
    color: var(--muted);
  }
  .add:hover {
    color: var(--ink);
  }
  svg {
    width: 1.25rem;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.7;
    stroke-linecap: round;
  }
</style>
