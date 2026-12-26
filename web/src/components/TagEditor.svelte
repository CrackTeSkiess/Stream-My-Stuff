<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { Draft, Row } from '../lib/draft.svelte'

  /** Champs d'un album et de ses morceaux. extra complète chaque ligne. */
  let { draft, extra }: { draft: Draft; extra?: Snippet<[Row]> } = $props()
</script>

<div class="album">
  <label class="field wide">Album <input bind:value={draft.fields.album} placeholder="Plusieurs albums" /></label>
  <label class="field wide">
    Artiste de l'album
    <input
      value={draft.fields.albumArtist}
      placeholder="Plusieurs artistes"
      oninput={(e) => draft.setAlbumArtist(e.currentTarget.value)}
    />
  </label>
  <label class="field">Année <input type="number" min="0" max="9999" bind:value={draft.fields.year} /></label>
  <label class="field">Genre <input bind:value={draft.fields.genre} /></label>
</div>

<ol>
  <li class="head" aria-hidden="true"><span>Disque</span><span>Piste</span><span>Titre</span><span>Artiste</span></li>
  {#each draft.rows as row (row.id)}
    <li>
      <input type="number" min="0" max="999" bind:value={row.discNo} aria-label="Disque de {row.title}" />
      <input type="number" min="0" max="999" bind:value={row.trackNo} aria-label="Piste de {row.title}" />
      <input class="title" bind:value={row.title} aria-label="Titre" />
      <input class="artist" bind:value={row.artist} aria-label="Artiste de {row.title}" />
      {#if extra}<div class="extra">{@render extra(row)}</div>{/if}
    </li>
  {/each}
</ol>

<style>
  .album {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(8rem, 1fr));
    gap: 0.8rem;
  }
  .wide {
    grid-column: span 2;
  }
  ol {
    margin: 1.2rem 0;
  }
  li {
    display: grid;
    grid-template-columns: 4rem 4rem minmax(0, 3fr) minmax(0, 2fr);
    gap: 0.3rem 0.5rem;
    align-items: center;
    padding: 0.3rem 0;
  }
  .head {
    font-size: 0.92rem;
    font-weight: 600;
  }
  .extra {
    grid-column: 3 / -1;
  }
  .extra:empty {
    display: none;
  }
  @media (max-width: 40rem) {
    .head :last-child {
      display: none;
    }
    li {
      grid-template-columns: 3.5rem 3.5rem minmax(0, 1fr);
      padding: 0.6rem 0;
      border-bottom: 1px solid var(--line);
    }
    .artist,
    .extra {
      grid-column: 3;
    }
  }
</style>
