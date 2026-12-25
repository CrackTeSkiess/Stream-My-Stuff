import { api, ApiError, qualities, streamUrl, type Delivery, type Quality, type Track } from './api'

const QUALITY_KEY = 'quality'

function savedQuality(): Quality {
  const saved = localStorage.getItem(QUALITY_KEY)
  return qualities.find((q) => q === saved) ?? 'original'
}

/**
 * Lecteur et file d'attente.
 *
 * Un morceau en cours de conversion arrive comme un flux dans lequel on ne peut
 * pas avancer. Dans ce cas on redemande le flux à partir de la position voulue,
 * et `offset` retient à quel instant du morceau il commence.
 */
export class Player {
  queue = $state.raw<Track[]>([])
  index = $state(-1)
  /** Ce que l'utilisateur veut : reste vrai pendant un chargement. */
  playing = $state(false)
  loading = $state(false)
  position = $state(0)
  quality = $state<Quality>(savedQuality())
  delivery = $state.raw<Delivery | null>(null)
  error = $state('')

  private offset = 0
  private startAt = 0
  private switching = false // l'élément audio ne correspond pas encore à la demande
  private ownPauses = 0 // pauses provoquées ici, à ne pas prendre pour une demande
  private attempt = 0 // change à chaque chargement, pour ignorer les réponses périmées
  private retriedAt: number | null = null // position de la dernière reprise après coupure

  constructor(private audio: HTMLAudioElement) {
    audio.preload = 'auto'
    audio.addEventListener('loadedmetadata', () => this.settle())
    audio.addEventListener('timeupdate', () => {
      if (!this.switching) this.position = this.offset + audio.currentTime
    })
    audio.addEventListener('playing', () => (this.loading = false))
    audio.addEventListener('waiting', () => (this.loading = this.playing))
    audio.addEventListener('pause', () => {
      if (this.ownPauses > 0) this.ownPauses--
      else if (audio.error) return // une panne met aussi en pause : recover s'en occupe
      else if (!audio.ended) this.playing = this.loading = false // casque débranché, par exemple
    })
    audio.addEventListener('ended', () => {
      if (this.hasNext) this.jump(this.index + 1)
      else this.playing = this.loading = false
    })
    audio.addEventListener('error', () => this.recover())
  }

  get track(): Track | undefined {
    return this.queue[this.index]
  }

  /** Durée en secondes. Celle du flux est fausse pendant une conversion. */
  get duration(): number {
    return (this.track?.durationMs ?? 0) / 1000
  }

  get hasNext(): boolean {
    return this.index + 1 < this.queue.length
  }

  playAll(tracks: Track[], index = 0) {
    this.queue = [...tracks]
    this.jump(index)
  }

  enqueue(track: Track) {
    this.queue = [...this.queue, track]
    if (this.index < 0) this.jump(0)
    else if (this.index === this.queue.length - 2) this.prepareNext()
  }

  /** Reprend les nouveaux tags et la nouvelle pochette de morceaux modifiés. */
  refresh(tracks: Track[]) {
    this.queue = this.queue.map((old) => tracks.find((t) => t.id === old.id) ?? old)
  }

  jump(index: number) {
    if (index < 0 || index >= this.queue.length) return
    this.index = index
    this.playing = true
    this.retriedAt = null
    void this.load(0)
  }

  next() {
    if (this.hasNext) this.jump(this.index + 1)
  }

  /** Reprend le morceau au début, ou passe au précédent s'il vient de commencer. */
  previous() {
    if (this.position > 4 || this.index === 0) this.seek(0)
    else this.jump(this.index - 1)
  }

  toggle() {
    if (!this.track) return
    if (this.playing) {
      this.playing = this.loading = false
      this.audio.pause()
      return
    }
    this.playing = true
    if (this.error) void this.load(this.position)
    else if (this.audio.ended) void this.load(0)
    else if (!this.switching) this.start()
    else this.loading = true // la lecture partira à la fin du chargement
  }

  seek(seconds: number) {
    if (!this.track) return
    const target = Math.min(Math.max(seconds, 0), Math.max(this.duration - 1, 0))
    this.position = target
    if (this.delivery?.ranged && !this.switching && !this.error) this.audio.currentTime = target
    else void this.load(target)
  }

  setQuality(quality: Quality) {
    if (quality === this.quality) return
    this.quality = quality
    localStorage.setItem(QUALITY_KEY, quality)
    if (this.track) void this.load(this.position)
  }

  stop() {
    this.attempt++
    this.silence()
    this.switching = true
    this.audio.removeAttribute('src')
    this.audio.load()
    this.queue = []
    this.index = -1
    this.position = 0
    this.playing = this.loading = false
    this.delivery = null
    this.error = ''
  }

  private async load(start: number) {
    const { track, quality } = this
    if (!track) return
    const attempt = ++this.attempt
    this.switching = true
    this.silence()
    this.position = this.startAt = start
    this.loading = this.playing
    this.error = ''
    let delivery: Delivery
    try {
      delivery = await api.delivery(track.id, quality)
    } catch (err) {
      if (attempt === this.attempt) this.fail(err instanceof ApiError ? err.message : 'Lecture impossible.')
      return
    }
    if (attempt !== this.attempt) return
    this.delivery = delivery
    this.offset = delivery.ranged ? 0 : start
    this.ownPauses = 0 // changer de source annule les événements en attente
    this.audio.src = streamUrl(track.id, quality, this.offset, delivery.version)
    if (this.playing) this.start()
  }

  /** Le début du flux est arrivé : on sait ce que le serveur a envoyé. */
  private settle() {
    const { audio, startAt } = this
    if (!this.delivery || !this.switching) return
    // Conversion terminée entre les deux requêtes : le serveur a envoyé le
    // fichier entier au lieu de la suite demandée.
    if (this.offset > 0 && Number.isFinite(audio.duration) && audio.duration > this.duration - startAt / 2) {
      this.offset = 0
      this.delivery = { ...this.delivery, ranged: true }
    }
    if (startAt > this.offset) audio.currentTime = startAt
    this.switching = false
    if (this.playing && audio.paused) this.start()
    this.prepareNext()
  }

  private start() {
    const attempt = this.attempt
    this.audio.play().catch((err: unknown) => {
      // Le navigateur exige un clic. Les pannes passent par l'événement « error ».
      if (attempt === this.attempt && err instanceof DOMException && err.name === 'NotAllowedError') {
        this.playing = this.loading = false
      }
    })
  }

  private silence() {
    if (this.audio.paused) return
    this.ownPauses++
    this.audio.pause()
  }

  /** Après une coupure, reprend une fois au même endroit avant d'abandonner. */
  private recover() {
    if (!this.track || !this.audio.getAttribute('src')) return
    if (this.retriedAt !== null && Math.abs(this.position - this.retriedAt) < 5) {
      this.fail('La lecture a été interrompue.')
      return
    }
    this.retriedAt = this.position
    void this.load(this.position)
  }

  private fail(message: string) {
    this.silence()
    this.playing = this.loading = false
    this.error = message
  }

  private prepareNext() {
    const next = this.queue[this.index + 1]
    // Simple confort : en cas d'échec, le morceau sera converti à l'écoute.
    if (next && this.quality !== 'original') api.prepare(next.id, this.quality).catch(() => {})
  }
}
