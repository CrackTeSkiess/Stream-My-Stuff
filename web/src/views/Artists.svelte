<script lang="ts">
  import { api } from '../lib/api'
  import ArtistList from '../components/ArtistList.svelte'
  import Paged from '../components/Paged.svelte'
</script>

<h1 class="sr-only">Artistes</h1>
<Paged fetchPage={api.artists}>
  {#snippet items(artists)}<ArtistList {artists} />{/snippet}
  {#snippet empty()}<p class="muted">Aucun artiste.</p>{/snippet}
</Paged>
