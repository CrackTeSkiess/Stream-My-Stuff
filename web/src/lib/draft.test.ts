import { expect, test } from 'vitest'
import type { Track } from './api'
import { Draft } from './draft.svelte'

const track = (id: number, more: Partial<Track> = {}) =>
  ({ id, title: `t${id}`, artist: 'Zoé', album: 'Al', albumArtist: 'Zoé', year: 1999, trackNo: id, ...more }) as Track

test('sans saisie, rien ne change', () => {
  const draft = new Draft([track(1), track(2, { genre: 'Rock', album: 'Autre' })])
  expect(draft.fields).toEqual({ album: '', albumArtist: 'Zoé', genre: '', year: 1999 })
  expect(draft.patch(1)).toBeNull()
  expect(draft.patch(2)).toBeNull()
})

test("l'artiste de l'album entraîne les morceaux qui le partagent", () => {
  const draft = new Draft([track(1), track(2, { artist: 'Invité' })])
  draft.setAlbumArtist('Léo')
  expect(draft.patch(1)).toEqual({ albumArtist: 'Léo', artist: 'Léo' })
  expect(draft.patch(2)).toEqual({ albumArtist: 'Léo' })
})

test('vider une année ou un numéro les efface', () => {
  const draft = new Draft([track(1)])
  draft.fields.year = null
  draft.rows[0]!.trackNo = null
  expect(draft.patch(1)).toEqual({ year: 0, trackNo: 0 })
})

test("un morceau qui arrive ne fait pas perdre la saisie", () => {
  const draft = new Draft([track(1)])
  draft.fields.album = 'Corrigé'
  draft.setAlbumArtist('Léo')
  draft.rows[0]!.title = 'Un'
  draft.sync([track(1), track(2, { year: 2000 })])
  expect(draft.fields).toEqual({ album: 'Corrigé', albumArtist: 'Léo', genre: '', year: null })
  expect(draft.patch(1)).toEqual({ album: 'Corrigé', albumArtist: 'Léo', artist: 'Léo', title: 'Un' })
  expect(draft.patch(2)).toEqual({ album: 'Corrigé', albumArtist: 'Léo', artist: 'Léo' })
  draft.sync([track(2)])
  expect(draft.rows.map((r) => r.id)).toEqual([2])
})
