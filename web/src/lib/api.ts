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
  /** Change avec l'image. Absent sans pochette. */
  cover?: string
}

export interface Track {
  id: number
  title: string
  artistId: number
  artist: string
  albumId: number
  album: string
  albumArtist: string
  year?: number
  genre?: string
  trackNo?: number
  discNo?: number
  codec: string
  bitrate: number
  durationMs: number
  /** Pochette de l'album. */
  cover?: string
}

/** Tags à changer. Un champ absent garde sa valeur. */
export interface TagPatch {
  title?: string
  artist?: string
  album?: string
  albumArtist?: string
  genre?: string
  trackNo?: number
  discNo?: number
  year?: number
}

/** Fichier envoyé, en attente d'ajout à la bibliothèque. */
export interface Pending {
  id: number
  name: string
  track: Track
  hasCover: boolean
  duplicates: { track: Track; exact: boolean }[]
}

export interface Session {
  id: number
  device: string
  lastSeenAt: string
  current: boolean
}

export interface ScanStatus {
  running: boolean
  finishedAt?: string
  found: number
  pending: number
  saved: number
  missing: number
  failed: number
  errors: { path: string; error: string }[]
  error?: string
}

export interface ServerStatus {
  disk: { total: number; free: number }
  library: { artists: number; albums: number; tracks: number; missing: number }
  cache: { size: number; max: number }
  scan: ScanStatus
}

export interface Trashed {
  id: string
  path: string
  size: number
  deletedAt: string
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
  /** Change avec le fichier. Vide pendant une conversion. */
  version: string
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

const send = (method: string, path: string, body?: unknown) =>
  request(path, { method, body: body === undefined ? undefined : JSON.stringify(body) })

const page = (offset: number, limit: number) => `limit=${limit}&offset=${offset}`

/**
 * La version change l'adresse quand le fichier change. Sans elle, le navigateur
 * mélange l'ancien fichier et le nouveau, puis refuse de continuer.
 */
export const streamUrl = (id: number, quality: Quality, start = 0, version = '') =>
  `/api/v1/tracks/${id}/stream?quality=${quality}` +
  (start > 0 ? `&start=${start.toFixed(2)}` : '') +
  (version ? `&v=${encodeURIComponent(version)}` : '')

export const coverUrl = (albumId: number, version: string, size: 300 | 1000 = 300) =>
  `/api/v1/albums/${albumId}/cover?size=${size}&v=${version}`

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
      version: headers.get('ETag')?.replaceAll('"', '') ?? '',
    }
  },
  prepare: (id: number, quality: Quality) => request(`/tracks/${id}/prepare?quality=${quality}`, { method: 'POST' }),

  changePassword: (current: string, next: string) => send('PUT', '/me/password', { current, new: next }),
  sessions: () => get<Session[]>('/me/sessions'),
  closeSession: (id: number) => send('DELETE', `/me/sessions/${id}`),
}

/** Réservé aux administrateurs. */
export const admin = {
  users: () => get<User[]>('/admin/users'),
  createUser: (name: string, password: string, isAdmin: boolean) => send('POST', '/admin/users', { name, password, isAdmin }),
  resetPassword: (id: number, password: string) => send('PUT', `/admin/users/${id}/password`, { password }),
  deleteUser: (id: number) => send('DELETE', `/admin/users/${id}`),

  status: () => get<ServerStatus>('/admin/status'),
  scan: () => send('POST', '/admin/scan'),
  trash: () => get<Trashed[]>('/admin/trash'),
  restore: (id: string) => send('POST', `/admin/trash/${id}/restore`),
  emptyTrash: () => send('DELETE', '/admin/trash'),

  edit: async (id: number, patch: TagPatch): Promise<Track> => (await send('PATCH', `/admin/tracks/${id}`, patch)).json(),
  setCover: async (id: number, image: Blob): Promise<Track> =>
    (await request(`/admin/tracks/${id}/cover`, { method: 'PUT', body: image })).json(),
  trashTrack: (id: number) => send('DELETE', `/admin/tracks/${id}`),

  pending: () => get<Pending[]>('/admin/uploads'),
  importUpload: async (id: number, tags: TagPatch, replace = 0): Promise<Track> =>
    (await send('POST', `/admin/uploads/${id}/import`, { tags, replace })).json(),
  discard: (id: number) => send('DELETE', `/admin/uploads/${id}`),

  /** Envoie un fichier. fetch ne dit pas où en est l'envoi, XMLHttpRequest si. */
  upload: (file: File, onprogress: (sent: number) => void) =>
    new Promise<Pending>((resolve, reject) => {
      const xhr = new XMLHttpRequest()
      xhr.open('POST', `/api/v1/admin/uploads?name=${encodeURIComponent(file.name)}`)
      xhr.responseType = 'json'
      xhr.upload.onprogress = (e) => onprogress(e.loaded)
      xhr.onerror = () => reject(new ApiError(0, "L'envoi a été interrompu."))
      xhr.onload = () => {
        if (xhr.status === 201) return resolve(xhr.response)
        if (xhr.status === 401) onSignedOut()
        reject(new ApiError(xhr.status, xhr.response?.error?.message ?? `Erreur ${xhr.status} du serveur.`))
      }
      xhr.send(file)
    }),
}
