<script lang="ts">
  import { onDestroy, untrack } from 'svelte'
  import { admin, type Album, type Track } from '../lib/api'
  import { Draft } from '../lib/draft.svelte'
  import { count } from '../lib/format'
  import TagEditor from './TagEditor.svelte'

  interface Props {
    album: Album
    tracks: Track[]
    /** Appelé quand c'est fini, avec l'album où se trouvent maintenant les morceaux. */
    ondone: (albumId: number) => void
  }
  let { album, tracks, ondone }: Props = $props()

  const draft = new Draft(untrack(() => tracks))
  let image = $state.raw<File | null>(null)
  let preview = $state('')
  let progress = $state('')
  let errors = $state<Record<number, string>>({})
  let changed = false // des fichiers ont été modifiés : l'affichage est à refaire

  onDestroy(() => URL.revokeObjectURL(preview))

  function pick(file: File | undefined) {
    if (!file) return
    URL.revokeObjectURL(preview)
    image = file
    preview = URL.createObjectURL(file)
  }

  /** Applique action aux morceaux, l'un après l'autre. */
  async function each(verb: string, list: Track[], action: (t: Track) => Promise<unknown>) {
    errors = {}
    for (const [i, track] of list.entries()) {
      progress = `${verb}, ${i + 1} sur ${list.length}`
      try {
        await action(track)
        changed = true
      } catch (err) {
        errors[track.id] = (err as Error).message
      }
    }
    progress = ''
    return Object.keys(errors).length === 0
  }

  async function save() {
    let albumId = album.id
    const cover = image
    const list = tracks.filter((t) => cover || draft.patch(t.id))
    const ok = await each('Enregistrement', list, async (t) => {
      const patch = draft.patch(t.id)
      if (patch) albumId = (await admin.edit(t.id, patch)).albumId
      if (cover) await admin.setCover(t.id, cover)
    })
    if (ok) ondone(albumId)
  }

  async function trash(list: Track[], what: string) {
    if (!confirm(`Mettre ${what} à la corbeille ?`)) return
    if (await each('Suppression', list, (t) => admin.trashTrack(t.id))) ondone(album.id)
  }
</script>

<fieldset disabled={progress !== ''}>
  <legend class="sr-only">Modifier {album.title}</legend>
  <div class="cover">
    {#if preview}<img src={preview} alt="Nouvelle pochette" />{/if}
    <label class="secondary">
      {preview ? 'Choisir une autre image' : 'Changer la pochette'}
      <input class="sr-only" type="file" accept="image/jpeg,image/png,image/webp" onchange={(e) => pick(e.currentTarget.files?.[0])} />
    </label>
  </div>
  <TagEditor {draft}>
    {#snippet extra(row)}
      <button class="danger" onclick={() => trash(tracks.filter((t) => t.id === row.id), `« ${row.title} »`)}>Supprimer</button>
      {#if errors[row.id]}<p class="error" role="alert">{errors[row.id]}</p>{/if}
    {/snippet}
  </TagEditor>
  <div class="actions">
    <button class="primary" onclick={save}>{progress || 'Enregistrer'}</button>
    <button class="secondary" onclick={() => ondone(changed ? album.id : 0)}>Annuler</button>
    <button class="danger" onclick={() => trash(tracks, `l'album (${count(tracks.length, 'morceau', 'morceaux')})`)}>Supprimer l'album</button>
  </div>
</fieldset>

<style>
  fieldset {
    margin: 0;
    padding: 0;
    border: 0;
    min-width: 0;
  }
  .cover {
    display: flex;
    align-items: center;
    gap: 1rem;
    margin-bottom: 1rem;
  }
  .cover label {
    cursor: pointer;
  }
  .cover label:has(:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  img {
    width: 5rem;
    height: 5rem;
    object-fit: cover;
    border-radius: 3px;
  }
  .danger {
    font-size: 0.92rem;
  }
</style>
