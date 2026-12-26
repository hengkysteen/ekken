import { reactive, ref } from 'vue'
import type { LogMedia } from '../api'
import { parseCsvRows } from '../utils/logMedia'

export function useLogMedia() {
  const csvCache = reactive<Record<string, string[][]>>({})
  const csvLoading = reactive<Record<string, boolean>>({})
  const csvErrors = reactive<Record<string, string>>({})

  const lightboxVisible = ref(false)
  const lightboxMedia = ref<LogMedia | null>(null)

  function openLightbox(media: LogMedia) {
    lightboxMedia.value = media
    lightboxVisible.value = true
    if (media.kind === 'csv') {
      ensureCsvLoaded(media.url, 500)
    }
  }

  async function ensureCsvLoaded(url: string, maxRows = 200) {
    if (csvLoading[url]) return
    if (csvCache[url] && csvCache[url].length > 0 && maxRows <= 200) return
    csvLoading[url] = true
    delete csvErrors[url]
    try {
      const resp = await fetch(url)
      if (!resp.ok) {
        throw new Error(`HTTP ${resp.status}`)
      }
      const text = await resp.text()
      csvCache[url] = parseCsvRows(text, maxRows)
    } catch (err) {
      csvErrors[url] = `Failed to load CSV: ${err instanceof Error ? err.message : 'unknown error'}`
    } finally {
      csvLoading[url] = false
    }
  }

  return { csvCache, csvLoading, csvErrors, lightboxVisible, lightboxMedia, openLightbox, ensureCsvLoaded }
}
