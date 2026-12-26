<script lang="ts">
  import { untrack } from 'svelte'
  import { admin, type Pending, type Track } from '../lib/api'
  import { Draft, type Row } from '../lib/draft.svelte'
  import { count, kbps } from '../lib/format'
  import { uploads } from '../lib/uploads.svelte'
  import TagEditor from './TagEditor.svelte'

  /** Fichiers reçus d'un même album, à corriger puis à ajouter. */
  let { items, onadded }: { items: Pending[]; onadded: (tracks: Track[]) => void } = $props()

  const tracks = () => items.map((p) => ({ ...p.track, id: p.id }))
  const draft = new Draft(untrack(tracks))
  $effect.pre(() => {
    const now = tracks()
    untrack(() => draft.sync(now))
  })

  // Pour les doublons : « skip », « add », ou l'identifiant du morceau à remplacer.
  let choices = $state<Record<number, string>>({})
  let errors = $state<Record<number, string>>({})
  let progress = $state('')

  const choice = (p: Pending) => choices[p.id] ?? (p.duplicates.some((d) => d.exact) ? 'skip' : p.duplicates.length ? '' : 'add')
  const undecided = $derived(items.filter((p) => choice(p) === '').length)
  const kept = $derived(items.filter((p) => choice(p) !== 'skip').length)

  const quality = (t: Track) => `${t.codec.toUpperCase()} ${kbps(t.bitrate)} kb/s`

  async function submit() {
    const batch = [...items]
    const added: Track[] = []
    errors = {}
    for (const [i, p] of batch.entries()) {
      progress = `${i + 1} sur ${batch.length}`
      try {
        const what = choice(p)
        if (what === 'skip') await admin.discard(p.id)
        else added.push(await admin.importUpload(p.id, draft.patch(p.id) ?? {}, Number(what) || 0))
        uploads.remove(p.id)
      } catch (err) {
        errors[p.id] = (err as Error).message
      }
    }
    progress = ''
    if (added.length) onadded(added)
    // Ce qui vient d'être ajouté peut être le doublon d'un fichier encore en attente.
    uploads.refresh().catch(() => {})
  }

  async function discard() {
    if (!confirm(`Abandonner ${count(items.length, 'fichier', 'fichiers')} ? Il faudra les renvoyer pour les ajouter.`)) return
    for (const p of [...items]) {
      try {
        await admin.discard(p.id)
        uploads.remove(p.id)
      } catch (err) {
        errors[p.id] = (err as Error).message
      }
    }
  }
</script>

{#snippet duplicate(row: Row, p?: Pending)}
  {#if p?.duplicates.length}
    <div class="duplicate">
      <p>
        {p.duplicates.some((d) => d.exact) ? 'Déjà dans la bibliothèque.' : 'Ressemble à un morceau de la bibliothèque.'}
        <span class="muted">Fichier envoyé : {quality(p.track)}</span>
      </p>
      <select aria-label="Que faire de {row.title}" value={choice(p)} onchange={(e) => (choices[p.id] = e.currentTarget.value)}>
        <option value="" disabled>Choisir…</option>
        <option value="skip">Ne pas ajouter</option>
        {#each p.duplicates as d (d.track.id)}
          <option value={String(d.track.id)}>Remplacer « {d.track.title} », {d.track.album} ({quality(d.track)})</option>
        {/each}
        <option value="add">Garder les deux</option>
      </select>
    </div>
  {/if}
{/snippet}

<section>
  <fieldset disabled={progress !== ''}>
    <legend class="sr-only">{draft.fields.album}</legend>
    <TagEditor {draft}>
      {#snippet extra(row)}
        {@render duplicate(row, items.find((p) => p.id === row.id))}
        {#if errors[row.id]}<p class="error" role="alert">{errors[row.id]}</p>{/if}
      {/snippet}
    </TagEditor>
    <div class="actions">
      <button class="primary" onclick={submit} disabled={undecided > 0}>
        {#if progress}Ajout en cours, {progress}
        {:else if kept}Ajouter {count(kept, 'morceau', 'morceaux')}
        {:else}Ne rien ajouter{/if}
      </button>
      <button class="danger" onclick={discard}>Abandonner</button>
      {#if undecided}<span class="muted">Choisis d'abord quoi faire de {count(undecided, 'doublon possible', 'doublons possibles')}.</span>{/if}
    </div>
  </fieldset>
</section>

<style>
  section {
    padding: 1.6rem 0;
    border-top: 1px solid var(--line);
  }
  fieldset {
    margin: 0;
    padding: 0;
    border: 0;
    min-width: 0;
  }
  .duplicate {
    display: grid;
    gap: 0.4rem;
    padding: 0.6rem 0.8rem;
    margin-bottom: 0.3rem;
    font-size: 0.92rem;
    background: var(--hover);
    border-radius: 6px;
  }
  select {
    max-width: 100%;
    padding: 0.4rem 0.6rem;
    background: var(--raised);
    border: 1px solid var(--line);
    border-radius: 6px;
  }
</style>
