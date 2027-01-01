/** Minimal shape of a duplicate-list file entry used by the UI helpers. */
export type DuplicateFileLike = {
  id: number
  created_at?: string
  library_source?: string
  file_name?: string
}

/**
 * Default "keep" choice for a duplicate group: the file added most recently
 * (created_at desc, then id desc). The same-film tab uses this so the newly
 * imported copy is the one that survives / replaces the older one.
 */
export function defaultKeepId(files: DuplicateFileLike[]): number {
  if (files.length === 0) return 0
  let best = files[0]
  for (const f of files.slice(1)) {
    const a = f.created_at ?? ''
    const b = best.created_at ?? ''
    if (a > b || (a === b && f.id > best.id)) best = f
  }
  return best.id
}

function fileExt(name: string): string {
  const i = name.lastIndexOf('.')
  return i > 0 ? name.slice(i).toLowerCase() : ''
}

/**
 * Whether a same-film duplicate group offers the "替换" action: only groups
 * of exactly two files, both from the same library source (115 or local) and
 * with the same extension (replace renames the kept file to the deleted
 * file's name, which the storage API only allows within one extension).
 */
export function canReplaceDuplicate(files: DuplicateFileLike[], sameFilm: boolean): boolean {
  if (!sameFilm || files.length !== 2) return false
  const [a, b] = files
  if ((a.library_source ?? '') !== (b.library_source ?? '')) return false
  return fileExt(a.file_name ?? '') === fileExt(b.file_name ?? '')
}
