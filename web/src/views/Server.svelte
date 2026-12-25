<script lang="ts">
  import { admin, type ServerStatus, type Trashed, type User } from '../lib/api'
  import { bytes, count, moment } from '../lib/format'
  import Users from '../components/Users.svelte'

  let { me }: { me: User } = $props()

  let status = $state.raw<ServerStatus | null>(null)
  let trash = $state.raw<Trashed[]>([])
  let error = $state('')
  let busy = $state(false)

  const load = async () => {
    ;[status, trash] = await Promise.all([admin.status(), admin.trash()])
  }

  async function run(action: () => Promise<unknown>) {
    busy = true
    error = ''
    try {
      await action()
      await load()
    } catch (err) {
      error = (err as Error).message
    }
    busy = false
  }
  void run(async () => {})

  // Suit l'analyse tant qu'elle tourne.
  $effect(() => {
    if (!status?.scan.running) return
    const timer = setTimeout(() => load().catch((err: Error) => (error = err.message)), 1000)
    return () => clearTimeout(timer)
  })

  const trashSize = $derived(trash.reduce((sum, t) => sum + t.size, 0))

  function empty() {
    if (confirm(`Supprimer définitivement ${count(trash.length, 'fichier', 'fichiers')} ?`)) void run(admin.emptyTrash)
  }
</script>

<h1>Serveur</h1>
{#if error}<p class="error" role="alert">{error}</p>{/if}
{#if status}
  <section>
    <h2>Bibliothèque</h2>
    <p>
      {count(status.library.tracks, 'morceau', 'morceaux')}, {count(status.library.albums, 'album', 'albums')}, {count(status.library.artists, 'artiste', 'artistes')}
    </p>
    {#if status.library.missing}
      <p class="muted">{count(status.library.missing, 'morceau masqué, car son fichier a disparu', 'morceaux masqués, car leurs fichiers ont disparu')} du disque.</p>
    {/if}
    <p class="muted" role="status">
      {#if status.scan.running}
        Analyse en cours{status.scan.pending ? ` : ${status.scan.saved + status.scan.failed} sur ${status.scan.pending}` : '…'}
      {:else if status.scan.finishedAt}
        Dernière analyse le {moment(status.scan.finishedAt)}.
      {/if}
    </p>
    {#if status.scan.error}<p class="error">{status.scan.error}</p>{/if}
    {#if status.scan.failed}
      <details>
        <summary>{count(status.scan.failed, 'fichier illisible', 'fichiers illisibles')}</summary>
        <ul>
          {#each status.scan.errors as e (e.path)}<li>{e.path}</li>{/each}
        </ul>
      </details>
    {/if}
    <button class="secondary" onclick={() => run(admin.scan)} disabled={busy || status.scan.running}>Analyser le dossier de musique</button>
  </section>

  <section>
    <h2>Disque</h2>
    <meter min="0" max={status.disk.total} high={status.disk.total * 0.9} value={status.disk.total - status.disk.free}>{bytes(status.disk.total - status.disk.free)}</meter>
    <p>{bytes(status.disk.free)} libres sur {bytes(status.disk.total)}</p>
    <p class="muted">Morceaux convertis gardés en cache : {bytes(status.cache.size)} sur {bytes(status.cache.max)} au plus.</p>
  </section>

  <section>
    <h2>Corbeille</h2>
    {#if trash.length}
      <ul>
        {#each trash as t (t.id)}
          <li class="trashed">
            <span class="path">{t.path} <span class="muted">{bytes(t.size)}, {moment(t.deletedAt)}</span></span>
            <button onclick={() => run(() => admin.restore(t.id))} disabled={busy}>Restaurer</button>
          </li>
        {/each}
      </ul>
      <button class="danger empty" onclick={empty} disabled={busy}>Vider la corbeille ({bytes(trashSize)})</button>
    {:else}
      <p class="muted">Vide.</p>
    {/if}
  </section>
{/if}

<section>
  <h2>Comptes</h2>
  <Users {me} />
</section>

<style>
  section {
    display: grid;
    gap: 0.5rem;
    justify-items: start;
    max-width: 44rem;
    margin-top: 2rem;
  }
  section > :global(ul),
  meter {
    width: 100%;
  }
  meter {
    height: 1rem;
  }
  details li {
    overflow-wrap: anywhere;
  }
  .trashed {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.5rem 0;
    border-bottom: 1px solid var(--line);
  }
  .trashed button {
    flex: none;
    align-self: start;
  }
  .trashed button:hover {
    text-decoration: underline;
  }
  .path {
    min-width: 0;
    overflow-wrap: anywhere;
  }
</style>
