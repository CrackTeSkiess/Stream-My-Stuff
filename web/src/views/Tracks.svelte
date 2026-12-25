<script lang="ts">
  import { api } from '../lib/api'
  import Paged from '../components/Paged.svelte'
  import TrackList from '../components/TrackList.svelte'
</script>

<h1 class="sr-only">Morceaux</h1>
<Paged fetchPage={(offset, limit) => api.tracks(offset, limit)}>
  {#snippet items(tracks)}<TrackList {tracks} />{/snippet}
  {#snippet empty()}<p class="muted">Aucun morceau.</p>{/snippet}
</Paged>
