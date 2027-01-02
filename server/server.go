package main

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/scan"
	"github.com/neodeng23/Vela/core/scrape"
	"github.com/neodeng23/Vela/core/transcode"
)

// setting115Cookie is the setting key holding the persisted 115 cookie string.
const setting115Cookie = "115.cookie"

// client115 is the subset of the 115 client the HTTP handlers use.
type client115 interface {
	CheckAlive(ctx context.Context) (bool, error)
	SpaceUsage(ctx context.Context) (*c115.SpaceUsage, error)
}

// files115 is the subset of the 115 client used for file operations
// (move / delete / rename / mkdir / browse).
type files115 interface {
	ListDir(ctx context.Context, cid string, offset, limit int) ([]c115.Entry, int, error)
	ListAllDir(ctx context.Context, cid string) ([]c115.Entry, error)
	Move(ctx context.Context, fids []string, parentCID string) error
	Delete(ctx context.Context, fids []string, parentCID string) error
	Rename(ctx context.Context, fid, newName string) error
	Mkdir(ctx context.Context, parentCID, name string) (string, error)
	CategoryPath(ctx context.Context, cid string) (string, []c115.PathNode, error)
}

// directURLer is the subset of the 115 client the playback relay needs to
// resolve CDN links (a test seam like client115 / files115).
type directURLer interface {
	DirectURL(ctx context.Context, pickcode string) (*c115.DirectURL, error)
	InvalidateDirect(pickcode string)
}

// qrProvider is the QR login flow the HTTP handlers drive.
type qrProvider interface {
	Start(ctx context.Context) (*c115.QRSession, error)
	Poll(ctx context.Context, s *c115.QRSession) (c115.QRStatus, string, error)
	Login(ctx context.Context, s *c115.QRSession) (string, error)
	ImagePNG(ctx context.Context, s *c115.QRSession) ([]byte, error)
}

type qrSession struct {
	session   *c115.QRSession
	qr        qrProvider
	createdAt time.Time
}

type server struct {
	q  *model.Queries
	db *sql.DB

	mu            sync.RWMutex
	cli           client115         // nil = no 115 cookie configured
	fs            files115          // file operations client (same cookie)
	play          directURLer       // playback client: same cookie, no scan pacing
	directBatch   *directURLBatcher // batcher behind play: coalesces + paces 115 downurl calls
	relayGate     *keyedSemaphore
	playCheckSem  chan struct{}   // play-check worker slots (playCheckConcurrency)
	hlsSourceGate *keyedSemaphore // one ffmpeg per 115 pickcode (upstream c=2 link)
	hlsMu         sync.Mutex
	hlsRuns       map[string]*hlsSession // running ffmpeg segment session per cache dir

	newQR func() qrProvider
	// loginApp is the 115 client channel the QR login binds to. 115 allows
	// one active session per channel, so instances sharing an account must
	// differ (Mac backend: alipaymini default; Windows standalone: wechatmini).
	loginApp string
	shutdown func()
	serveCtx context.Context

	scanMu sync.Mutex

	jobMu         sync.Mutex
	jobCancel     map[int64]*jobRunner
	bgJobs        int
	bgJobsChanged chan struct{}

	// jobStallTimeout is how long a running job may go without a progress
	// update before the watchdog declares it stuck. Listing a local library
	// reports every 200 files and 115 listings report per page; a silent
	// window this long means the runner is blocked in a syscall it cannot
	// leave (TCC prompt, dead mount), not merely slow.
	jobStallTimeout time.Duration

	dataDir string
	port    int
	scrape  *scrape.Service

	transMu sync.Mutex
	trans   *transcode.Manager

	// playCheckStages holds the in-flight play-check stage text per file id
	// (only for progress display while a check runs; cleared when it ends).
	playCheckStages sync.Map

	schedulerTickDur time.Duration

	previewMu sync.Mutex
	previews  map[string]*previewEntry

	// 时间轴预览（thumbs）生成队列：全局串行，播放期间暂停。
	thumbsMu     sync.Mutex
	thumbsQueue  []thumbsQueueItem
	thumbsBusy   bool
	thumbsActive int64

	// 最近一次播放取流时间；缩略图生成在播放期间暂停。
	playbackMu sync.Mutex
	playbackAt time.Time

	imageMu        sync.RWMutex    // image cleanup takes Lock; lazy thumbnail generation takes RLock
	imageGen       *keyedSemaphore // serializes lazy thumbnail generation per image+size
	imageThumbGate *keyedSemaphore // global cap on concurrent image-thumb ffmpeg jobs

	qrMu       sync.Mutex
	qrSessions map[string]*qrSession

	speedMu     sync.Mutex
	relaySpeeds map[int64][]relaySpeedSample

	// Latest upstream health per file published by running relayStream
	// watchdogs (stream-stats).
	relayLiveMu sync.Mutex
	relayLive   map[int64]relayLiveStats

	upstreamMu    sync.Mutex
	upstreamErrAt map[int64]time.Time // last 115 link failure per media file

	syncMu      sync.Mutex
	syncCtlMu   sync.Mutex
	syncCtl     *syncRunControl
	syncRunning bool
	syncProgMu  sync.Mutex
	syncProg    syncProgressState
}

func newServer(q *model.Queries, db *sql.DB) *server {
	s := &server{
		q:               q,
		db:              db,
		loginApp:        c115.DefaultQRLoginApp,
		qrSessions:      map[string]*qrSession{},
		relayGate:       newKeyedSemaphore(2),
		playCheckSem:    make(chan struct{}, playCheckConcurrency),
		hlsSourceGate:   newKeyedSemaphore(1),
		hlsRuns:         map[string]*hlsSession{},
		imageGen:        newKeyedSemaphore(1),
		imageThumbGate:  newKeyedSemaphore(imageThumbConcurrency),
		serveCtx:        context.Background(),
		jobStallTimeout: 120 * time.Second,
	}
	s.newQR = func() qrProvider { return c115.NewQRLoginApp(s.loginApp) }
	return s
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/healthz", s.handleHealthz)
	mux.HandleFunc("GET /api/115/status", s.handle115Status)
	mux.HandleFunc("GET /api/115/qr", s.handle115QR)
	mux.HandleFunc("POST /api/115/qr/poll", s.handle115QRPoll)
	mux.HandleFunc("GET /api/libraries", s.handleListLibraries)
	mux.HandleFunc("POST /api/libraries", s.handleCreateLibrary)
	mux.HandleFunc("POST /api/libraries/{id}/scan", s.handleScanLibrary)
	mux.HandleFunc("POST /api/libraries/{id}/scrape", s.handleScrapeLibrary)
	mux.HandleFunc("PATCH /api/libraries/{id}", s.handlePatchLibrary)
	mux.HandleFunc("GET /api/jobs", s.handleListJobs)
	mux.HandleFunc("GET /api/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", s.handleCancelJob)
	mux.HandleFunc("POST /api/jobs/{id}/retry", s.handleRetryJob)
	mux.HandleFunc("GET /api/unmatched", s.handleUnmatched)
	mux.HandleFunc("POST /api/unmatched/ignore", s.handleUnmatchedIgnoreBatch)
	mux.HandleFunc("POST /api/unmatched/{id}/attach", s.handleUnmatchedAttach)
	mux.HandleFunc("POST /api/unmatched/{id}/create", s.handleUnmatchedCreate)
	mux.HandleFunc("POST /api/unmatched/{id}/ignore", s.handleUnmatchedIgnore)
	mux.HandleFunc("GET /api/libraries/{id}/categories", s.handleLibraryCategories)
	mux.HandleFunc("GET /api/libraries/{id}/folders", s.handleLibraryFolders)
	mux.HandleFunc("GET /api/libraries/{id}/folders/search", s.handleLibraryFolderSearch)
	mux.HandleFunc("GET /api/libraries/{id}/folders/media", s.handleFolderCoverCandidates)
	mux.HandleFunc("POST /api/libraries/{id}/folders/delete", s.handleDeleteLibraryFolder)
	mux.HandleFunc("POST /api/libraries/{id}/folders/move", s.handleMoveLibraryFolder)
	mux.HandleFunc("POST /api/libraries/{id}/folders/frame-cover", s.handleFolderFrameCover)
	mux.HandleFunc("PUT /api/libraries/{id}/folder-cover", s.handleFolderCoverSet)
	mux.HandleFunc("POST /api/libraries/{id}/folder-cover", s.handleFolderCoverUpload)
	mux.HandleFunc("DELETE /api/libraries/{id}/folder-cover", s.handleFolderCoverDelete)
	mux.HandleFunc("GET /api/libraries/{id}/folder-cover/file", s.handleFolderCoverFile)
	mux.HandleFunc("POST /api/libraries/{id}/folder-scrapable", s.handleFolderScrapable)
	mux.HandleFunc("GET /api/series/{id}", s.handleSeriesDetail)
	mux.HandleFunc("GET /api/works", s.handleListWorks)
	mux.HandleFunc("GET /api/works/{id}", s.handleGetWork)
	mux.HandleFunc("PATCH /api/works/{id}", s.handlePatchWork)
	mux.HandleFunc("GET /api/works/{id}/play-check", s.handleGetPlayCheck)
	mux.HandleFunc("POST /api/works/{id}/play-check", s.handleStartPlayCheck)
	mux.HandleFunc("POST /api/works/{id}/tags", s.handleMutateWorkTag)
	mux.HandleFunc("POST /api/works/{id}/cover", s.handleWorkCover)
	mux.HandleFunc("DELETE /api/works/{id}/cover", s.handleDeleteWorkCover)
	mux.HandleFunc("POST /api/works/{id}/scrape/clear", s.handleClearWorkScrape)
	mux.HandleFunc("POST /api/works/batch", s.handleBatchWorks)
	mux.HandleFunc("POST /api/works/{id}/scrape/preview", s.handleScrapePreview)
	mux.HandleFunc("POST /api/works/{id}/scrape/apply", s.handleScrapeApply)
	mux.HandleFunc("POST /api/works/{id}/scrape/search", s.handleScrapeSearch)
	mux.HandleFunc("POST /api/works/{id}/scrape/candidate", s.handleScrapeCandidate)
	mux.HandleFunc("GET /api/works/{id}/scrape/links", s.handleScrapeLinks)
	mux.HandleFunc("GET /api/persons", s.handleListPersons)
	mux.HandleFunc("POST /api/persons", s.handleCreatePerson)
	mux.HandleFunc("POST /api/persons/merge", s.handlePersonMerge)
	mux.HandleFunc("POST /api/persons/{id}/scrape-profile", s.handlePersonScrapeProfile)
	mux.HandleFunc("GET /api/persons/{id}", s.handleGetPerson)
	mux.HandleFunc("GET /api/persons/{id}/merge-candidates", s.handlePersonMergeCandidates)
	mux.HandleFunc("POST /api/persons/{id}/merge-candidates/dismiss", s.handlePersonDismissCandidate)
	mux.HandleFunc("PATCH /api/persons/{id}", s.handlePatchPerson)
	mux.HandleFunc("GET /api/persons/{id}/gfriends", s.handlePersonGfriends)
	mux.HandleFunc("POST /api/persons/{id}/avatar", s.handlePersonAvatar)
	mux.HandleFunc("GET /api/tags", s.handleListTags)
	mux.HandleFunc("GET /api/makers", s.handleListMakers)
	mux.HandleFunc("GET /api/tags/{id}", s.handleGetTag)
	mux.HandleFunc("GET /api/continue", s.handleContinueWatching)
	mux.HandleFunc("PUT /api/progress/{workId}", s.handlePutProgress)
	mux.HandleFunc("PUT /api/progress/{workId}/tracks", s.handlePutPlayTracks)
	mux.HandleFunc("POST /api/images/cleanup", s.handleImageCleanup)
	mux.HandleFunc("GET /image/{id}", s.handleImage)
	mux.HandleFunc("GET /api/files/{id}/plan", withPlaybackCORS(s.handleMediaPlan))
	mux.HandleFunc("OPTIONS /api/files/{id}/plan", withPlaybackCORS(s.handleMediaPlan))
	mux.HandleFunc("PATCH /api/files/{id}/projection", s.handlePatchProjection)
	mux.HandleFunc("GET /api/files/{id}/tracks", withPlaybackCORS(s.handleFileTracks))
	mux.HandleFunc("GET /api/files/{id}/subtitles/{name}", withPlaybackCORS(s.handleFileSubtitle))
	mux.HandleFunc("GET /api/files/{id}/thumbs", s.handleFileThumbs)
	mux.HandleFunc("POST /api/files/{id}/thumbs", s.handleFileThumbsGenerate)
	mux.HandleFunc("GET /api/files/{id}/thumbs.jpg", s.handleFileThumbsImage)
	mux.HandleFunc("GET /api/files/{id}/image", s.handleFileImage)
	mux.HandleFunc("POST /api/files/{id}/rename", s.handleFileRename)
	mux.HandleFunc("POST /api/files/{id}/move", s.handleFileMove)
	mux.HandleFunc("DELETE /api/files/{id}", s.handleFileDelete)
	mux.HandleFunc("POST /api/files/{id}/frame-cover", s.handleFileFrameCover)
	mux.HandleFunc("GET /api/115/browse", s.handle115Browse)
	mux.HandleFunc("GET /api/115/category-path", s.handle115CategoryPath)
	mux.HandleFunc("GET /api/115/files", s.handle115Files)
	mux.HandleFunc("POST /api/115/files/rename", s.handle115FileRename)
	mux.HandleFunc("POST /api/115/files/delete", s.handle115FilesDelete)
	mux.HandleFunc("POST /api/115/files/move", s.handle115FilesMove)
	mux.HandleFunc("GET /api/fs/browse", s.handleFSBrowse)
	mux.HandleFunc("POST /api/folders", s.handleCreateFolder)
	mux.HandleFunc("GET /api/files/{id}/stream", withPlaybackCORS(s.handleMediaStream))
	mux.HandleFunc("OPTIONS /api/files/{id}/stream", withPlaybackCORS(s.handleMediaStream))
	mux.HandleFunc("GET /api/files/{id}/hls/{name}", withPlaybackCORS(s.handleMediaHLS))
	mux.HandleFunc("OPTIONS /api/files/{id}/hls/{name}", withPlaybackCORS(s.handleMediaHLS))
	mux.HandleFunc("POST /api/works/{id}/scrape", s.handleScrapeWork)
	mux.HandleFunc("GET /api/files/{id}/stream-stats", s.handleStreamStats)
	mux.HandleFunc("POST /api/client-log", s.handleClientLog)
	mux.HandleFunc("GET /api/ui/library-filter", s.handleGetUILibraryFilter)
	mux.HandleFunc("PUT /api/ui/library-filter", s.handlePutUILibraryFilter)
	mux.HandleFunc("POST /api/duplicates/dismiss", s.handleDismissDuplicate)
	mux.HandleFunc("DELETE /api/duplicates/dismiss", s.handleRestoreDuplicates)
	mux.HandleFunc("GET /api/media/invalid", s.handleListInvalidMedia)
	mux.HandleFunc("POST /api/media/invalid/cleanup", s.handleCleanupInvalidMedia)
	mux.HandleFunc("GET /api/duplicates/media", s.handleListDuplicateMedia)
	mux.HandleFunc("POST /api/duplicates/media/resolve", s.handleResolveDuplicateMedia)
	mux.HandleFunc("GET /api/duplicates/works", s.handleListWorkDuplicateMedia)
	mux.HandleFunc("POST /api/duplicates/works/resolve", s.handleResolveWorkDuplicateMedia)
	mux.HandleFunc("POST /api/duplicates/works/replace", s.handleReplaceWorkDuplicate)
	mux.HandleFunc("POST /api/libraries/{id}/empty-folders/check", s.handleCheckEmptyFolders)
	mux.HandleFunc("POST /api/libraries/{id}/empty-folders/delete", s.handleDeleteEmptyFolders)
	mux.HandleFunc("GET /api/agent/v1/manifest", s.handleAgentManifest)
	mux.HandleFunc("GET /api/agent/v1/state", s.handleAgentState)
	mux.HandleFunc("GET /api/scrape/sources", s.handleScrapeSources)
	mux.HandleFunc("DELETE /api/scrape/sources/{source}/cooldown", s.handleClearScrapeCooldown)
	mux.HandleFunc("GET /api/scrape/routing", s.handleGetScrapeRouting)
	mux.HandleFunc("PUT /api/scrape/routing", s.handlePutScrapeRouting)
	mux.HandleFunc("GET /vr", s.handleVRList)
	mux.HandleFunc("GET /vr/{id}", s.handleVRDetail)
	mux.HandleFunc("GET /api/tls/info", s.handleTLSConfig)
	mux.HandleFunc("GET /api/tls/ca.crt", s.handleTLSConfig)
	mux.HandleFunc("GET /api/logs", s.handleLogsTail)
	mux.HandleFunc("GET /api/logs/archive", s.handleLogsArchive)
	mux.HandleFunc("GET /api/settings", s.handleListSettings)
	mux.HandleFunc("PUT /api/settings", s.handlePutSetting)
	mux.HandleFunc("POST /api/settings/test", s.handleTestSetting)
	mux.HandleFunc("GET /api/cache/stats", s.handleCacheStats)
	mux.HandleFunc("POST /api/cache/clean", s.handleCacheClean)
	mux.HandleFunc("POST /api/shutdown", s.handleShutdown)
	mux.HandleFunc("GET /api/backup", s.handleBackup)
	mux.HandleFunc("POST /api/sync/export", s.handleSyncExport)
	mux.HandleFunc("POST /api/sync/images", s.handleSyncImages)
	mux.HandleFunc("POST /api/sync/merge", s.handleSyncMerge)
	mux.HandleFunc("GET /api/sync/status", s.handleSyncStatus)
	mux.HandleFunc("POST /api/sync/pause", s.handleSyncPause)
	mux.HandleFunc("POST /api/sync/resume", s.handleSyncResume)
	mux.HandleFunc("POST /api/sync/cancel", s.handleSyncCancel)
	mux.HandleFunc("PUT /api/sync/config", s.handleSyncConfig)
	mux.HandleFunc("POST /api/sync/run", s.handleSyncRun)
	mux.HandleFunc("/", s.handleWeb)
	return logRequests(withIdentity(guardWrites(mux)))
}

func (s *server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		writeError(w, http.StatusForbidden, "shutdown is only allowed from loopback")
		return
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		writeError(w, http.StatusForbidden, "shutdown is only allowed from loopback")
		return
	}
	if token := os.Getenv("VELA_SHUTDOWN_TOKEN"); token != "" {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Vela-Shutdown-Token")), []byte(token)) != 1 {
			writeError(w, http.StatusForbidden, "invalid shutdown token")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	// Flush the 200 before canceling serveCtx: request contexts are derived
	// from it, and we must not cancel our own response before it is sent.
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	if s.shutdown != nil {
		go s.shutdown()
	}
}

// load115Cookie loads the persisted cookie (if any) and creates the client.
func (s *server) load115Cookie(ctx context.Context) error {
	raw, err := s.q.GetSetting(ctx, setting115Cookie)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	cli, err := c115.New(raw)
	if err != nil {
		return err
	}
	play, err := c115.New(raw, c115.WithoutLimiter())
	if err != nil {
		return err
	}
	batch := newDirectURLBatcher(play)
	s.mu.Lock()
	s.cli = cli
	s.fs = cli
	s.play = batch
	s.directBatch = batch
	s.mu.Unlock()
	return nil
}

// save115Cookie persists the cookie and switches the live client to it.
func (s *server) save115Cookie(ctx context.Context, cookie string) error {
	cli, err := c115.New(cookie)
	if err != nil {
		return err
	}
	play, err := c115.New(cookie, c115.WithoutLimiter())
	if err != nil {
		return err
	}
	batch := newDirectURLBatcher(play)
	err = s.q.SetSetting(ctx, model.SetSettingParams{Key: setting115Cookie, Value: cookie, UpdatedAt: model.Now()})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.cli = cli
	s.fs = cli
	s.play = batch
	s.directBatch = batch
	s.mu.Unlock()
	return nil
}

func (s *server) files115() files115 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.fs
}

func (s *server) playback115() directURLer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.play
}

func (s *server) current115() client115 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cli
}

// runServe starts the HTTP server and blocks until ctx is done.
func runServe(ctx context.Context, port int, dataDir, loginApp, host string) error {
	if err := mkdirAll(dataDir); err != nil {
		return err
	}
	if err := prepareRuntimeDirs(dataDir); err != nil {
		return err
	}
	// A pulled snapshot is swapped in before the database is opened (the
	// import runs while nothing else holds the DB).
	applyPendingSync(dataDir)
	db, q, err := model.Open(dbPath(dataDir))
	if err != nil {
		return err
	}
	defer db.Close()

	s := newServer(q, db)
	serveCtx, cancelServe := context.WithCancel(ctx)
	defer cancelServe()
	s.serveCtx = serveCtx
	s.shutdown = cancelServe
	s.dataDir = dataDir
	s.port = port
	if loginApp = strings.TrimSpace(loginApp); loginApp != "" {
		s.loginApp = loginApp
	}
	cleanPlaybackCache(dataDir, 24*time.Hour)
	s.cleanImageThumbCache(dataDir, imageThumbCacheMaxBytes)
	if err := s.load115Cookie(ctx); err != nil {
		slog.Warn("115 cookie not usable", "err", err)
	}
	// Jobs left running by a previous process can never finish; mark them
	// interrupted so the UI can offer a retry.
	if err := q.MarkJobsInterrupted(ctx, nsStr(model.Now())); err != nil {
		slog.Warn("mark interrupted jobs", "err", err)
	}
	s.backfillImageDimensions(ctx)
	s.backfillPersonCategories(ctx)
	s.backfillDirectorPersons(ctx)
	// Touch local library roots at startup: on macOS this raises the TCC
	// network-volume permission prompt now rather than at first PVR play.
	s.warmLocalLibraryAccess(serveCtx)

	go s.runScheduler(serveCtx)
	handler := s.routes()
	httpSrv := &http.Server{
		Addr:              listenAddr(host, port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return serveCtx
		},
	}
	var httpsSrv *http.Server
	if certFile, keyFile, caFile, terr := ensureTLS(dataDir); terr != nil {
		slog.Warn("tls disabled", "err", terr)
	} else {
		httpsSrv = &http.Server{
			Addr:              listenAddr(host, port+1),
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			BaseContext: func(net.Listener) context.Context {
				return serveCtx
			},
		}
		go func() {
			if err := httpsSrv.ListenAndServeTLS(certFile, keyFile); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Warn("https listener stopped", "err", err)
			}
		}()
		slog.Info("https listening", "port", port+1, "ca", caFile)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.ListenAndServe() }()
	slog.Info("vela-server listening", "addr", httpSrv.Addr, "data", dataDir)

	select {
	case <-serveCtx.Done():
		// Cancel background work first so handlers parked in sync pull or jobs
		// unblock and run their cleanup defers before Shutdown returns. HTTP
		// and HTTPS each get their own bounded drain budget.
		s.stopBackgroundWork()
		httpDrainCtx, cancelHTTP := context.WithTimeout(context.Background(), 5*time.Second)
		_ = httpSrv.Shutdown(httpDrainCtx)
		cancelHTTP()
		if httpsSrv != nil {
			httpsDrainCtx, cancelHTTPS := context.WithTimeout(context.Background(), 5*time.Second)
			_ = httpsSrv.Shutdown(httpsDrainCtx)
			cancelHTTPS()
		}
		s.waitJobsDrained(3 * time.Second)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// warmLocalLibraryAccess opens every local library root once at startup so
// macOS shows its "allow access to network volumes" (TCC) prompt when the
// server launches instead of the first time a local video is played. Probes
// run in the background; a blocked probe times out and leaves the (still
// pending) system prompt on screen.
func (s *server) warmLocalLibraryAccess(ctx context.Context) {
	libs, err := s.q.ListLibraries(ctx)
	if err != nil {
		return
	}
	probe := &scan.Scanner{Q: s.q}
	for _, lib := range libs {
		if lib.Source != "local" {
			continue
		}
		root := strings.TrimSpace(lib.RootPath.String)
		if root == "" {
			continue
		}
		go func(name, root string) {
			if err := probe.ProbeLocalRoot(root); err != nil {
				slog.Warn("local library root not accessible yet", "library", name, "root", root, "err", err)
				return
			}
			slog.Info("local library root accessible", "library", name, "root", root)
		}(lib.Name, root)
	}
}

// stopBackgroundWork cancels sync pulls, registered job runners and detached
// transcode jobs so graceful shutdown does not leave half-cleaned files or
// orphaned ffmpeg children behind.
func (s *server) stopBackgroundWork() {
	s.cancelSync()
	s.cancelAllJobs()
	s.cancelAllHLSSessions()
	s.transMu.Lock()
	t := s.trans
	s.transMu.Unlock()
	if t != nil {
		t.CancelAll()
	}
}

// scrapeService returns the scrape service, constructing it lazily so tests
// that only exercise other handlers do not need a data dir.
func (s *server) scrapeService() *scrape.Service {
	if s.scrape == nil {
		s.scrape = scrape.NewService(s.q, s.db, s.dataDir)
	}
	return s.scrape
}
