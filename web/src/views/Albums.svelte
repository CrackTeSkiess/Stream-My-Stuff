<script lang="ts">
  import { api } from '../lib/api'
  import AlbumGrid from '../components/AlbumGrid.svelte'
  import Paged from '../components/Paged.svelte'

  let { isAdmin }: { isAdmin: boolean } = $props()
</script>

<h1 class="sr-only">Albums</h1>
<Paged fetchPage={(offset, limit) => api.albums(offset, limit)}>
  {#snippet items(albums)}<AlbumGrid {albums} />{/snippet}
  {#snippet empty()}
    <h2>La bibliothèque est vide</h2>
    <p class="muted">
      {#if isAdmin}
        Copie des fichiers FLAC ou MP3 dans le dossier de musique du serveur, puis redémarre-le.
      {:else}
        L'administrateur n'a pas encore ajouté de musique.
      {/if}
    </p>
  {/snippet}
</Paged>
