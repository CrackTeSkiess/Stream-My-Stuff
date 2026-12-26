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
        <a href="#/add">Ajoute des fichiers FLAC ou MP3</a> depuis ton navigateur. Si tu les as copiés dans le dossier de musique,
        <a href="#/server">lance une analyse</a>.
      {:else}
        L'administrateur n'a pas encore ajouté de musique.
      {/if}
    </p>
  {/snippet}
</Paged>

<style>
  p a {
    text-decoration: underline;
  }
</style>
