<script lang="ts">
  import { coverUrl, qualities, type Quality, type Track } from '../lib/api'
  import { clock, kbps } from '../lib/format'
  import { player } from '../lib/playback'
  import Sleeve from './Sleeve.svelte'

  let { track }: { track: Track } = $props()

  let dragged = $state<number | null>(null) // position visée pendant qu'on tire le curseur
  let showQueue = $state(false)
  const shown = $derived(dragged ?? player.position)

  const converted = $derived(player.delivery !== null && player.delivery.format !== track.codec)

  // Touches multimédia du clavier et écran verrouillé du téléphone.
  const media = navigator.mediaSession
  $effect(() => {
    if (!media) return
    const artwork = track.cover ? [{ src: coverUrl(track.albumId, track.cover), sizes: '300x300', type: 'image/jpeg' }] : []
    media.metadata = new MediaMetadata({ title: track.title, artist: track.artist, album: track.album, artwork })
  })
  $effect(() => {
    if (media) media.playbackState = player.playing ? 'playing' : 'paused'
  })
  $effect(() => {
    if (!media) return
    const resume = () => player.playing || player.toggle()
    const pause = () => player.playing && player.toggle()
    const actions: [MediaSessionAction, MediaSessionActionHandler][] = [
      ['play', resume],
      ['pause', pause],
      ['previoustrack', () => player.previous()],
      ['nexttrack', () => player.next()],
      ['seekto', (d) => d.seekTime !== undefined && player.seek(d.seekTime)],
    ]
    for (const [name, action] of actions) media.setActionHandler(name, action)
    return () => {
      for (const [name] of actions) media.setActionHandler(name, null)
      media.metadata = null
      media.playbackState = 'none'
    }
  })
</script>

<section class="deck" aria-label="Lecteur">
  {#if showQueue}
    <ol class="queue" id="queue" aria-label="File d'attente">
      {#each player.queue as item, i (i)}
        <li>
          <button onclick={() => player.jump(i)} aria-current={i === player.index}>
            <strong>{item.title}</strong> <span>{item.artist}</span>
          </button>
        </li>
      {/each}
    </ol>
  {/if}

  <input
    class="seek"
    type="range"
    min="0"
    max={player.duration}
    step="1"
    value={shown}
    style:--done="{player.duration ? (shown / player.duration) * 100 : 0}%"
    aria-label="Position"
    aria-valuetext="{clock(shown)} sur {clock(player.duration)}"
    oninput={(e) => (dragged = e.currentTarget.valueAsNumber)}
    onchange={(e) => {
      player.seek(e.currentTarget.valueAsNumber)
      dragged = null
    }}
  />

  <div class="row">
    <div class="now">
      <div class="thumb"><Sleeve albumId={track.albumId} title={track.album} artist={track.albumArtist} cover={track.cover} /></div>
      <div class="names">
        <a class="title" href="#/albums/{track.albumId}">{track.title}</a>
        <a class="by" href="#/artists/{track.artistId}">{track.artist}</a>
      </div>
    </div>

    <div class="controls">
      <button onclick={() => player.previous()} aria-label="Précédent">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 5h2.5v14H6zM19 5v14L9.5 12z" /></svg>
      </button>
      <button class={['main', { loading: player.loading }]} onclick={() => player.toggle()} aria-label={player.playing ? 'Pause' : 'Lecture'}>
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d={player.playing ? 'M7 5h3.5v14H7zM13.5 5H17v14h-3.5z' : 'M8 4.5v15L19.5 12z'} />
        </svg>
      </button>
      <button onclick={() => player.next()} disabled={!player.hasNext} aria-label="Suivant">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M15.5 5H18v14h-2.5zM5 5v14l9.5-7z" /></svg>
      </button>
      <span class="time">{clock(shown)} / {clock(player.duration)}</span>
    </div>

    <div class="signal">
      {#if player.error}
        <p class="problem" role="alert">{player.error}</p>
      {:else}
        <p class="readout" aria-label="Format reçu">
          {#if converted}<span class="source">{track.codec} {kbps(track.bitrate)}</span> <span class="source">→</span>{/if}
          {#if player.delivery}{player.delivery.format} {kbps(player.delivery.bitrate)}{/if}
        </p>
      {/if}
      <label>
        <span class="sr-only">Débit maximum</span>
        <select value={player.quality} onchange={(e) => player.setQuality(e.currentTarget.value as Quality)}>
          {#each qualities as q (q)}
            <option value={q}>{q === 'original' ? 'Original' : `${q} kb/s max`}</option>
          {/each}
        </select>
      </label>
      <button class="toggle-queue" aria-expanded={showQueue} aria-controls="queue" onclick={() => (showQueue = !showQueue)}>
        File ({player.queue.length})
      </button>
    </div>
  </div>
</section>

<style>
  .deck {
    --focus: var(--amber);
    position: fixed;
    inset: auto 0 0;
    z-index: 3;
    padding-bottom: env(safe-area-inset-bottom);
    background: var(--deck);
    color: var(--deck-ink);
    color-scheme: dark;
  }
  .seek {
    appearance: none;
    position: absolute;
    bottom: 100%;
    left: 0;
    width: 100%;
    height: 1.25rem;
    margin: 0 0 -0.65rem;
    background: linear-gradient(to right, var(--amber) var(--done), var(--deck-line) var(--done)) center / 100% 4px no-repeat;
    cursor: pointer;
  }
  .seek::-webkit-slider-thumb {
    appearance: none;
    width: 0.85rem;
    height: 0.85rem;
    border-radius: 50%;
    background: var(--amber);
  }
  .seek::-moz-range-thumb {
    width: 0.85rem;
    height: 0.85rem;
    border: 0;
    border-radius: 50%;
    background: var(--amber);
  }
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
    align-items: center;
    gap: 0.5rem 1.5rem;
    padding: 0.9rem clamp(1rem, 4vw, 2.5rem) 0.8rem;
  }
  .now {
    display: flex;
    align-items: center;
    gap: 0.8rem;
    min-width: 0;
  }
  .thumb {
    flex: none;
    width: 2.9rem;
  }
  .names {
    min-width: 0;
  }
  .now a {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .title {
    font-weight: 600;
  }
  .by,
  .time {
    color: var(--deck-muted);
    font-size: 0.92rem;
  }
  .controls {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
  .controls button {
    display: grid;
    place-items: center;
    width: 2.75rem;
    height: 2.75rem;
    border-radius: 50%;
  }
  .controls button:hover:enabled {
    background: var(--deck-line);
  }
  .controls svg {
    width: 1.5rem;
    fill: currentColor;
  }
  .controls .main,
  .controls .main:hover:enabled {
    background: var(--deck-ink);
    color: var(--deck);
  }
  .main.loading {
    animation: pulse 1s ease-in-out infinite alternate;
  }
  @keyframes pulse {
    to {
      opacity: 0.45;
    }
  }
  .time {
    margin-left: 0.4rem;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .signal {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 0.9rem;
    min-width: 0;
  }
  .readout {
    font-family: var(--mono);
    font-size: 0.85rem;
    text-transform: uppercase;
    white-space: nowrap;
    color: var(--amber);
  }
  .source {
    color: var(--deck-muted);
  }
  .problem {
    color: #ff9c8f;
    font-size: 0.92rem;
  }
  select,
  .toggle-queue {
    padding: 0.35rem 0.6rem;
    font-size: 0.92rem;
    white-space: nowrap;
    background: var(--deck);
    border: 1px solid var(--deck-line);
    border-radius: 6px;
  }
  .toggle-queue[aria-expanded='true'] {
    border-color: var(--amber);
  }
  .queue {
    max-height: min(50dvh, 26rem);
    overflow-y: auto;
    padding: 0.9rem clamp(1rem, 4vw, 2.5rem);
    border-bottom: 1px solid var(--deck-line);
  }
  .queue button {
    display: block;
    width: 100%;
    padding: 0.4rem 0;
    overflow: hidden;
    text-align: left;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .queue strong {
    font-weight: 600;
  }
  .queue span {
    color: var(--deck-muted);
  }
  .queue [aria-current='true'] strong {
    color: var(--amber);
  }
  @media (max-width: 64rem) {
    .row {
      grid-template-columns: minmax(0, 1fr) auto;
    }
    .signal {
      grid-column: 1 / -1;
      justify-content: flex-start;
    }
    .readout,
    .problem {
      margin-right: auto;
    }
  }
  @media (max-width: 40rem) {
    .controls {
      gap: 0;
    }
    .time,
    .source {
      display: none;
    }
    .signal {
      gap: 0.5rem;
    }
    .readout {
      font-size: 0.75rem;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .main.loading {
      animation: none;
      opacity: 0.6;
    }
  }
</style>
