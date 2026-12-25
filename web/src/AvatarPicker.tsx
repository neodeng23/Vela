import { useCallback, useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Check, ImagePlus, Link2, Loader2, Upload } from 'lucide-react'
import { api, type GfriendsItem, type Person } from './api'
import { Modal } from './Modal'

type CropSource =
  | { kind: 'url'; url: string; label: string; category?: string; file?: string }
  | { kind: 'file'; file: File; url: string; label: string }

type CropBox = { x: number; y: number; w: number; h: number }

function cropRect(wFrac: number, hFrac: number, cx: number, cy: number): CropBox {
  const w = 1 / wFrac
  const h = 1 / hFrac
  const clamp = (v: number, min: number, max: number) => Math.min(max, Math.max(min, v))
  const x = clamp(cx - w / 2, 0, 1 - w)
  const y = clamp(cy - h / 2, 0, 1 - h)
  return { x, y, w, h }
}

export function AvatarPicker({ person, onPicked }: { person: Person; onPicked: () => void }) {
  const [open, setOpen] = useState(false)
  const [source, setSource] = useState<CropSource | null>(null)
  const [zoom, setZoom] = useState(1)
  const [center, setCenter] = useState({ cx: 0.5, cy: 0.5 })
  const [natural, setNatural] = useState({ w: 0, h: 0 })
  const [urlInput, setUrlInput] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const [dragging, setDragging] = useState(false)
  const frameRef = useRef<HTMLDivElement>(null)
  const dragRef = useRef<{ x: number; y: number; cx: number; cy: number } | null>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const objectUrlRef = useRef<string | null>(null)

  const gfriends = useQuery({
    queryKey: ['person-gfriends', person.id],
    enabled: open,
    retry: false,
    queryFn: () => api<{ items: GfriendsItem[] }>(`/api/persons/${person.id}/gfriends`),
  })

  const revokeObjectUrl = () => {
    if (objectUrlRef.current) {
      URL.revokeObjectURL(objectUrlRef.current)
      objectUrlRef.current = null
    }
  }
  useEffect(() => () => revokeObjectUrl(), [])
  useEffect(() => {
    if (!open) {
      setSource(null)
      setErr('')
      setZoom(1)
      setCenter({ cx: 0.5, cy: 0.5 })
      setNatural({ w: 0, h: 0 })
      revokeObjectUrl()
    }
  }, [open])

  const aspect = natural.w > 0 && natural.h > 0 ? natural.w / natural.h : 1
  const baseWFrac = aspect >= 1 ? aspect : 1
  const baseHFrac = aspect >= 1 ? 1 : 1 / aspect
  const wFrac = baseWFrac * zoom
  const hFrac = baseHFrac * zoom

  const clampCenter = useCallback(
    (cx: number, cy: number, wf: number, hf: number) => {
      const halfW = 1 / (2 * wf)
      const halfH = 1 / (2 * hf)
      return {
        cx: Math.min(1 - halfW, Math.max(halfW, cx)),
        cy: Math.min(1 - halfH, Math.max(halfH, cy)),
      }
    },
    [],
  )

  useEffect(() => {
    setCenter((c) => clampCenter(c.cx, c.cy, wFrac, hFrac))
  }, [wFrac, hFrac, clampCenter])

  const openSource = (next: CropSource) => {
    setErr('')
    setSource(next)
    setZoom(1)
    setCenter({ cx: 0.5, cy: 0.5 })
    setNatural({ w: 0, h: 0 })
  }

  const pickFile = (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0]
    e.target.value = ''
    if (!f) return
    if (f.size > 16 * 1024 * 1024) {
      setErr('图片不能超过 16 MB')
      return
    }
    revokeObjectUrl()
    const url = URL.createObjectURL(f)
    objectUrlRef.current = url
    openSource({ kind: 'file', file: f, url, label: f.name })
  }

  const pickUrl = () => {
    const raw = urlInput.trim()
    if (!/^https?:\/\//i.test(raw)) {
      setErr('请输入 http(s) 图片地址')
      return
    }
    openSource({ kind: 'url', url: raw, label: '图片地址' })
  }

  const pickGfriends = (g: GfriendsItem) => {
    openSource({ kind: 'url', url: g.url, label: g.display, category: g.category, file: g.file })
  }

  const submit = async () => {
    if (!source || natural.w <= 0 || natural.h <= 0) return
    setBusy(true)
    setErr('')
    try {
      const crop = cropRect(wFrac, hFrac, center.cx, center.cy)
      if (source.kind === 'file') {
        const form = new FormData()
        form.append('file', source.file)
        form.append('crop', JSON.stringify(crop))
        form.append('source', 'upload')
        const res = await fetch(`/api/persons/${person.id}/avatar`, { method: 'POST', body: form })
        if (!res.ok) {
          let message = `HTTP ${res.status}`
          try {
            const data = await res.json()
            if (typeof data?.error === 'string') message = data.error
          } catch {
            /* status only */
          }
          throw new Error(message)
        }
      } else {
        await api(`/api/persons/${person.id}/avatar`, {
          method: 'POST',
          body: JSON.stringify({
            url: source.url,
            crop,
            source: source.category ? 'gfriends' : 'url',
            category: source.category,
            file: source.file,
          }),
        })
      }
      onPicked()
      setOpen(false)
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const onPointerDown = (e: React.PointerEvent) => {
    if (!source) return
    e.currentTarget.setPointerCapture(e.pointerId)
    dragRef.current = { x: e.clientX, y: e.clientY, cx: center.cx, cy: center.cy }
    setDragging(true)
  }
  const onPointerMove = (e: React.PointerEvent) => {
    const d = dragRef.current
    const el = frameRef.current
    if (!d || !el) return
    const side = el.getBoundingClientRect().width
    const next = clampCenter(d.cx - (e.clientX - d.x) / (wFrac * side), d.cy - (e.clientY - d.y) / (hFrac * side), wFrac, hFrac)
    setCenter(next)
  }
  const onPointerUp = () => {
    dragRef.current = null
    setDragging(false)
  }

  const crop = Math.round(zoom * 100)

  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="inline-flex h-8 items-center gap-1.5 rounded-full border border-white/15 px-3 text-xs text-muted transition-colors hover:border-white/25 hover:text-fg"
      >
        <ImagePlus className="h-3.5 w-3.5" /> 更换头像
      </button>
      <Modal
        open={open}
        title={source ? '裁剪头像' : '更换头像'}
        subtitle={source ? '拖动图片选择位置，滑块缩放；输出 512×512 方图' : `为「${person.name}」选择 Gfriends 候选，或上传/输入图片`}
        onClose={() => setOpen(false)}
        widthClass={source ? 'max-w-xl' : 'max-w-2xl'}
      >
        {!source ? (
          <div className="space-y-5">
            <div>
              <div className="mb-2 flex items-center justify-between">
                <h3 className="text-sm font-semibold">Gfriends 候选</h3>
                {gfriends.isLoading ? <Loader2 className="h-3.5 w-3.5 animate-spin text-muted" /> : null}
              </div>
              {gfriends.error ? (
                <div className="rounded-lg border border-white/10 bg-bg px-3 py-2 text-xs text-muted">
                  读取候选失败：{(gfriends.error as Error).message}
                </div>
              ) : gfriends.data && gfriends.data.items.length === 0 ? (
                <div className="text-xs text-dim">Gfriends 没有匹配的头像，下面的自定义入口可以直接上传或输入图片。</div>
              ) : (
                <div className="grid grid-cols-4 gap-2 sm:grid-cols-6">
                  {(gfriends.data?.items ?? []).slice(0, 18).map((g) => (
                    <button
                      key={g.category + '/' + g.file}
                      type="button"
                      onClick={() => pickGfriends(g)}
                      title={g.display}
                      className="group overflow-hidden rounded-lg border border-white/10 bg-bg text-left transition-colors hover:border-accent/60"
                    >
                      <span className="block aspect-[3/4] overflow-hidden bg-surface2">
                        <img src={g.url} alt={g.display} loading="lazy" className="h-full w-full object-cover transition-transform group-hover:scale-[1.03]" />
                      </span>
                      <span className="block truncate px-1.5 py-1 text-[10px] text-muted">{g.display}</span>
                    </button>
                  ))}
                </div>
              )}
            </div>
            <div className="rounded-xl border border-white/[0.08] bg-bg/60 p-4">
              <h3 className="mb-3 text-sm font-semibold">自定义头像</h3>
              <div className="flex flex-wrap items-center gap-2">
                <input ref={fileRef} type="file" accept="image/*" className="hidden" onChange={pickFile} />
                <button
                  type="button"
                  onClick={() => fileRef.current?.click()}
                  className="inline-flex h-9 items-center gap-1.5 rounded-full bg-fg px-4 text-xs font-medium text-bg hover:bg-white/90"
                >
                  <Upload className="h-3.5 w-3.5" /> 上传本地图片
                </button>
                <span className="text-[11px] text-dim">JPG / PNG / WebP 等，≤ 16 MB</span>
              </div>
              <div className="mt-3 flex items-center gap-2">
                <div className="relative min-w-0 flex-1">
                  <Link2 className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-dim" />
                  <input
                    value={urlInput}
                    onChange={(e) => setUrlInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        pickUrl()
                      }
                    }}
                    placeholder="或粘贴 http(s) 图片地址"
                    className="h-9 w-full rounded-full border border-white/10 bg-surface pl-8 pr-3 text-xs outline-none focus:border-white/25"
                  />
                </div>
                <button
                  type="button"
                  onClick={pickUrl}
                  disabled={!urlInput.trim()}
                  className="h-9 shrink-0 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg disabled:opacity-40"
                >
                  使用地址
                </button>
              </div>
            </div>
            {err ? <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] px-3 py-2 text-xs text-red-300">{err}</div> : null}
          </div>
        ) : (
          <div className="space-y-4">
            <div className="flex items-center justify-between gap-2 text-xs text-muted">
              <span className="min-w-0 truncate">{source.label}</span>
              <button
                type="button"
                onClick={() => {
                  revokeObjectUrl()
                  setSource(null)
                  setErr('')
                }}
                className="shrink-0 text-muted underline-offset-2 hover:text-fg hover:underline"
              >
                ← 重新选择
              </button>
            </div>
            <div
              ref={frameRef}
              onPointerDown={onPointerDown}
              onPointerMove={onPointerMove}
              onPointerUp={onPointerUp}
              onPointerCancel={onPointerUp}
              className={`relative mx-auto aspect-square w-full max-w-sm touch-none select-none overflow-hidden rounded-2xl border border-white/15 bg-black ${
                dragging ? 'cursor-grabbing' : 'cursor-grab'
              }`}
            >
              <img
                src={source.url}
                alt=""
                draggable={false}
                onLoad={(e) => {
                  const img = e.currentTarget
                  setNatural({ w: img.naturalWidth, h: img.naturalHeight })
                  setZoom(1)
                  setCenter({ cx: 0.5, cy: 0.5 })
                }}
                onError={() => setErr('图片加载失败，请检查地址或文件格式')}
                className="pointer-events-none absolute max-w-none select-none"
                style={
                  natural.w > 0
                    ? {
                        width: `${wFrac * 100}%`,
                        height: `${hFrac * 100}%`,
                        left: `${(0.5 - center.cx * wFrac) * 100}%`,
                        top: `${(0.5 - center.cy * hFrac) * 100}%`,
                      }
                    : { opacity: 0 }
                }
              />
              {natural.w <= 0 ? (
                <div className="absolute inset-0 flex items-center justify-center">
                  <Loader2 className="h-5 w-5 animate-spin text-muted" />
                </div>
              ) : null}
              <div className="pointer-events-none absolute inset-0 rounded-2xl ring-1 ring-inset ring-white/25" />
            </div>
            <div className="flex items-center gap-3">
              <span className="w-10 text-xs text-muted">缩放</span>
              <input
                type="range"
                min={1}
                max={4}
                step={0.02}
                value={zoom}
                onChange={(e) => setZoom(Number(e.target.value))}
                aria-label="头像缩放"
                className="min-w-0 flex-1 accent-[var(--color-accent)]"
              />
              <span className="w-12 text-right text-xs tabular-nums text-muted">{crop}%</span>
            </div>
            {err ? <div className="rounded-lg border border-red-500/25 bg-red-500/[0.06] px-3 py-2 text-xs text-red-300">{err}</div> : null}
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setOpen(false)}
                className="h-9 rounded-full border border-white/15 px-4 text-xs text-muted hover:text-fg"
              >
                取消
              </button>
              <button
                type="button"
                onClick={() => void submit()}
                disabled={busy || natural.w <= 0}
                className="inline-flex h-9 items-center gap-1.5 rounded-full bg-accent px-5 text-xs font-medium text-white disabled:opacity-40"
              >
                {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Check className="h-3.5 w-3.5" />}
                {busy ? '保存中…' : '设为头像'}
              </button>
            </div>
          </div>
        )}
      </Modal>
    </>
  )
}
