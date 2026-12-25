<script lang="ts">
  import { api, ApiError, whenSignedOut, type User } from './lib/api'
  import { player } from './lib/playback'
  import { route, showSearch } from './lib/router.svelte'
  import { uploads } from './lib/uploads.svelte'
  import Deck from './components/Deck.svelte'
  import Login from './views/Login.svelte'
  import Albums from './views/Albums.svelte'
  import AlbumPage from './views/Album.svelte'
  import Artists from './views/Artists.svelte'
  import ArtistPage from './views/Artist.svelte'
  import Tracks from './views/Tracks.svelte'
  import Search from './views/Search.svelte'
  import Add from './views/Add.svelte'
  import Server from './views/Server.svelte'
  import Account from './views/Account.svelte'

  let user = $state<User | null>(null)
  let ready = $state(false)
  let problem = $state('')

  function signedOut() {
    player.stop()
    uploads.clear()
    user = null
  }
  whenSignedOut(signedOut)

  async function start() {
    problem = ''
    try {
      user = await api.me()
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 401)) problem = (err as Error).message
    }
    ready = true
  }
  void start()

  async function signOut() {
    try {
      await api.logout()
      signedOut()
    } catch (err) {
      // Session toujours ouverte : ne pas faire croire le contraire.
      if (user) alert('Déconnexion impossible. ' + (err as Error).message)
    }
  }

  const sections = $derived([
    { view: 'albums', label: 'Albums' },
    { view: 'artists', label: 'Artistes' },
    { view: 'tracks', label: 'Morceaux' },
    ...(user?.isAdmin
      ? [
          { view: 'add', label: 'Ajouter' },
          { view: 'server', label: 'Serveur' },
        ]
      : []),
  ])
</script>

{#if problem}
  <main class="alone">
    <p class="error" role="alert">{problem}</p>
    <button class="secondary" onclick={start}>Réessayer</button>
  </main>
{:else if ready && !user}
  <Login onlogin={(u) => (user = u)} />
{:else if user}
  <header>
    <nav aria-label="Sections">
      {#each sections as s (s.view)}
        <a href="#/{s.view}" aria-current={route.view === s.view ? 'page' : undefined}>{s.label}</a>
      {/each}
    </nav>
    <input
      type="search"
      aria-label="Rechercher"
      placeholder="Rechercher"
      value={route.view === 'search' ? route.q : ''}
      oninput={(e) => showSearch(e.currentTarget.value)}
    />
    <a class="account" href="#/account" aria-label="Mon compte, {user.name}" aria-current={route.view === 'account' ? 'page' : undefined}>{user.name}</a>
  </header>
  <main class={{ 'with-deck': player.track }}>
    {#if route.view === 'search'}
      <Search q={route.q} />
    {:else}
      {#key `${route.view}/${route.id}`}
        {#if route.view === 'albums' && route.id}
          <AlbumPage id={route.id} isAdmin={user.isAdmin} />
        {:else if route.view === 'artists' && route.id}
          <ArtistPage id={route.id} />
        {:else if route.view === 'artists'}
          <Artists />
        {:else if route.view === 'tracks'}
          <Tracks />
        {:else if route.view === 'account'}
          <Account {user} onsignout={signOut} />
        {:else if route.view === 'add' && user.isAdmin}
          <Add />
        {:else if route.view === 'server' && user.isAdmin}
          <Server me={user} />
        {:else}
          <Albums isAdmin={user.isAdmin} />
        {/if}
      {/key}
    {/if}
  </main>
  {#if player.track}<Deck track={player.track} />{/if}
{/if}

<style>
  header {
    position: sticky;
    top: 0;
    z-index: 2;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.6rem 1.5rem;
    padding: 0.7rem clamp(1rem, 4vw, 2.5rem);
    background: var(--paper);
    border-bottom: 1px solid var(--line);
  }
  nav {
    display: flex;
    gap: 1.3rem;
    font-weight: 600;
  }
  nav a {
    padding: 0.35rem 0;
    color: var(--muted);
    border-bottom: 2px solid transparent;
  }
  nav a:hover {
    color: var(--ink);
    text-decoration: none;
  }
  nav a[aria-current] {
    color: var(--ink);
    border-color: var(--accent);
  }
  input {
    flex: 1 1 12rem;
    max-width: 26rem;
  }
  .account {
    max-width: 10rem;
    margin-left: auto;
    padding: 0.35rem 0;
    overflow: hidden;
    color: var(--muted);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .account:hover,
  .account[aria-current] {
    color: var(--ink);
  }
  main {
    padding: 1.8rem clamp(1rem, 4vw, 2.5rem) 3rem;
    max-width: 88rem;
  }
  .with-deck {
    padding-bottom: 12rem;
  }
  .alone {
    display: grid;
    justify-items: start;
    gap: 1rem;
  }
  @media (max-width: 40rem) {
    nav {
      flex-basis: 100%;
      justify-content: space-between;
      gap: 0.5rem;
      font-size: 0.95rem;
    }
    input {
      flex-basis: 8rem;
      max-width: none;
    }
  }
</style>
