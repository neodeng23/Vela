import type { WorkDetail, WorkFile } from '../../api'
import { fmtBytes } from '../../format'
import { SectionTitle } from '../../components'

export type FileModal = { kind: 'rename' | 'move' | 'delete'; file: WorkFile }

/** 媒体源列表：查看文件操作、刮削入口；多视频源时每行可单独选播。 */
export function MediaSources({
  work,
  files,
  onPlay,
  onFileModal,
  onScrape,
}: {
  work: WorkDetail
  files: WorkFile[]
  onPlay: (fileId?: number) => void
  onFileModal: (modal: FileModal) => void
  onScrape: () => void
}) {
  const videoCount = files.filter((f) => f.file_kind === 'video').length
  return (
    <>
      <SectionTitle hint="查看文件操作或播放">媒体源（{files.length}）</SectionTitle>
      <div className="overflow-hidden rounded-xl border border-white/[0.06]">
        {files.map((f) => (
          <div key={f.id} className="border-b border-white/5 last:border-0">
            <div className="flex flex-wrap items-center gap-2 bg-surface px-3 py-2.5">
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm">{f.file_name}</div>
                <div
                  className="truncate text-xs text-muted"
                  title={`${f.library_name || work.library_name || ''} / ${f.relative_path}`}
                >
                  实际路径：{(f.library_name || work.library_name) ? `${f.library_name || work.library_name} / ` : ''}{f.relative_path} · {fmtBytes(f.size_bytes)}
                </div>
              </div>
              {f.file_kind === 'video' && videoCount > 1 ? (
                <button
                  type="button"
                  onClick={() => onPlay(f.id)}
                  className="rounded-full bg-accent px-4 py-1.5 text-xs font-medium text-white"
                >
                  播放
                </button>
              ) : null}
              <button
                type="button"
                onClick={() => onFileModal({ kind: 'rename', file: f })}
                className="rounded-full border border-white/15 px-3 py-1.5 text-xs text-muted hover:text-fg"
              >
                改名
              </button>
              <button
                type="button"
                onClick={() => onFileModal({ kind: 'move', file: f })}
                className="rounded-full border border-white/15 px-3 py-1.5 text-xs text-muted hover:text-fg"
              >
                移动到
              </button>
              <button
                type="button"
                onClick={() => onScrape()}
                className="rounded-full border border-accent/40 bg-accent/10 px-3 py-1.5 text-xs text-fg hover:border-accent/70"
              >
                刮削
              </button>
              <button
                type="button"
                onClick={() => onFileModal({ kind: 'delete', file: f })}
                className="rounded-full border border-red-500/30 px-3 py-1.5 text-xs text-red-400 hover:border-red-400/60"
              >
                删除
              </button>
            </div>
          </div>
        ))}
      </div>
    </>
  )
}
