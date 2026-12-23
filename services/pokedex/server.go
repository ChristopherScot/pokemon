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
	// The status counter wraps the HTTP handler and sees the route.
	// Inside ogen, the latency histogram can use the operation ID.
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

// GetReadyz pings Postgres when configured. The in-memory store needs no
// external readiness check.
func (s service) GetReadyz(ctx context.Context) (api.GetReadyzRes, error) {
	if s.ready == nil {
		return &api.Health{Status: api.HealthStatusOk}, nil
	}
	// Leave time to send a 503 before the probe's three-second timeout.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.ready(ctx); err != nil {
		slog.Warn("readiness check failed", "err", err)
		return &api.Error{Message: "database unreachable"}, nil
	}
	return &api.Health{Status: api.HealthStatusOk}, nil
}

// GetHealthz reports liveness without making restarts depend on Postgres.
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

// NewError returns a generic 500 for unhandled errors. Log the details
// with the same ID the client receives to keep SQLSTATE and schema
// names out of the response.
func (service) NewError(_ context.Context, err error) *api.ErrorStatusCode {
	id := newToken()[:8]
	slog.Error("handler failed", "err", err, "error_id", id)

	return &api.ErrorStatusCode{
		StatusCode: http.StatusInternalServerError,
		Response:   api.Error{Message: "internal error (" + id + ")"},
	}
}

// Keep trainerTokenHeader in sync with TrainerToken in openapi.yml.
const trainerTokenHeader = "X-Trainer-Token"

// handleRequestError gives a missing trainer token the same 401 as an
// unknown token. Clients can use either response to prompt registration.
// Delegate other errors to ogen because clients rely on its 400 bodies.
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
	// WriteHeader has already committed the 401 that countStatus records.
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

// countStatus records the status sent through the HTTP writer. Inside
// ogen, typed 401, 404 and 409 responses can all have a nil Go error.
func countStatus(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			// Exclude frequent probe requests from the status counters.
			return
		}
		requests.WithLabelValues(routeOf(r), r.Method, strconv.Itoa(sw.code)).Inc()
	})
}

// routeOf groups unknown path segments under {id} for request metrics.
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

// maxCallerLen limits logged header values in runes.
const maxCallerLen = 64

// callerField strips control characters, limits the header length and
// returns "unknown" for an empty value. Keep caller names out of metric labels
// because callers can create an unbounded number of distinct values.
func callerField(r *http.Request, header string) string {
	v := strings.Map(func(c rune) rune {
		// IsControl also covers C1 controls such as U+009B.
		if unicode.IsControl(c) {
			return -1
		}
		return c
	}, r.Header.Get(header))
	// Truncate at a rune boundary to preserve valid UTF-8.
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
		// Leave readyFn nil for the in-memory store.
		readyFn func(context.Context) error
		err     error
	)
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		var pool *pgxpool.Pool
		// Startup expects an existing catalogue. Run `pokedex seed` first.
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
