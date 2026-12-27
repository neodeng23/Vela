import { useQueryClient } from '@tanstack/react-query'
import { api, type WorkDetail, type WorkFile } from '../../api'
import { fmtBytes } from '../../format'
import { SectionTitle } from '../../components'

export type FileModal = { kind: 'rename' | 'move' | 'delete'; file: WorkFile }

/** 媒体源列表：VR 投影、播放、改名/移动/删除/刮削入口。 */
export function MediaSources({
  work,
  files,
  workId,
  onPlay,
  onFileModal,
  onScrape,
}: {
  work: WorkDetail
  files: WorkFile[]
  workId: string | undefined
  onPlay: (fileId?: number) => void
  onFileModal: (modal: FileModal) => void
  onScrape: () => void
}) {
  const qc = useQueryClient()
  const videoCount = files.filter((f) => f.file_kind === 'video').length
  return (
    <>
      <SectionTitle hint="选择投影、查看文件操作或播放">媒体源（{files.length}）</SectionTitle>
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
              <select
                value={f.projection || 'flat'}
                onChange={async (e) => {
                  try {
                    await api(`/api/files/${f.id}/projection`, {
                      method: 'PATCH',
                      body: JSON.stringify({ projection: e.target.value }),
                    })
                    qc.invalidateQueries({ queryKey: ['work', workId] })
                  } catch (err) {
                    alert(String(err))
                  }
                }}
                title="VR 投影"
                className="h-7 rounded border border-white/10 bg-bg px-1.5 text-xs text-muted"
              >
                <option value="flat">平面</option>
                <option value="equirect180">球面 180</option>
                <option value="equirect360">球面 360</option>
                <option value="stereo_sbs">3D 左右</option>
                <option value="stereo_tb">3D 上下</option>
              </select>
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
