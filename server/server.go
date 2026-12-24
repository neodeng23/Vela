package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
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

	mu        sync.RWMutex
	cli       client115    // nil = no 115 cookie configured
	play      *c115.Client // playback client: same cookie, no scan pacing
	relayGate *keyedSemaphore

	newQR func() qrProvider

	scanMu sync.Mutex

	dataDir string
	port    int
	scrape  *scrape.Service

	transMu sync.Mutex
	trans   *transcode.Manager

	qrMu       sync.Mutex
	qrSessions map[string]*qrSession
}

func newServer(q *model.Queries, db *sql.DB) *server {
	return &server{
		q:          q,
		db:         db,
		newQR:      func() qrProvider { return c115.NewQRLogin() },
		qrSessions: map[string]*qrSession{},
		relayGate:  newKeyedSemaphore(2),
	}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/115/status", s.handle115Status)
	mux.HandleFunc("GET /api/115/qr", s.handle115QR)
	mux.HandleFunc("POST /api/115/qr/poll", s.handle115QRPoll)
	mux.HandleFunc("GET /api/libraries", s.handleListLibraries)
	mux.HandleFunc("POST /api/libraries", s.handleCreateLibrary)
	mux.HandleFunc("POST /api/libraries/{id}/scan", s.handleScanLibrary)
	mux.HandleFunc("POST /api/libraries/{id}/scrape", s.handleScrapeLibrary)
	mux.HandleFunc("GET /api/jobs", s.handleListJobs)
	mux.HandleFunc("GET /api/jobs/{id}", s.handleGetJob)
	mux.HandleFunc("GET /api/unmatched", s.handleUnmatched)
	mux.HandleFunc("GET /api/works/{id}", s.handleGetWork)
	mux.HandleFunc("GET /api/files/{id}/plan", s.handleMediaPlan)
	mux.HandleFunc("GET /api/files/{id}/stream", s.handleMediaStream)
	mux.HandleFunc("GET /api/files/{id}/hls/{name}", s.handleMediaHLS)
	mux.HandleFunc("POST /api/works/{id}/scrape", s.handleScrapeWork)
	mux.HandleFunc("GET /api/scrape/sources", s.handleScrapeSources)
	mux.HandleFunc("DELETE /api/scrape/sources/{source}/cooldown", s.handleClearScrapeCooldown)
	mux.HandleFunc("GET /api/scrape/routing", s.handleGetScrapeRouting)
	mux.HandleFunc("PUT /api/scrape/routing", s.handlePutScrapeRouting)
	return logRequests(mux)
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
	s.mu.Lock()
	s.cli = cli
	s.play = play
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
	err = s.q.SetSetting(ctx, model.SetSettingParams{Key: setting115Cookie, Value: cookie, UpdatedAt: model.Now()})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.cli = cli
	s.play = play
	s.mu.Unlock()
	return nil
}

func (s *server) playback115() *c115.Client {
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
func runServe(ctx context.Context, port int, dataDir string) error {
	if err := mkdirAll(dataDir); err != nil {
		return err
	}
	db, q, err := model.Open(dbPath(dataDir))
	if err != nil {
		return err
	}
	defer db.Close()

	s := newServer(q, db)
	s.dataDir = dataDir
	s.port = port
	cleanPlaybackCache(dataDir, 24*time.Hour)
	if err := s.load115Cookie(ctx); err != nil {
		slog.Warn("115 cookie not usable", "err", err)
	}
	// Jobs left running by a previous process can never finish; mark them
	// interrupted so the UI can offer a retry.
	if err := q.MarkJobsInterrupted(ctx, nsStr(model.Now())); err != nil {
		slog.Warn("mark interrupted jobs", "err", err)
	}

	httpSrv := &http.Server{
		Addr:              listenAddr(port),
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.ListenAndServe() }()
	slog.Info("vela-server listening", "addr", httpSrv.Addr, "data", dataDir)

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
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
