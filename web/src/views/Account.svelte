<script lang="ts">
  import { api, type Session, type User } from '../lib/api'
  import { moment } from '../lib/format'

  let { user, onsignout }: { user: User; onsignout: () => void } = $props()

  let sessions = $state.raw<Session[]>([])
  let current = $state('')
  let next = $state('')
  let message = $state('')
  let error = $state('')

  const show = (err: unknown) => (error = (err as Error).message)
  const load = () => api.sessions().then((list) => (sessions = list), show)
  void load()

  async function change(event: SubmitEvent) {
    event.preventDefault()
    message = error = ''
    try {
      await api.changePassword(current, next)
      current = next = ''
      message = 'Mot de passe changé. Les autres appareils ont été déconnectés.'
      await load()
    } catch (err) {
      show(err)
    }
  }

  async function close(id: number) {
    message = error = ''
    try {
      await api.closeSession(id)
    } catch (err) {
      show(err)
    }
    await load()
  }
</script>

<h1>{user.name}</h1>
<button class="secondary out" onclick={onsignout}>Se déconnecter</button>
{#if error}<p class="error" role="alert">{error}</p>{/if}
{#if message}<p role="status">{message}</p>{/if}

<section>
  <h2>Changer de mot de passe</h2>
  <form onsubmit={change}>
    <input class="sr-only" autocomplete="username" value={user.name} readonly tabindex="-1" aria-hidden="true" />
    <label class="field">Mot de passe actuel <input type="password" bind:value={current} autocomplete="current-password" required /></label>
    <label class="field">
      Nouveau mot de passe, 8 caractères au moins
      <input type="password" bind:value={next} autocomplete="new-password" minlength="8" required />
    </label>
    <button class="primary">Changer</button>
  </form>
</section>

<section>
  <h2>Appareils connectés</h2>
  <ul>
    {#each sessions as s (s.id)}
      <li>
        <span>{s.device} <span class="muted">{s.current ? 'cet appareil' : `vu le ${moment(s.lastSeenAt)}`}</span></span>
        {#if !s.current}<button class="danger" onclick={() => close(s.id)}>Déconnecter</button>{/if}
      </li>
    {/each}
  </ul>
</section>

<style>
  .out {
    margin: 1rem 0;
  }
  section {
    max-width: 34rem;
    margin-top: 2rem;
  }
  h2 {
    margin-bottom: 0.9rem;
  }
  form {
    display: grid;
    gap: 0.9rem;
    justify-items: start;
    max-width: 21rem;
  }
  form label {
    width: 100%;
  }
  li {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.6rem 0;
    border-bottom: 1px solid var(--line);
  }
</style>
