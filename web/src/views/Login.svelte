<script lang="ts">
  import { api, type User } from '../lib/api'

  let { onlogin }: { onlogin: (user: User) => void } = $props()
  let name = $state('')
  let password = $state('')
  let error = $state('')
  let busy = $state(false)

  async function submit(event: SubmitEvent) {
    event.preventDefault()
    busy = true
    error = ''
    try {
      onlogin(await api.login(name, password))
    } catch (err) {
      error = (err as Error).message
    }
    busy = false
  }
</script>

<main>
  <form onsubmit={submit}>
    <h1>Stream My Stuff</h1>
    <label>Nom <input bind:value={name} autocomplete="username" autocapitalize="none" required /></label>
    <label>Mot de passe <input type="password" bind:value={password} autocomplete="current-password" required /></label>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <button class="primary" disabled={busy}>Se connecter</button>
  </form>
</main>

<style>
  main {
    min-height: 100dvh;
    display: grid;
    align-content: center;
    padding: 1.5rem clamp(1.5rem, 12vw, 12rem);
  }
  form {
    display: grid;
    gap: 1.1rem;
    max-width: 21rem;
  }
  h1 {
    margin-bottom: 0.5rem;
  }
  label {
    display: grid;
    gap: 0.3rem;
    font-weight: 600;
  }
  input {
    font-weight: 400;
  }
  button {
    justify-self: start;
  }
</style>
