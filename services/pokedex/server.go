package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-faster/jx"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ogen-go/ogen/middleware"
	"github.com/ogen-go/ogen/ogenerrors"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

var (
	// Labelled by route, not operation: the real status is only known
	// below ogen, where the operation id is not. Latency below keeps
	// operation because it can see it.
	requests = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Requests by route, method and status.",
	}, []string{"route", "method", "status"})

	latency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "Request latency by operation and method.",
		Buckets: prometheus.DefBuckets,
	}, []string{"operation", "method"})
)

type service struct {
	dex     *pokedex
	battles store
	rng     *lockedRand

	// ready backs the readiness probe. Nil without a database.
	ready func(context.Context) error
}

// GetReadyz is readiness and pings the database, so a pod that has
// lost its database is taken out of the Service.
func (s service) GetReadyz(ctx context.Context) (api.GetReadyzRes, error) {
	if s.ready == nil {
		return &api.Health{Status: api.HealthStatusOk}, nil
	}
	// Shorter than the probe's own 3s timeout, so a hung check fails
	// as unready rather than as a probe timeout.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.ready(ctx); err != nil {
		slog.Warn("readiness check failed", "err", err)
		return &api.Error{Message: "database unreachable"}, nil
	}
	return &api.Health{Status: api.HealthStatusOk}, nil
}

// GetHealthz is liveness: static on purpose, so a database blip does
// not turn into a crash loop.
func (service) GetHealthz(context.Context) (*api.Health, error) {
	return &api.Health{Status: api.HealthStatusOk}, nil
}

func (service) GetRoot(context.Context) (*api.Identity, error) {
	return &api.Identity{Service: "pokedex", Version: version}, nil
}

func (s service) ListPokemon(_ context.Context, params api.ListPokemonParams) (*api.PokemonList, error) {
	limit := 0
	if params.Limit.Set {
		limit = params.Limit.Value
	}
	found, next := s.dex.list(params.Type.Or(""), params.After.Or(""), limit)
	out := &api.PokemonList{Count: len(found), Pokemon: found}
	if next != "" {
		out.NextCursor = api.NewOptString(next)
	}
	return out, nil
}

func (s service) GetPokemon(_ context.Context, params api.GetPokemonParams) (api.GetPokemonRes, error) {
	mon, ok := s.dex.get(params.Name)
	if !ok {
		return &api.Error{Message: "no pokemon named " + params.Name}, nil
	}
	return &mon, nil
}

func (s service) ListPokemonMoves(_ context.Context, params api.ListPokemonMovesParams) (api.ListPokemonMovesRes, error) {
	moves, ok := s.dex.learnableFor(params.Name)
	if !ok {
		return &api.Error{Message: "no pokemon named " + params.Name}, nil
	}
	return &api.MoveList{Count: len(moves), Moves: moves}, nil
}

func (s service) ListMoves(context.Context) (*api.MoveList, error) {
	moves := s.dex.allMoves()
	return &api.MoveList{Count: len(moves), Moves: moves}, nil
}

func (s service) GetMove(_ context.Context, params api.GetMoveParams) (api.GetMoveRes, error) {
	mv, ok := s.dex.move(params.Name)
	if !ok {
		return &api.Error{Message: "no move named " + params.Name}, nil
	}
	return &mv, nil
}

func (s service) ListTypes(context.Context) (*api.TypeList, error) {
	return &api.TypeList{Types: s.dex.types()}, nil
}

// NewError renders any non-typed handler error as a 500 with a
// generic message. Real error text can leak SQLSTATE, constraint and
// column names, so it only reaches Loki, keyed on the correlation id
// echoed to the client.
func (service) NewError(_ context.Context, err error) *api.ErrorStatusCode {
	id := newToken()[:8]
	slog.Error("handler failed", "err", err, "error_id", id)

	return &api.ErrorStatusCode{
		StatusCode: http.StatusInternalServerError,
		Response:   api.Error{Message: "internal error (" + id + ")"},
	}
}

// trainerTokenHeader is the header the spec's TrainerToken parameter
// names.
const trainerTokenHeader = "X-Trainer-Token"

// handleRequestError answers the errors the generated server does not
// turn into a typed response: mostly requests it refused before any
// handler ran, but also an unimplemented operation or a response that
// failed to encode. A missing trainer token gets the spec's 401, the
// answer an unknown token gets from the handlers, so a client has one
// signal to register on. Everything else keeps ogen's own answer:
// clients match on those 400 bodies, so rendering them as the spec's
// Error is a decision for every service at once, not a tidy-up here.
func handleRequestError(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
	var param *ogenerrors.DecodeParamError
	missingToken := errors.As(err, &param) &&
		param.In.Header() && param.Name == trainerTokenHeader &&
		len(r.Header.Values(trainerTokenHeader)) == 0
	if !missingToken {
		ogenerrors.DefaultErrorHandler(ctx, w, r, err)
		return
	}

	e := new(jx.Encoder)
	(&api.Error{Message: "missing trainer token; register first"}).Encode(e)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	// The status is already sent, so a failed write has no one left to
	// tell; the 401 counts in the request metrics either way.
	_, _ = w.Write(e.Bytes())
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

// countStatus records the real status code. It lives below ogen
// because ogen hands middleware a typed response with nil error even
// for a 401/404/409, which is not distinguishable from a 200 above
// the ResponseWriter.
func countStatus(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			// Probes would swamp the counters.
			return
		}
		requests.WithLabelValues(routeOf(r), r.Method, strconv.Itoa(sw.code)).Inc()
	})
}

// routeOf replaces ids with {id} to bound metric cardinality.
func routeOf(r *http.Request) string {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	for i, p := range parts {
		switch p {
		case "api", "battles", "trainers", "pokemon", "moves", "types",
			"waiting", "join", "turn", "healthz", "readyz", "":
		default:
			parts[i] = "{id}"
		}
	}
	return "/" + strings.Join(parts, "/")
}

// maxCallerLen bounds a caller-chosen header before it reaches a log.
const maxCallerLen = 64

// callerField returns a value from the caller's self-identifying
// headers that is always safe to log: control characters removed and
// the length bounded, since the caller chooses it. "unknown" rather
// than "" so a caller that sent no name reads differently from a
// server that never looked.
//
// Logged, never a metric label: an unbounded label value multiplies
// time series, which is what routeOf above exists to prevent.
func callerField(r *http.Request, header string) string {
	v := strings.Map(func(c rune) rune {
		// IsControl, not c < ' ': it also covers the C1 block, where
		// U+009B is the escape-sequence introducer. Those are
		// invisible but still spend the budget below.
		if unicode.IsControl(c) {
			return -1
		}
		return c
	}, r.Header.Get(header))
	// Counted in runes, not bytes: cutting a multi-byte character in
	// half puts invalid UTF-8 in the log.
	if rs := []rune(v); len(rs) > maxCallerLen {
		v = string(rs[:maxCallerLen])
	}
	if v == "" {
		return "unknown"
	}
	return v
}

func observe(req middleware.Request, next middleware.Next) (middleware.Response, error) {
	if req.OperationID == "getHealthz" {
		return next(req)
	}

	start := time.Now()
	resp, err := next(req)

	elapsed := time.Since(start)
	latency.WithLabelValues(req.OperationID, req.Raw.Method).Observe(elapsed.Seconds())

	slog.Info("request",
		"method", req.Raw.Method,
		"operation", req.OperationID,
		"client_name", callerField(req.Raw, api.ClientNameHeader),
		"client_version", callerField(req.Raw, api.ClientVersionHeader),
		"duration_ms", float64(elapsed.Nanoseconds())/1e6)
	return resp, err
}

func handler() (http.Handler, error) {
	rngSeed := time.Now().UnixNano()

	var (
		dex   *pokedex
		store store
		// readyFn backs the readiness probe; nil without a database.
		readyFn func(context.Context) error
		err     error
	)
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		var pool *pgxpool.Pool
		// Connect, migrate and load. NOT seed - that is `pokedex seed`.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		pool, err = pgxpool.New(ctx, dsn)
		if err != nil {
			return nil, fmt.Errorf("connecting to the database: %w", err)
		}
		if err = migrate(ctx, pool); err != nil {
			return nil, fmt.Errorf("migrating: %w", err)
		}
		if dex, err = loadPokedexFromDB(ctx, pool); err != nil {
			return nil, fmt.Errorf("loading the pokedex: %w", err)
		}
		store = newPGStore(pool)
		readyFn = pool.Ping
		slog.Info("state is in postgres")
	} else {
		if dex, err = loadPokedex(); err != nil {
			return nil, err
		}
		store = newMemStore()
		slog.Info("state is in memory; set DATABASE_URL to use postgres")
	}

	svc := service{
		dex:     dex,
		battles: store,
		rng:     rngFor(rngSeed),
		ready:   readyFn,
	}

	srv, err := api.NewServer(svc,
		api.WithMiddleware(observe),
		api.WithErrorHandler(handleRequestError))
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.Handle("/", countStatus(srv))
	return mux, nil
}
