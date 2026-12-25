<script lang="ts">
  import { api, ApiError, whenSignedOut, type User } from './lib/api'
  import { player } from './lib/playback'
  import { route, showSearch } from './lib/router.svelte'
  import Deck from './components/Deck.svelte'
  import Login from './views/Login.svelte'
  import Albums from './views/Albums.svelte'
  import AlbumPage from './views/Album.svelte'
  import Artists from './views/Artists.svelte'
  import ArtistPage from './views/Artist.svelte'
  import Tracks from './views/Tracks.svelte'
  import Search from './views/Search.svelte'

  let user = $state<User | null>(null)
  let ready = $state(false)
  let problem = $state('')

  function signedOut() {
    player.stop()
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

  const sections = [
    { href: '#/albums', view: 'albums', label: 'Albums' },
    { href: '#/artists', view: 'artists', label: 'Artistes' },
    { href: '#/tracks', view: 'tracks', label: 'Morceaux' },
  ]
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
    <nav aria-label="Bibliothèque">
      {#each sections as s (s.view)}
        <a href={s.href} aria-current={route.view === s.view ? 'page' : undefined}>{s.label}</a>
      {/each}
    </nav>
    <input
      type="search"
      aria-label="Rechercher"
      placeholder="Rechercher"
      value={route.view === 'search' ? route.q : ''}
      oninput={(e) => showSearch(e.currentTarget.value)}
    />
    <button class="account" onclick={signOut}>Déconnecter <span>{user.name}</span></button>
  </header>
  <main class={{ 'with-deck': player.track }}>
    {#if route.view === 'search'}
      <Search q={route.q} />
    {:else}
      {#key `${route.view}/${route.id}`}
        {#if route.view === 'albums' && route.id}
          <AlbumPage id={route.id} />
        {:else if route.view === 'artists' && route.id}
          <ArtistPage id={route.id} />
        {:else if route.view === 'artists'}
          <Artists />
        {:else if route.view === 'tracks'}
          <Tracks />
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
    padding: 0.45rem 0.8rem;
    background: var(--raised);
    border: 1px solid var(--line);
    border-radius: 6px;
  }
  .account {
    margin-left: auto;
    padding: 0.35rem 0;
    color: var(--muted);
    font-size: 0.9rem;
  }
  .account:hover {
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
    header {
      column-gap: 1rem;
    }
    nav {
      gap: 1rem;
    }
    .account span {
      display: none;
    }
    input {
      order: 1;
      flex-basis: 100%;
      max-width: none;
    }
  }
</style>
