import { useCallback, useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, type WorkDetail } from '../../api'
import type { PlayerRefs } from './usePlayerRefs'

/** 作品详情与文件列表：当前文件选择、多碟片切换、切文件时的状态重置。 */
export function useWorkFiles({
  workId,
  initialFileId,
  refs,
  setAudio,
  setSubKey,
  setForceTranscode,
  setResumePrompt,
  setError,
  setCurrent,
  setDuration,
  setNotice,
}: {
  workId: string
  initialFileId: number
  refs: PlayerRefs
  setAudio: (v: number) => void
  setSubKey: (v: string) => void
  setForceTranscode: (v: boolean) => void
  setResumePrompt: (v: number | null) => void
  setError: (v: string) => void
  setCurrent: (v: number) => void
  setDuration: (v: number) => void
  setNotice: (v: string) => void
}) {
  const { resumedRef, pendingSeekRef, prefAppliedRef, resumeResolvedRef, resumePromptShownRef } = refs
  const [fileId, setFileId] = useState<number>(initialFileId)
  const detail = useQuery({
    queryKey: ['work', workId],
    queryFn: () => api<WorkDetail>(`/api/works/${workId}`),
  })
  const files = (detail.data?.files ?? []).filter((f) => f.valid && f.file_kind === 'video')
  const fileIndex = files.findIndex((f) => f.id === fileId)
  const hasDiscs = files.length > 1
  useEffect(() => {
    if (!fileId && files.length > 0) setFileId(files[0].id)
  }, [fileId, files])
  // 多碟片切换：上一碟 / 下一碟（切过去从头播，不弹续播提示）
  const switchDisc = useCallback(
    (dir: -1 | 1) => {
      if (fileIndex < 0) return
      const next = files[fileIndex + dir]
      if (!next) return
      resumedRef.current = true
      resumePromptShownRef.current = true
      resumeResolvedRef.current = true
      pendingSeekRef.current = 0
      setResumePrompt(null)
      setError('')
      setCurrent(0)
      setDuration(0)
      setNotice(`第 ${fileIndex + dir + 1}/${files.length} 碟 · ${next.file_name}`)
      window.setTimeout(() => setNotice(''), 2500)
      setFileId(next.id)
    },
    [fileIndex, files],
  )

  const onSelectFile = (id: number) => {
    resumedRef.current = false
    prefAppliedRef.current = false
    pendingSeekRef.current = 0
    resumeResolvedRef.current = true
    resumePromptShownRef.current = false
    setResumePrompt(null)
    setAudio(0)
    setSubKey('off')
    setForceTranscode(false)
    setError('')
    setFileId(id)
  }

  useEffect(() => {
    if (initialFileId > 0 && initialFileId !== fileId) onSelectFile(initialFileId)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialFileId])
  return { detail, files, fileId, fileIndex, hasDiscs, switchDisc, onSelectFile }
}
