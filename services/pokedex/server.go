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

// Keep trainerTokenHeader in sync with TrainerToken in openapi.yml.
const trainerTokenHeader = "X-Trainer-Token"

// NewError chooses the response for an error that has none. A request that
// ogen rejects is the caller's mistake, so the caller gets the
// reason. Any other error is a generic 500 that links to its log entry by ID.
// Keep SQLSTATE and schema names out of that response.
func (service) NewError(_ context.Context, err error) *api.ErrorStatusCode {
	// The token is a plain string, so decoding fails only when the header is
	// missing. Handlers also return 401 for an unknown token.
	var param *ogenerrors.DecodeParamError
	if errors.As(err, &param) && param.In.Header() && param.Name == trainerTokenHeader {
		return &api.ErrorStatusCode{
			StatusCode: http.StatusUnauthorized,
			Response:   api.Error{Message: "missing trainer token; register first"},
		}
	}

	// ErrorCode alone also gives 415 when a generated client that a handler
	// calls gets an unexpected Content-Type.
	var rejected ogenerrors.Error
	if errors.As(err, &rejected) {
		return &api.ErrorStatusCode{
			StatusCode: ogenerrors.ErrorCode(err),
			Response:   api.Error{Message: err.Error()},
		}
	}

	id := newToken()[:8]
	slog.Error("request failed", "err", err, "error_id", id)

	return &api.ErrorStatusCode{
		StatusCode: http.StatusInternalServerError,
		Response:   api.Error{Message: "internal error (" + id + ")"},
	}
}

// writeError answers when ogen cannot encode or write a response, or when a
// handler returns ErrNotImplemented. ogen's default handler sends a body that
// does not match the spec's Error.
func (s service) writeError(ctx context.Context, w http.ResponseWriter, _ *http.Request, err error) {
	// A closed connection cancels ctx and fails the write after the status is
	// sent, so there is nothing more to say.
	if ctx.Err() != nil {
		return
	}

	res := s.NewError(ctx, err)
	e := new(jx.Encoder)
	res.Response.Encode(e)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(res.StatusCode)
	// The status is already sent, so a failed write cannot change the answer.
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

// Count responses at the HTTP writer. A typed 401, 404 or 409 can have a nil
// Go error inside ogen.
func countStatus(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			return
		}
		requests.WithLabelValues(routeOf(r), r.Method, strconv.Itoa(sw.code)).Inc()
	})
}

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

const maxCallerLen = 64

// Keep caller names out of metric labels. A client can send a different
// name on every request.
func callerField(r *http.Request, header string) string {
	v := strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return -1
		}
		return c
	}, r.Header.Get(header))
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
		dex     *pokedex
		store   store
		readyFn func(context.Context) error
		err     error
	)
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		var pool *pgxpool.Pool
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
		api.WithErrorHandler(svc.writeError))
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	mux.Handle("/", countStatus(srv))
	return mux, nil
}
