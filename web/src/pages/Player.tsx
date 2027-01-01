import { useEffect, useRef, useState } from 'react'
import { Camera, ChevronLeft, ChevronRight, Expand, History, ListVideo, Loader2, Maximize, Minimize, Pause, Play, Shrink, SkipBack, SkipForward, Volume2, VolumeX } from 'lucide-react'
import { fmtClock } from '../api'
import { patchPlayPrefs } from '../prefs'
import { Modal } from '../Modal'
import { useMonitorFullscreen } from '../fullscreen'
import { usePlayerRefs } from './player/usePlayerRefs'
import { useWorkFiles } from './player/useWorkFiles'
import { usePlan } from './player/usePlan'
import { useHls } from './player/useHls'
import { usePlaybackDiag } from './player/usePlaybackDiag'
import { useStreamStats } from './player/useStreamStats'
import { subtitleLabel, unsupportedSubtitleLabel, useSubtitles } from './player/useSubtitles'
import { useResume } from './player/useResume'
import { usePlaybackControls, RATES } from './player/usePlaybackControls'
import { useMediaState } from './player/useMediaState'
import { useThumbs } from './player/useThumbs'
import { useWebFullscreen } from './player/useWebFullscreen'
import { useScreenshot } from './player/useScreenshot'
import { useGestures } from './player/useGestures'
import { EpisodePicker, type EpisodePickerSource } from './player/EpisodePicker'

export default function PlayerPanel({ workId, initialFileId = 0, onClose, onEnded, episodeNav = false, onPrevEpisode, onNextEpisode, episodePicker, webFullscreen: webFullscreenProp, onWebFullscreenChange }: { workId: string; initialFileId?: number; onClose?: () => void; onEnded?: () => void; episodeNav?: boolean; onPrevEpisode?: () => void; onNextEpisode?: () => void; episodePicker?: EpisodePickerSource; webFullscreen?: boolean; onWebFullscreenChange?: (v: boolean) => void }) {
  const refs = usePlayerRefs()
  const { videoRef, containerRef, prefsRef } = refs
  const onEndedRef = useRef(onEnded)
  onEndedRef.current = onEnded
  useEffect(() => {
    const v = videoRef.current
    if (!v) return
    const handleEnded = () => onEndedRef.current?.()
    v.addEventListener('ended', handleEnded)
    return () => v.removeEventListener('ended', handleEnded)
  }, [])
  const [audio, setAudio] = useState(0)
  const [subKey, setSubKey] = useState('off')
  const [forceTranscode, setForceTranscode] = useState(false)
  const [error, setError] = useState('')
  const [streamUpstreamDown, setStreamUpstreamDown] = useState(false)
  const [upstreamDismissed, setUpstreamDismissed] = useState(false)
  const [notice, setNotice] = useState('')
  const [playing, setPlaying] = useState(false)
  const [current, setCurrent] = useState(0)
  const [duration, setDuration] = useState(0)
  const [volume, setVolume] = useState(prefsRef.current.volume)
  const [muted, setMuted] = useState(prefsRef.current.muted)
  const [rate, setRate] = useState(prefsRef.current.rate)
  const [resumePrompt, setResumePrompt] = useState<number | null>(null)
  const [epPickerOpen, setEpPickerOpen] = useState(false)
  useEffect(() => {
    setEpPickerOpen(false)
  }, [workId])

  const { isFullscreen, toggleFullscreen } = useMonitorFullscreen(videoRef)
  const { detail, files, fileId, fileIndex, hasDiscs, switchDisc, onSelectFile } = useWorkFiles({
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
  })
  const { touch, tablet, plan, tracks, fallbackToTranscode, retryWithTranscode, upstreamDown: planUpstreamDown } = usePlan({
    fileId,
    audio,
    subKey,
    forceTranscode,
    setForceTranscode,
    setError,
    refs,
  })
  useHls({ plan, fallbackToTranscode, setError, setUpstreamDown: setStreamUpstreamDown, refs })
  // 115 服务暂时异常：plan 返回 503（还没有方案时）或播放中的分片/直放流 503。
  // 弹窗提示，后台每 5 秒自动重试；成功后弹窗自动关。
  const upstreamDown = (planUpstreamDown && !plan.data) || streamUpstreamDown
  useEffect(() => {
    if (!upstreamDown) setUpstreamDismissed(false)
  }, [upstreamDown])
  usePlaybackDiag({ fileId, plan: plan.data, refs })
  const { speedText } = useStreamStats({ fileId, playing })
  const { selectableSubtitles, unsupportedSubtitles, nativeSubtitleTracks, burnSub, audioTracks, onSelectAudio, onSelectSubtitle } = useSubtitles({
    fileId,
    workId,
    audio,
    subKey,
    setAudio,
    setSubKey,
    setResumePrompt,
    detail,
    plan,
    tracks,
    refs,
  })
  const { resolveResumePrompt } = useResume({ workId, fileId, detail, resumePrompt, setResumePrompt, refs })
  const { showControls, setShowControls, poke, togglePlay, seekTo, seekBy, toggleMute } = usePlaybackControls({
    refs,
    playing,
    setCurrent,
    setResumePrompt,
  })
  useMediaState({ refs, setShowControls, setError, setPlaying, setCurrent, setDuration, setVolume, setMuted, setRate })
  const { thumbMeta, thumbHover, setThumbHover, onSeekHover } = useThumbs({ fileId })
  const { webFullscreen, setWebFullscreen, toggleWebFullscreen } = useWebFullscreen({
    poke,
    value: webFullscreenProp,
    onChange: onWebFullscreenChange,
  })
  const { screenshot } = useScreenshot({ workId, setNotice, setError, refs })
  const { gestureHint } = useGestures({
    refs,
    touch,
    isFullscreen,
    webFullscreen,
    setWebFullscreen,
    toggleWebFullscreen,
    setShowControls,
    poke,
    seekTo,
    togglePlay,
    seekBy,
    toggleMute,
    toggleFullscreen,
    screenshot,
  })

  const onStageClick = () => {
    if (!touch) {
      togglePlay()
      return
    }
    if (!playing) {
      togglePlay()
      return
    }
    if (showControls) setShowControls(false)
    else poke()
  }

  const posterUrl = detail.data?.images?.find((i) => i.kind === 'poster')
    ? `/image/${detail.data.images.find((i) => i.kind === 'poster')!.id}?w=1280`
    : undefined
  const ctlBtn = `flex items-center justify-center rounded-full text-white transition-colors hover:bg-white/15 ${
    touch || tablet ? 'h-10 w-10' : 'h-8 w-8'
  }`
  const ctlBtnWide = `flex items-center justify-center gap-1 rounded-full px-2.5 text-white transition-colors hover:bg-white/15 ${
    touch || tablet ? 'h-10' : 'h-8'
  }`
  const loadingPlan = !plan.data && !plan.error
  const noFiles = !files.length && !detail.isLoading
  const controlsVisible = showControls || !playing
  const showEpisodePicker =
    (episodePicker?.seasons.some((season) => season.episodes.some((ep) => ep.id > 0)) ?? false) || hasDiscs

  return (
    <div>
      {files.length > 1 ? (
        <div className="mb-2 flex flex-wrap items-center gap-2">
          <span className="text-xs text-muted">文件</span>
          <select
            value={fileId}
            onChange={(e) => onSelectFile(Number(e.target.value))}
            aria-label="选择媒体文件"
            className="h-9 max-w-full rounded-lg border border-white/10 bg-surface px-2 text-xs md:max-w-lg"
          >
            {files.map((f) => (
              <option key={f.id} value={f.id}>
                {f.file_name}
              </option>
            ))}
          </select>
        </div>
      ) : null}

      <div
        ref={containerRef}
        className="vela-player group relative mx-auto w-full overflow-hidden rounded-xl bg-black"
        data-web-fullscreen={webFullscreen ? 'true' : undefined}
        style={{ maxWidth: 'min(100%, calc(78vh * 16 / 9))' }}
        onMouseMove={poke}
        onMouseLeave={() => {
          if (!touch) setShowControls(false)
        }}
      >
        <style>{`.vela-video::cue { font-size: ${prefsRef.current.subtitleSize}px; color: ${prefsRef.current.subtitleColor}; background-color: ${prefsRef.current.subtitleBackground}; }`}</style>
        <div className="vela-stage relative aspect-video w-full overflow-hidden bg-black">
          <video
            ref={videoRef}
            poster={posterUrl}
            playsInline
            className="vela-video absolute inset-0 h-full w-full bg-black object-contain"
            onClick={() => {
              if (!touch) onStageClick()
            }}
            onDoubleClick={() => {
              if (!touch) toggleFullscreen()
            }}
          >
            {nativeSubtitleTracks.map((t) => (
              <track
                key={t.key}
                kind="subtitles"
                src={t.url}
                label={subtitleLabel(t)}
                srcLang={t.language || 'und'}
              />
            ))}
          </video>


          {loadingPlan ? (
            <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/55 text-sm text-fg">
              <Loader2 className="h-6 w-6 animate-spin" />
              <span>正在获取播放方案…</span>
            </div>
          ) : null}

          {plan.data?.processing ? (
            <div className="pointer-events-none absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/60 text-sm text-fg">
              <Loader2 className="h-6 w-6 animate-spin" />
              <span>正在准备播放（remux / 转码中）…</span>
            </div>
          ) : null}

          {noFiles ? (
            <div className="absolute inset-0 flex items-center justify-center px-6 text-center text-sm text-muted">
              这个作品还没有可播放的视频文件
            </div>
          ) : null}

          {gestureHint ? (
            <div className="pointer-events-none absolute left-1/2 top-6 z-20 -translate-x-1/2 whitespace-nowrap rounded-full bg-black/75 px-4 py-2 text-sm font-medium text-white shadow-lg">
              {gestureHint}
            </div>
          ) : null}

          {resumePrompt != null ? (
            <div
              className="absolute bottom-[68px] left-3 z-30 flex max-w-[calc(100%-1.5rem)] flex-wrap items-center gap-2 rounded-xl border border-white/10 bg-black/85 px-3 py-2 text-xs text-white shadow-xl"
              onPointerDown={(e) => e.stopPropagation()}
              onClick={(e) => e.stopPropagation()}
            >
              <History className="h-3.5 w-3.5 shrink-0 text-white/70" />
              <span className="whitespace-nowrap">
                上次看到 <span className="font-semibold text-accent">{fmtClock(resumePrompt)}</span>
              </span>
              <button
                type="button"
                onClick={() => resolveResumePrompt(true)}
                className="h-8 rounded-full bg-accent px-3 text-xs font-medium text-white transition-colors hover:bg-accent/85"
              >
                继续播放
              </button>
              <button
                type="button"
                onClick={() => resolveResumePrompt(false)}
                className="h-8 rounded-full border border-white/20 px-3 text-xs text-white/80 transition-colors hover:text-white"
              >
                从头播放
              </button>
            </div>
          ) : null}

          {notice ? (
            <div className="pointer-events-none absolute bottom-20 left-1/2 z-20 -translate-x-1/2 rounded-full bg-black/80 px-4 py-1.5 text-xs text-fg">{notice}</div>
          ) : null}
          {error ? (
            <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 bg-black/80 px-6 text-center text-sm text-fg">
              <div className="text-red-400">{error}</div>
              <button onClick={retryWithTranscode} className="rounded-full border border-white/20 px-4 py-1.5 text-xs text-muted hover:text-fg">
                强制转码重试
              </button>
            </div>
          ) : null}

          {plan.error && !upstreamDown ? (
            <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 bg-black/80 px-6 text-center text-sm text-fg">
              <div className="text-red-400">获取播放方案失败：{(plan.error as Error).message}</div>
              <button type="button" onClick={() => void plan.refetch()} className="rounded-full border border-white/20 px-4 py-1.5 text-xs text-muted hover:text-fg">
                重试
              </button>
            </div>
          ) : null}

          {upstreamDown && upstreamDismissed ? (
            <div className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center bg-black/60 px-6 text-center text-sm text-fg">
              115 服务暂时异常，正在自动重试…
            </div>
          ) : null}

          {plan.data && !error && !plan.data.processing && !playing ? (
            <div
              onClick={togglePlay}
              className="absolute inset-0 z-[5] flex cursor-pointer items-center justify-center bg-black/15"
            >
              <span
                role="button"
                aria-label="播放"
                className="flex h-16 w-16 items-center justify-center rounded-full bg-black/70 text-white transition-colors hover:bg-black/90"
              >
                <Play className="ml-1 h-7 w-7 fill-current" />
              </span>
            </div>
          ) : null}

          {thumbHover != null && controlsVisible && thumbMeta?.ready && thumbMeta.src ? (
            <div className="pointer-events-none absolute inset-x-3 bottom-[74px] z-10" style={{ left: `${thumbHover * 100}%` }}>
              <div className="relative -translate-x-1/2">
                <div className="inline-block">
                  <div
                    className="overflow-hidden rounded border border-white/25 bg-black shadow-lg"
                    style={{
                      width: thumbMeta.tile_width,
                      height: thumbMeta.tile_height,
                      backgroundImage: `url(${thumbMeta.src})`,
                      backgroundRepeat: 'no-repeat',
                      backgroundPosition: `-${(Math.min(thumbMeta.count - 1, Math.floor(thumbHover * thumbMeta.count)) % thumbMeta.cols) * thumbMeta.tile_width}px -${Math.floor(Math.min(thumbMeta.count - 1, Math.floor(thumbHover * thumbMeta.count)) / thumbMeta.cols) * thumbMeta.tile_height}px`,
                    }}
                  />
                  <div className="mt-0.5 text-center text-[11px] text-white drop-shadow">
                    {fmtClock(Math.min(thumbMeta.count - 1, Math.floor(thumbHover * thumbMeta.count)) * thumbMeta.interval_sec)}
                  </div>
                </div>
              </div>
            </div>
          ) : null}

          {epPickerOpen && showEpisodePicker && plan.data && !error ? (
            <EpisodePicker
              seasons={episodePicker?.seasons ?? []}
              currentEpisodeId={episodePicker?.currentEpisodeId ?? 0}
              onSelectEpisode={(pos) => {
                setEpPickerOpen(false)
                episodePicker?.onSelect(pos)
              }}
              discCount={files.length}
              currentDisc={fileIndex < 0 ? 0 : fileIndex}
              onSelectDisc={(i) => {
                const f = files[i]
                if (!f) return
                setEpPickerOpen(false)
                onSelectFile(f.id)
              }}
            />
          ) : null}

          {controlsVisible ? (
            <div data-player-controls className="absolute inset-x-0 bottom-0 z-10 bg-gradient-to-t from-black/95 via-black/60 to-transparent px-3 pb-2.5 pt-12 text-white">
              <input
                type="range"
                min={0}
                max={duration > 0 ? duration : 0}
                step={0.1}
                value={Math.min(current, duration || current)}
                onChange={(e) => seekTo(Number(e.target.value))}
                onMouseMove={onSeekHover}
                onMouseLeave={() => setThumbHover(null)}
                aria-label="进度"
                className="h-2 w-full cursor-pointer accent-[var(--color-accent)]"
              />
              <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1.5 text-xs">
                {onClose && (isFullscreen || webFullscreen) ? (
                  <button
                    type="button"
                    onClick={onClose}
                    title="收起播放器，回到详情页（保持全屏）"
                    aria-label="返回详情"
                    className={ctlBtnWide}
                  >
                    <ChevronLeft className="h-5 w-5" />
                    <span className="text-[11px]">返回</span>
                  </button>
                ) : null}
                {hasDiscs ? (
                  <button
                    type="button"
                    onClick={() => switchDisc(-1)}
                    disabled={fileIndex <= 0}
                    title="上一碟"
                    aria-label="上一碟"
                    className={`${ctlBtn} disabled:opacity-30`}
                  >
                    <SkipBack className="h-4.5 w-4.5" />
                  </button>
                ) : null}
                {episodeNav ? (
                  <button
                    type="button"
                    onClick={onPrevEpisode}
                    disabled={!onPrevEpisode}
                    title="上一集"
                    aria-label="上一集"
                    className={`${ctlBtn} disabled:opacity-30`}
                  >
                    <ChevronLeft className="h-5 w-5" />
                  </button>
                ) : null}
                <button type="button" onClick={togglePlay} title="播放/暂停 (空格)" aria-label={playing ? '暂停' : '播放'} className={ctlBtn}>
                  {playing ? <Pause className="h-5 w-5" /> : <Play className="h-5 w-5" />}
                </button>
                {episodeNav ? (
                  <button
                    type="button"
                    onClick={onNextEpisode}
                    disabled={!onNextEpisode}
                    title="下一集"
                    aria-label="下一集"
                    className={`${ctlBtn} disabled:opacity-30`}
                  >
                    <ChevronRight className="h-5 w-5" />
                  </button>
                ) : null}
                {hasDiscs ? (
                  <button
                    type="button"
                    onClick={() => switchDisc(1)}
                    disabled={fileIndex >= files.length - 1}
                    title="下一碟"
                    aria-label="下一碟"
                    className={`${ctlBtn} disabled:opacity-30`}
                  >
                    <SkipForward className="h-4.5 w-4.5" />
                  </button>
                ) : null}
                <span className="tabular-nums text-white/75">
                  {fmtClock(current)} / {fmtClock(duration)}
                </span>
                <div className="flex items-center gap-0.5">
                  <button type="button" onClick={toggleMute} title="静音 (M)" aria-label="静音" className={ctlBtn}>
                    {muted || volume === 0 ? <VolumeX className="h-5 w-5" /> : <Volume2 className="h-5 w-5" />}
                  </button>
                  <input
                    type="range"
                    min={0}
                    max={1}
                    step={0.05}
                    value={muted ? 0 : volume}
                    onChange={(e) => {
                      const v = videoRef.current
                      if (!v) return
                      const val = Number(e.target.value)
                      v.volume = val
                      v.muted = val === 0
                    }}
                    aria-label="音量"
                    className={`${touch || tablet ? 'w-24' : 'w-16 md:w-20'} accent-[var(--color-accent)]`}
                  />
                  {speedText ? (
                    <span
                      className="ml-1 min-w-[74px] whitespace-nowrap text-[11px] tabular-nums text-white/65"
                      title="115 实时读取速度"
                    >
                      <span className="text-white/40">115</span> {speedText}
                    </span>
                  ) : null}
                </div>
                <div className="ml-auto flex flex-wrap items-center justify-end gap-1.5">
                  <label className="flex items-center gap-1 text-[11px] text-white/70" title="字幕选择">
                    <span>字幕</span>
                    <select
                      aria-label="字幕"
                      value={subKey}
                      disabled={selectableSubtitles.length === 0 && unsupportedSubtitles.length === 0}
                      onChange={(e) => onSelectSubtitle(e.target.value)}
                      className="h-9 max-w-[140px] rounded-lg border border-white/15 bg-black/70 px-1.5 text-xs text-white disabled:opacity-65 md:max-w-[170px]"
                    >
                      <option value="off">{selectableSubtitles.length === 0 ? '无字幕' : '关闭'}</option>
                      {selectableSubtitles.map((t) => (
                        <option key={t.key} value={t.key}>
                          {subtitleLabel(t)}
                          {t.burnable ? '（烧录）' : ''}
                        </option>
                      ))}
                      {unsupportedSubtitles.map((t) => (
                        <option key={t.key} value={t.key} disabled>
                          {unsupportedSubtitleLabel(t)}
                        </option>
                      ))}
                    </select>
                    {burnSub > 0 ? (
                      <span className="text-[10px] text-amber-300" title="图形字幕转码烧录进画面">
                        烧录
                      </span>
                    ) : null}
                  </label>
                  {audioTracks.length > 1 ? (
                    <label className="flex items-center gap-1 text-[11px] text-white/70" title="音轨选择">
                      <span>音轨</span>
                      <select
                        aria-label="音轨"
                        value={audio}
                        onChange={(e) => onSelectAudio(Number(e.target.value))}
                        className="h-9 max-w-[140px] rounded-lg border border-white/15 bg-black/70 px-1.5 text-xs text-white md:max-w-[170px]"
                      >
                        {audioTracks.map((t) => (
                          <option key={t.ordinal} value={t.ordinal}>
                            {`${t.ordinal + 1} · ${t.language || t.codec}${t.channels ? ` · ${t.channels}ch` : ''}`}
                          </option>
                        ))}
                      </select>
                    </label>
                  ) : null}
                  {showEpisodePicker ? (
                    <button
                      type="button"
                      onClick={() => setEpPickerOpen((v) => !v)}
                      title="选集"
                      aria-label="选集"
                      aria-pressed={epPickerOpen}
                      className={`${ctlBtnWide} ${epPickerOpen ? 'bg-white/15' : ''}`}
                    >
                      <ListVideo className={`h-5 w-5 ${epPickerOpen ? 'text-accent' : ''}`} />
                      <span className="text-[11px]">选集</span>
                    </button>
                  ) : null}
                  <label className="flex items-center gap-1 text-[11px] text-white/70" title="倍速">
                    <span>倍速</span>
                    <select
                      aria-label="倍速"
                      value={rate}
                      onChange={(e) => {
                        const r = Number(e.target.value)
                        const v = videoRef.current
                        if (v) v.playbackRate = r
                        setRate(r)
                        prefsRef.current = patchPlayPrefs({ rate: r })
                      }}
                      className="h-9 rounded-lg border border-white/15 bg-black/70 px-1.5 text-xs text-white"
                    >
                      {RATES.map((r) => (
                        <option key={r} value={r}>
                          {r}x
                        </option>
                      ))}
                    </select>
                  </label>
                  <button type="button" onClick={screenshot} title="截帧设封面 (C)" aria-label="截帧设封面" className={ctlBtn}>
                    <Camera className="h-5 w-5" />
                  </button>
                  <button
                    type="button"
                    onClick={toggleWebFullscreen}
                    title="网页全屏 (W) · 铺满浏览器窗口"
                    aria-label={webFullscreen ? '退出网页全屏' : '网页全屏'}
                    aria-pressed={webFullscreen}
                    className={ctlBtnWide}
                  >
                    {webFullscreen ? <Shrink className="h-5 w-5" /> : <Expand className="h-5 w-5" />}
                    <span className="text-[11px]">{webFullscreen ? '退出网页全屏' : '网页全屏'}</span>
                  </button>
                  <button type="button" onClick={toggleFullscreen} title="全屏 (F) · 显示器全屏" aria-label="全屏" className={ctlBtnWide}>
                    {isFullscreen ? <Minimize className="h-5 w-5" /> : <Maximize className="h-5 w-5" />}
                    <span className="text-[11px]">{isFullscreen ? '退出全屏' : '全屏'}</span>
                  </button>
                </div>
              </div>
            </div>
          ) : null}
        </div>
      </div>

      <Modal
        open={upstreamDown && !upstreamDismissed}
        title="115 服务暂时异常"
        onClose={() => setUpstreamDismissed(true)}
        widthClass="max-w-md"
      >
        <div className="space-y-4 text-sm text-muted">
          <p>115 暂时无法提供播放链接，稍后会自动重试。</p>
          <div className="flex justify-end">
            <button
              type="button"
              onClick={() => setUpstreamDismissed(true)}
              className="h-9 rounded-full border border-white/15 px-4 text-xs text-fg transition-colors hover:bg-white/[0.06]"
            >
              知道了
            </button>
          </div>
        </div>
      </Modal>

      {plan.data ? (
        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
          <span>
            level {plan.data.level} · {plan.data.protocol}
            {plan.data.reason ? ` · ${plan.data.reason}` : ''}
          </span>
          <span className="text-dim">
            {touch ? '点画面显隐控件 · 双击两侧快进/快退10秒 · 横滑拖动定位 · 长按2倍速 · 全屏时右半屏上下滑调音量' : '快捷键：空格 播放/暂停 · ←/→ 10s · F 显示器全屏 · W 网页全屏 · M 静音 · C 截帧'}
          </span>
        </div>
      ) : null}
    </div>
  )
}
