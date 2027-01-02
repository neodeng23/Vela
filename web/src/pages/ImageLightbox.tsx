import { useEffect, useState, type ReactNode } from 'react'
import { ChevronLeft, ChevronRight, FolderInput, Pencil, Trash2, X, ZoomIn } from 'lucide-react'
import type { FolderFile } from '../api'
import { useEscapeHandler } from '../escape'

function ActionButton({
  icon,
  label,
  danger = false,
  onClick,
}: {
  icon: ReactNode
  label: string
  danger?: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      title={label}
      className={`flex w-16 flex-col items-center gap-1 rounded-xl border px-2 py-2 text-[11px] transition-colors ${
        danger
          ? 'border-red-400/25 bg-red-500/10 text-red-200 hover:border-red-400/50 hover:bg-red-500/20'
          : 'border-white/10 bg-white/[0.05] text-white/80 hover:border-white/25 hover:bg-white/10 hover:text-white'
      }`}
    >
      {icon}
      {label}
    </button>
  )
}

/** Fullscreen image viewer for folder images: prev/next with arrow keys,
 *  right-side move / rename / delete buttons. */
export function ImageLightbox({
  files,
  index,
  onIndexChange,
  onClose,
  onMove,
  onRename,
  onDelete,
  keyboardEnabled = true,
}: {
  files: FolderFile[]
  index: number
  onIndexChange: (index: number) => void
  onClose: () => void
  onMove: (file: FolderFile) => void
  onRename: (file: FolderFile) => void
  onDelete: (file: FolderFile) => void
  keyboardEnabled?: boolean
}) {
  const file = files[index]
  const [fullReadyFor, setFullReadyFor] = useState<number | null>(null)
  useEffect(() => {
    if (!file) return
    setFullReadyFor(null)
    let cancelled = false
    const img = new Image()
    img.onload = () => {
      if (!cancelled) setFullReadyFor(file.file_id)
    }
    img.src = `/api/files/${file.file_id}/stream`
    return () => {
      cancelled = true
      img.onload = null
    }
  }, [file])
  useEffect(() => {
    if (!file || !keyboardEnabled) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft' && index > 0) {
        e.preventDefault()
        onIndexChange(index - 1)
      } else if (e.key === 'ArrowRight' && index < files.length - 1) {
        e.preventDefault()
        onIndexChange(index + 1)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [file, index, files.length, onClose, onIndexChange, keyboardEnabled])
  // Esc = 关闭灯箱：注册进 escape 栈（灯箱比页面后注册，先拿到 Esc）。
  useEscapeHandler(() => {
    onClose()
    return true
  }, !!file && keyboardEnabled)
  useEffect(() => {
    const prev = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.body.style.overflow = prev
    }
  }, [])
  if (!file) return null
  return (
    <div
      className="fixed inset-0 z-[70] bg-black/95 text-white"
      role="dialog"
      aria-modal="true"
      aria-label={`查看图片 ${file.file_name}`}
      onClick={onClose}
    >
      <div className="pointer-events-none absolute inset-x-0 top-0 z-10 flex items-center gap-3 px-4 py-3 text-white/85">
        <ZoomIn className="h-4 w-4 shrink-0 opacity-70" />
        <span className="truncate text-sm" title={file.file_name}>
          {file.file_name}
        </span>
        {files.length > 1 ? (
          <span className="shrink-0 text-xs tabular-nums text-white/50">
            {index + 1} / {files.length}
          </span>
        ) : null}
        <button
          type="button"
          onClick={onClose}
          title="关闭（Esc）"
          aria-label="关闭"
          className="pointer-events-auto ml-auto flex h-9 w-9 items-center justify-center rounded-full border border-white/10 bg-white/[0.05] text-white/80 transition-colors hover:bg-white/15 hover:text-white"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      <div className="absolute inset-y-14 bottom-12 left-12 right-24 flex items-center justify-center">
        <img
          key={file.file_id}
          src={
            fullReadyFor === file.file_id
              ? `/api/files/${file.file_id}/stream`
              : `/api/files/${file.file_id}/image?w=1280`
          }
          alt={file.file_name}
          draggable={false}
          className="max-h-full max-w-full select-none object-contain shadow-2xl"
          onClick={(e) => e.stopPropagation()}
          onError={(e) => {
            if (fullReadyFor !== file.file_id) {
              e.currentTarget.src = `/api/files/${file.file_id}/stream`
            }
          }}
        />
      </div>

      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation()
          onIndexChange(index - 1)
        }}
        disabled={index <= 0}
        title="上一张（←）"
        aria-label="上一张"
        className="absolute left-3 top-1/2 z-10 flex h-11 w-11 -translate-y-1/2 items-center justify-center rounded-full border border-white/10 bg-black/60 text-white/85 transition-colors hover:bg-black/85 hover:text-white disabled:pointer-events-none disabled:opacity-25"
      >
        <ChevronLeft className="h-5 w-5" />
      </button>
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation()
          onIndexChange(index + 1)
        }}
        disabled={index >= files.length - 1}
        title="下一张（→）"
        aria-label="下一张"
        className="absolute right-24 top-1/2 z-10 flex h-11 w-11 -translate-y-1/2 items-center justify-center rounded-full border border-white/10 bg-black/60 text-white/85 transition-colors hover:bg-black/85 hover:text-white disabled:pointer-events-none disabled:opacity-25"
      >
        <ChevronRight className="h-5 w-5" />
      </button>

      <aside
        className="absolute right-0 top-0 bottom-0 z-10 flex w-20 flex-col items-center justify-center gap-3 border-l border-white/[0.08] bg-black/40"
        onClick={(e) => e.stopPropagation()}
      >
        <ActionButton icon={<FolderInput className="h-5 w-5" />} label="移动" onClick={() => onMove(file)} />
        <ActionButton icon={<Pencil className="h-5 w-5" />} label="重命名" onClick={() => onRename(file)} />
        <ActionButton icon={<Trash2 className="h-5 w-5" />} label="删除" danger onClick={() => onDelete(file)} />
      </aside>

      <div className="pointer-events-none absolute inset-x-0 bottom-3 z-10 text-center text-[11px] text-white/40">
        ← / → 切换同目录图片 · Esc 关闭
      </div>
    </div>
  )
}
