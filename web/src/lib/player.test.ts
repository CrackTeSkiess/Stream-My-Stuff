import { beforeEach, expect, test, vi } from 'vitest'
import { api, type Delivery, type Track } from './api'
import { Player } from './player.svelte'

/** Imite un élément <audio>, en gardant l'ordre réel des événements. */
class FakeAudio extends EventTarget {
  paused = true
  ended = false
  duration = NaN
  currentTime = 0
  preload = ''
  error: object | null = null
  loads: string[] = []
  #src: string | null = null

  set src(url: string) {
    this.#src = url
    this.loads.push(url)
    this.paused = true
    this.ended = false
    this.currentTime = 0
    this.error = null
  }
  getAttribute() {
    return this.#src
  }
  removeAttribute() {
    this.#src = null
  }
  load() {}
  async play() {
    this.paused = false
  }
  pause() {
    if (this.paused) return
    this.paused = true
    queueMicrotask(() => this.fire('pause'))
  }
  fire(name: string) {
    this.dispatchEvent(new Event(name))
  }
  /** Une panne met l'élément en pause juste après l'événement « error ». */
  fail() {
    this.error = {}
    this.fire('error')
    this.paused = true
    this.fire('pause')
  }
  /** Le flux arrive et la lecture commence. */
  arrive(duration = Infinity) {
    this.duration = duration
    this.fire('loadedmetadata')
    if (!this.paused) this.fire('playing')
  }
  at(seconds: number) {
    this.currentTime = seconds
    this.fire('timeupdate')
  }
}

const track = (id: number) => ({ id, title: `t${id}`, durationMs: 200_000 }) as Track
const live: Delivery = { format: 'opus', bitrate: 128_000, ranged: false, version: '' }
const whole: Delivery = { ...live, ranged: true }
const flush = () => new Promise((done) => setTimeout(done))

let audio: FakeAudio
let player: Player
const delivery = vi.spyOn(api, 'delivery')
const prepare = vi.spyOn(api, 'prepare')

beforeEach(() => {
  vi.stubGlobal('localStorage', { getItem: () => '128', setItem: () => {} })
  delivery.mockReset().mockResolvedValue(live)
  prepare.mockReset().mockResolvedValue(new Response())
  audio = new FakeAudio()
  player = new Player(audio as unknown as HTMLAudioElement)
})

async function play(d: Delivery, duration?: number) {
  delivery.mockResolvedValue(d)
  player.playAll([track(1), track(2)])
  await flush()
  audio.arrive(duration)
}

test('joue, prépare le suivant et y passe à la fin', async () => {
  await play(live)
  expect(player.playing && !player.loading).toBe(true)
  expect(prepare).toHaveBeenCalledExactlyOnceWith(2, '128')
  audio.ended = true
  audio.fire('pause')
  audio.fire('ended')
  await flush()
  audio.arrive()
  expect(player.track?.id).toBe(2)
  expect(player.playing).toBe(true)
  audio.ended = true
  audio.fire('ended')
  expect(player.playing).toBe(false)
  player.toggle() // relance depuis le début, pas depuis la fin du flux
  await flush()
  expect(audio.loads.at(-1)).toBe('/api/v1/tracks/2/stream?quality=128')
})

test('avance dans un fichier complet sans le recharger', async () => {
  await play(whole, 200)
  player.seek(90)
  expect(audio.currentTime).toBe(90)
  expect(audio.loads).toHaveLength(1)
})

test('avance dans une conversion en redemandant la suite', async () => {
  await play(live)
  player.seek(90)
  audio.at(3) // ancien flux, à ignorer
  expect(player.position).toBe(90)
  await flush()
  expect(audio.loads.at(-1)).toContain('start=90.00')
  audio.arrive()
  audio.at(2)
  expect(player.position).toBe(92)
  expect(player.playing).toBe(true)
})

test('reconnaît un fichier devenu complet entre-temps', async () => {
  await play(live)
  player.seek(90)
  await flush()
  audio.arrive(200)
  expect(audio.currentTime).toBe(90)
  audio.at(91)
  expect(player.position).toBe(91)
  player.seek(20)
  expect(audio.currentTime).toBe(20)
})

test('change de qualité à la même position, même en pause', async () => {
  await play(whole, 200)
  audio.at(50)
  player.toggle()
  await flush()
  delivery.mockResolvedValue(live)
  player.setQuality('64')
  await flush()
  audio.arrive()
  expect(audio.loads.at(-1)).toBe('/api/v1/tracks/1/stream?quality=64&start=50.00')
  expect(player.position).toBe(50)
  expect(player.playing || player.loading || !audio.paused).toBe(false)
})

test('mettre en pause pendant le chargement est respecté', async () => {
  player.playAll([track(1)])
  player.toggle()
  await flush()
  audio.arrive()
  expect(audio.paused && !player.playing && !player.loading).toBe(true)
  player.toggle()
  expect(audio.paused).toBe(false)
})

test('seule la dernière demande compte', async () => {
  let answer = (_: Delivery) => {}
  delivery.mockReturnValueOnce(new Promise((done) => (answer = done)))
  player.playAll([track(1), track(2)])
  player.next()
  await flush()
  answer(live)
  await flush()
  expect(audio.loads).toEqual(['/api/v1/tracks/2/stream?quality=128'])
})

test('reprend après une coupure, puis abandonne', async () => {
  await play(live)
  audio.at(40)
  audio.fail()
  await flush()
  expect(audio.loads.at(-1)).toContain('start=40.00')
  audio.arrive()
  expect(player.playing && !audio.paused).toBe(true)
  audio.fail()
  await flush()
  expect(audio.loads).toHaveLength(2)
  expect(player.error).not.toBe('')
  expect(player.playing).toBe(false)
  player.toggle()
  await flush()
  expect(audio.loads).toHaveLength(3)
  expect(player.error).toBe('')
})

test('un fichier modifié pendant la lecture est rechargé à une autre adresse', async () => {
  await play({ ...whole, version: 'a' }, 200)
  delivery.mockResolvedValue({ ...whole, version: 'b' })
  player.seek(90)
  audio.fail()
  await flush()
  audio.arrive(200)
  expect(audio.loads.at(-1)).toMatch(/v=b$/)
  expect(audio.currentTime).toBe(90)
  expect(player.playing && !audio.paused).toBe(true)
})

test("une pause venue de l'extérieur est prise en compte", async () => {
  await play(whole, 200)
  audio.pause()
  await flush()
  expect(player.playing).toBe(false)
})
