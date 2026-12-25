// Adresses de la forme #/albums/12 : le serveur n'a pas à les connaître.
function parse() {
  const [path = '', query = ''] = location.hash.replace(/^#\/?/, '').split('?')
  const [view = '', id = ''] = path.split('/')
  return { view: view || 'albums', id: Number(id) || 0, q: new URLSearchParams(query).get('q') ?? '' }
}

export const route = $state(parse())

addEventListener('hashchange', () => {
  const before = `${route.view}/${route.id}`
  Object.assign(route, parse())
  if (`${route.view}/${route.id}` !== before) scrollTo(0, 0)
})

export function showSearch(q: string) {
  const target = '#/search?q=' + encodeURIComponent(q)
  // Pas une entrée d'historique par lettre tapée.
  if (route.view === 'search') location.replace(target)
  else location.hash = target
}
