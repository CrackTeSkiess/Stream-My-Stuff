<script lang="ts">
  import { admin, type User } from '../lib/api'

  let { me }: { me: User } = $props()

  let users = $state.raw<User[]>([])
  let name = $state('')
  let password = $state('')
  let isAdmin = $state(false)
  let resetting = $state(0) // compte dont on change le mot de passe
  let fresh = $state('')
  let message = $state('')
  let error = $state('')

  const load = async () => (users = await admin.users())
  void run(load)

  async function run(action: () => Promise<unknown>, done = '') {
    message = error = ''
    try {
      await action()
      message = done
      return true
    } catch (err) {
      error = (err as Error).message
      return false
    }
  }

  async function create(event: SubmitEvent) {
    event.preventDefault()
    const created = await run(async () => {
      await admin.createUser(name, password, isAdmin)
      await load()
    }, `Compte « ${name} » créé.`)
    if (created) {
      name = password = ''
      isAdmin = false
    }
  }

  async function reset(event: SubmitEvent, user: User) {
    event.preventDefault()
    if (await run(() => admin.resetPassword(user.id, fresh), `Mot de passe de « ${user.name} » changé. Ses appareils ont été déconnectés.`)) resetting = 0
  }

  async function remove(user: User) {
    if (!confirm(`Supprimer le compte « ${user.name} » ?`)) return
    await run(async () => {
      await admin.deleteUser(user.id)
      await load()
    })
  }
</script>

{#if error}<p class="error" role="alert">{error}</p>{/if}
{#if message}<p role="status">{message}</p>{/if}
<ul>
  {#each users as user (user.id)}
    <li>
      <span>{user.name} <span class="muted">{user.isAdmin ? 'administrateur' : 'auditeur'}</span></span>
      {#if user.id !== me.id}
        <span class="actions">
          <button
            onclick={() => {
              resetting = resetting === user.id ? 0 : user.id
              fresh = ''
            }}>Changer le mot de passe</button
          >
          <button class="danger" onclick={() => remove(user)}>Supprimer</button>
        </span>
      {/if}
      {#if resetting === user.id}
        <form onsubmit={(e) => reset(e, user)}>
          <input type="password" bind:value={fresh} autocomplete="new-password" minlength="8" required aria-label="Nouveau mot de passe de {user.name}" placeholder="8 caractères au moins" />
          <button class="secondary">Valider</button>
        </form>
      {/if}
    </li>
  {/each}
</ul>
<form class="new" onsubmit={create}>
  <label class="field">Nom <input bind:value={name} autocomplete="off" maxlength="50" required /></label>
  <label class="field">Mot de passe <input type="password" bind:value={password} autocomplete="new-password" minlength="8" required /></label>
  <label class="check"><input type="checkbox" bind:checked={isAdmin} /> Administrateur</label>
  <button class="primary">Créer le compte</button>
</form>

<style>
  li {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0.4rem 1rem;
    padding: 0.6rem 0;
    border-bottom: 1px solid var(--line);
  }
  li form {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    width: 100%;
  }
  li .actions button:hover {
    text-decoration: underline;
  }
  .new {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: 0.9rem;
    margin-top: 1.2rem;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    padding-bottom: 0.55rem;
  }
</style>
