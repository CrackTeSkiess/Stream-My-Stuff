import { admin, ApiError, type Pending } from './api'

export interface Sending {
  key: number
  file: File
  sent: number
  error: string
}

const isMusic = (name: string) => /\.(flac|mp3)$/i.test(name) && !name.startsWith('._')

/** Envois en cours. Ils continuent quand on change de page. */
class Uploads {
  sending = $state<Sending[]>([])
  pending = $state.raw<Pending[]>([])
  ignored = $state(0) // fichiers d'un autre type
  private running = false
  private nextKey = 0

  get active(): Sending[] {
    return this.sending.filter((s) => !s.error)
  }

  async refresh() {
    this.pending = await admin.pending()
  }

  add(files: File[]) {
    const music = files.filter((f) => isMusic(f.name))
    this.ignored = files.length - music.length
    for (const file of music) this.sending.push({ key: this.nextKey++, file, sent: 0, error: '' })
    void this.run()
  }

  dismissErrors() {
    this.sending = this.active
  }

  retry() {
    for (const s of this.sending) s.error = ''
    void this.run()
  }

  remove(id: number) {
    this.pending = this.pending.filter((p) => p.id !== id)
  }

  clear() {
    this.sending = []
    this.pending = []
    this.ignored = 0
  }

  /** Un fichier à la fois : le disque du Pi n'irait pas plus vite à plusieurs. */
  private async run() {
    if (this.running) return
    this.running = true
    for (let next = this.active[0]; next; next = this.active[0]) {
      const item = next
      item.sent = 0
      try {
        const done = await admin.upload(item.file, (sent) => (item.sent = sent))
        if (!this.sending.includes(item)) continue // déconnecté entre-temps
        this.sending = this.sending.filter((s) => s !== item)
        this.pending = [...this.pending, done]
      } catch (err) {
        item.error = err instanceof ApiError ? err.message : "L'envoi a échoué."
      }
    }
    this.running = false
  }
}

export const uploads = new Uploads()

addEventListener('beforeunload', (event) => {
  if (uploads.active.length) event.preventDefault() // demande confirmation avant de quitter
})

/** Liste les fichiers déposés, en parcourant les dossiers. */
export async function droppedFiles(data: DataTransfer): Promise<File[]> {
  // Les entrées doivent être lues tout de suite : la liste est vidée ensuite.
  const entries = [...data.items].map((item) => item.webkitGetAsEntry()).filter((e) => e !== null)
  const files: File[] = []
  const visit = async (entry: FileSystemEntry): Promise<void> => {
    if (entry.isFile) {
      files.push(await new Promise<File>((done, fail) => (entry as FileSystemFileEntry).file(done, fail)))
      return
    }
    const reader = (entry as FileSystemDirectoryEntry).createReader()
    for (;;) {
      // Le navigateur donne le contenu d'un dossier par lots de 100.
      const batch = await new Promise<FileSystemEntry[]>((done, fail) => reader.readEntries(done, fail))
      if (!batch.length) return
      for (const child of batch) await visit(child)
    }
  }
  for (const entry of entries) await visit(entry)
  return files
}
