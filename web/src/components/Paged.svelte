<script lang="ts" generics="T extends { id: number }">
  import type { Snippet } from 'svelte'

  /** Affiche une longue liste, chargée au fur et à mesure du défilement. */
  let {
    fetchPage,
    items: show,
    empty,
  }: {
    fetchPage: (offset: number, limit: number) => Promise<T[]>
    items: Snippet<[T[]]>
    empty?: Snippet
  } = $props()

  const size = 100
  let items = $state.raw<T[]>([])
  let offset = 0
  let complete = $state(false)
  let loading = $state(false)
  let error = $state('')

  async function more() {
    if (loading || complete) return
    loading = true
    error = ''
    try {
      const page = await fetchPage(offset, size)
      offset += page.length
      // La bibliothèque peut changer entre deux pages et décaler la liste.
      const known = new Set(items.map((item) => item.id))
      items = [...items, ...page.filter((item) => !known.has(item.id))]
      complete = page.length < size
    } catch (err) {
      error = (err as Error).message
    }
    loading = false
  }

  function atEnd(node: HTMLElement) {
    const observer = new IntersectionObserver(([entry]) => entry?.isIntersecting && void more(), { rootMargin: '600px' })
    observer.observe(node)
    return () => observer.disconnect()
  }
</script>

{#if items.length}
  {@render show(items)}
{:else if complete}
  {@render empty?.()}
{/if}
{#if error}
  <p class="error" role="alert">{error}</p>
  <button class="secondary" onclick={more}>Réessayer</button>
{:else if !complete}
  <!-- Recréé après chaque page, pour continuer si l'écran n'est pas rempli. -->
  {#key items}<div {@attach atEnd}></div>{/key}
{/if}
