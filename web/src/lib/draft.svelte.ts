import type { TagPatch, Track } from './api'

export interface Row {
  id: number
  title: string
  artist: string
  discNo: number | null
  trackNo: number | null
}

type AlbumFields = { album: string; albumArtist: string; genre: string; year: number | null }

/** Valeur partagée par tous les morceaux, ou rien s'ils diffèrent. */
function common<T>(tracks: Track[], read: (t: Track) => T, none: T): T {
  const [first, ...rest] = tracks.map(read)
  return first !== undefined && rest.every((v) => v === first) ? first : none
}

const albumFields = (tracks: Track[]): AlbumFields => ({
  album: common(tracks, (t) => t.album, ''),
  albumArtist: common(tracks, (t) => t.albumArtist, ''),
  genre: common(tracks, (t) => t.genre ?? '', ''),
  year: common(tracks, (t) => t.year ?? null, null),
})

/** Modifications en cours sur un groupe de morceaux, pas encore envoyées. */
export class Draft {
  fields = $state<AlbumFields>(albumFields([]))
  rows = $state<Row[]>([])
  private tracks: Track[] = []
  private initial = albumFields([])

  constructor(tracks: Track[]) {
    this.sync(tracks)
  }

  /** Suit l'arrivée ou le départ de morceaux sans perdre ce qui a été saisi. */
  sync(tracks: Track[]) {
    const next = albumFields(tracks)
    const { fields, initial } = this
    if (fields.album === initial.album) fields.album = next.album
    if (fields.albumArtist === initial.albumArtist) fields.albumArtist = next.albumArtist
    if (fields.genre === initial.genre) fields.genre = next.genre
    if (fields.year === initial.year) fields.year = next.year
    this.initial = next
    this.tracks = tracks
    this.rows = tracks.map(
      (t) =>
        this.rows.find((r) => r.id === t.id) ?? {
          id: t.id,
          title: t.title,
          artist: t.artist === next.albumArtist ? fields.albumArtist : t.artist,
          discNo: t.discNo ?? null,
          trackNo: t.trackNo ?? null,
        },
    )
  }

  /** Les morceaux de l'artiste de l'album changent d'artiste avec lui. */
  setAlbumArtist(name: string) {
    for (const row of this.rows) if (row.artist === this.fields.albumArtist) row.artist = name
    this.fields.albumArtist = name
  }

  /** Tags à changer pour un morceau, ou null s'il n'y en a pas. */
  patch(id: number): TagPatch | null {
    const track = this.tracks.find((t) => t.id === id)
    const row = this.rows.find((r) => r.id === id)
    if (!track || !row) return null
    const { fields, initial } = this
    const patch: TagPatch = {}
    if (row.title !== track.title) patch.title = row.title
    if (row.artist !== track.artist) patch.artist = row.artist
    if ((row.trackNo ?? 0) !== (track.trackNo ?? 0)) patch.trackNo = row.trackNo ?? 0
    if ((row.discNo ?? 0) !== (track.discNo ?? 0)) patch.discNo = row.discNo ?? 0
    // Un champ d'album resté vide parce que les morceaux diffèrent n'y touche pas.
    if (fields.album !== initial.album) patch.album = fields.album
    if (fields.albumArtist !== initial.albumArtist) patch.albumArtist = fields.albumArtist
    if (fields.genre !== initial.genre) patch.genre = fields.genre
    if (fields.year !== initial.year) patch.year = fields.year ?? 0
    return Object.keys(patch).length ? patch : null
  }
}
