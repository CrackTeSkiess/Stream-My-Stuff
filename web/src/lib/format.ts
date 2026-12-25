/** 245 → « 4:05 », 3725 → « 1:02:05 » */
export function clock(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds))
  const mm = Math.floor(s / 60) % 60
  const ss = String(s % 60).padStart(2, '0')
  return s >= 3600 ? `${Math.floor(s / 3600)}:${String(mm).padStart(2, '0')}:${ss}` : `${mm}:${ss}`
}

/** Durée d'un album, en toutes lettres. */
export function length(ms: number): string {
  const min = Math.max(1, Math.round(ms / 60000))
  return min < 60 ? `${min} min` : `${Math.floor(min / 60)} h ${String(min % 60).padStart(2, '0')}`
}

export const count = (n: number, one: string, many: string) => `${n} ${n < 2 ? one : many}`

export const kbps = (bitrate: number) => Math.round(bitrate / 1000)

export function bytes(n: number): string {
  const units = ['o', 'ko', 'Mo', 'Go', 'To']
  let i = 0
  while (n >= 1000 && i < units.length - 1) {
    n /= 1000
    i++
  }
  return `${n.toLocaleString('fr', { maximumFractionDigits: n < 10 && i > 1 ? 1 : 0 })} ${units[i]}`
}

export const moment = (iso: string) => new Date(iso).toLocaleString('fr', { dateStyle: 'medium', timeStyle: 'short' })

/** Nombre stable tiré d'un texte, pour choisir une couleur de pochette. */
export function hash(text: string): number {
  let h = 0
  for (const c of text) h = Math.imul(h ^ c.codePointAt(0)!, 0x5bd1e995)
  // Mélange final : sans lui, les bits de poids faible varient trop peu.
  h = Math.imul(h ^ (h >>> 15), 0x5bd1e995)
  return (h ^ (h >>> 13)) >>> 0
}
