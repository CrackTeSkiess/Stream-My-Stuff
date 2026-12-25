export interface User {
  id: number
  name: string
  isAdmin: boolean
}

export interface Artist {
  id: number
  name: string
  albums: number
  tracks: number
}

export interface Album {
  id: number
  title: string
  artistId: number
  artist: string
  year?: number
  tracks: number
  durationMs: number
}

export interface Track {
  id: number
  title: string
  artistId: number
  artist: string
  albumId: number
  album: string
  trackNo?: number
  discNo?: number
  codec: string
  bitrate: number
  durationMs: number
}

export interface SearchResult {
  artists: Artist[]
  albums: Album[]
  tracks: Track[]
}

export const qualities = ['original', '256', '192', '128', '96', '64'] as const
export type Quality = (typeof qualities)[number]

/** Ce que le serveur envoie vraiment pour un morceau et une qualité. */
export interface Delivery {
  format: string
  bitrate: number
  /** Vrai si le fichier est complet : on peut y avancer librement. */
  ranged: boolean
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message)
  }
}

let onSignedOut = () => {}

/** Définit quoi faire quand le serveur n'accepte plus la session. */
export function whenSignedOut(callback: () => void) {
  onSignedOut = callback
}

async function request(path: string, init: RequestInit = {}): Promise<Response> {
  let res: Response
  try {
    res = await fetch('/api/v1' + path, init)
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err
    throw new ApiError(0, 'Le serveur ne répond pas.')
  }
  if (res.ok) return res
  if (res.status === 401 && path !== '/auth/login') onSignedOut()
  const body = await res.json().catch(() => null)
  throw new ApiError(res.status, body?.error?.message ?? `Erreur ${res.status} du serveur.`)
}

const get = async <T>(path: string, signal?: AbortSignal): Promise<T> => (await request(path, { signal })).json()

const page = (offset: number, limit: number) => `limit=${limit}&offset=${offset}`

export const streamUrl = (id: number, quality: Quality, start = 0) =>
  `/api/v1/tracks/${id}/stream?quality=${quality}` + (start > 0 ? `&start=${start.toFixed(2)}` : '')

export const api = {
  me: () => get<User>('/me'),
  async login(name: string, password: string): Promise<User> {
    const res = await request('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ name, password, device: 'Navigateur web' }),
    })
    return (await res.json()).user
  },
  logout: () => request('/auth/logout', { method: 'POST' }),

  artists: (offset: number, limit: number) => get<Artist[]>(`/artists?${page(offset, limit)}`),
  artist: (id: number) => get<Artist>(`/artists/${id}`),
  albums: (offset: number, limit: number, artist = 0) => get<Album[]>(`/albums?artist=${artist}&${page(offset, limit)}`),
  album: (id: number) => get<{ album: Album; tracks: Track[] }>(`/albums/${id}`),
  tracks: (offset: number, limit: number, artist = 0) => get<Track[]>(`/tracks?artist=${artist}&${page(offset, limit)}`),
  search: (q: string, signal?: AbortSignal) => get<SearchResult>(`/search?limit=30&q=${encodeURIComponent(q)}`, signal),

  async delivery(id: number, quality: Quality): Promise<Delivery> {
    const { headers } = await request(`/tracks/${id}/stream?quality=${quality}`, { method: 'HEAD' })
    return {
      format: headers.get('X-Stream-Format') ?? '',
      bitrate: Number(headers.get('X-Stream-Bitrate')),
      ranged: headers.get('Accept-Ranges') === 'bytes',
    }
  },
  prepare: (id: number, quality: Quality) => request(`/tracks/${id}/prepare?quality=${quality}`, { method: 'POST' }),
}
