// Package battleclient manages trainer identity and battle requests for
// the CLI, TUI and mobile app. CheckTurn validates a move before submission.
//
// For error statuses listed in openapi.yml, the methods return the server's
// message and wrap ErrStaleIdentity on 401. Register also extracts the
// message from the default error response, including 400 for a blank name.
// Other default responses, transport errors and client validation errors
// pass through from the generated client.
package battleclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// Add new operations to the calls table in declared_errors_test.go so
// the test checks each declared error status.

const DefaultAPI = "https://pokemon.home.chrisscotmartin.com/api"

const PollInterval = time.Second

const LobbyPollInterval = 3 * time.Second

var ErrNoIdentity = errors.New("no trainer registered; run register first")

var ErrStaleIdentity = errors.New("this trainer is no longer registered; run register again")

type Identity struct {
	Name  string `json:"name"`
	Token string `json:"token"`
	API   string `json:"api"`
}

func identityPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "pokedex", "trainer.json"), nil
}

func LoadIdentity() (Identity, error) {
	path, err := identityPath()
	if err != nil {
		return Identity{}, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Identity{}, ErrNoIdentity
		}
		return Identity{}, err
	}
	var id Identity
	if err := json.Unmarshal(b, &id); err != nil {
		return Identity{}, ErrNoIdentity
	}
	if id.Token == "" {
		return Identity{}, ErrNoIdentity
	}
	return id, nil
}

func SaveIdentity(id Identity) error {
	path, err := identityPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func ClearIdentity() error {
	path, err := identityPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

type Client struct {
	API   *api.Client
	Token string
	Name  string
}

// Caller identifies the binary in Client-Name. A distinct type keeps it
// separate from the trainer's name.
type Caller string

// New builds a client for id and sends caller in Client-Name.
// An empty id.API selects DefaultAPI.
func New(id Identity, caller Caller) (*Client, error) {
	base := id.API
	if base == "" {
		base = DefaultAPI
	}
	// api.New sets a five-second timeout per attempt. The underlying
	// ogen constructor has no timeout by default.
	c, err := api.New(base, string(caller))
	if err != nil {
		return nil, fmt.Errorf("pokedex api at %s: %w", base, err)
	}
	return &Client{API: c, Token: id.Token, Name: id.Name}, nil
}

// Register claims the trainer's name and saves the identity in the user's
// configuration directory. The caller argument identifies the binary.
//
// If saving fails, the server has already registered the trainer. Report
// the error and keep the returned Identity.
func Register(ctx context.Context, apiURL, name string, caller Caller) (Identity, error) {
	if apiURL == "" {
		apiURL = DefaultAPI
	}
	c, err := api.New(apiURL, string(caller))
	if err != nil {
		return Identity{}, err
	}
	res, err := c.RegisterTrainer(ctx, &api.RegisterTrainer{Name: name})
	if err != nil {
		// The default response carries the server's message for both
		// a blank name (400) and an internal error (500).
		var answered *api.ErrorStatusCode
		if errors.As(err, &answered) {
			return Identity{}, errors.New(answered.Response.Message)
		}
		return Identity{}, err
	}
	switch v := res.(type) {
	case *api.Trainer:
		id := Identity{Name: v.Name, Token: v.Token, API: apiURL}
		return id, SaveIdentity(id)
	case *api.Error:
		return Identity{}, errors.New(v.Message)
	default:
		return Identity{}, fmt.Errorf("unexpected response %T", res)
	}
}

// Create opens a battle. The server fills empty team slots at random
// and rejects a second open invitation from the same trainer.
func (c *Client) Create(ctx context.Context, team []string) (*api.Battle, error) {
	if len(team) == 0 {
		team = nil
	}
	res, err := c.API.CreateBattle(ctx, &api.CreateBattle{Team: team},
		api.CreateBattleParams{XTrainerToken: c.Token})
	if err != nil {
		return nil, err
	}
	switch v := res.(type) {
	case *api.Battle:
		return v, nil
	case *api.CreateBattleBadRequest:
		return nil, errors.New(v.Message)
	case *api.CreateBattleConflict:
		return nil, errors.New(v.Message)
	case *api.CreateBattleUnauthorized:
		return nil, fmt.Errorf("%w (%s)", ErrStaleIdentity, v.Message)
	default:
		return nil, fmt.Errorf("unexpected response %T", res)
	}
}

// Join enters a waiting battle. The server fills empty team slots at random.
func (c *Client) Join(ctx context.Context, id string, team []string) (*api.Battle, error) {
	if len(team) == 0 {
		team = nil
	}
	res, err := c.API.JoinBattle(ctx, &api.JoinBattle{Team: team},
		api.JoinBattleParams{ID: id, XTrainerToken: c.Token})
	if err != nil {
		return nil, err
	}
	switch v := res.(type) {
	case *api.Battle:
		return v, nil
	case *api.JoinBattleBadRequest:
		return nil, errors.New(v.Message)
	case *api.JoinBattleConflict:
		return nil, errors.New(v.Message)
	case *api.JoinBattleNotFound:
		return nil, errors.New(v.Message)
	case *api.JoinBattleUnauthorized:
		return nil, fmt.Errorf("%w (%s)", ErrStaleIdentity, v.Message)
	default:
		return nil, fmt.Errorf("unexpected response %T", res)
	}
}

func (c *Client) Attack(ctx context.Context, id string, attacker, move, target int) (*api.Battle, error) {
	res, err := c.API.TakeTurn(ctx, &api.TakeTurn{Attacker: attacker, Move: move, Target: target},
		api.TakeTurnParams{ID: id, XTrainerToken: c.Token})
	if err != nil {
		return nil, err
	}
	switch v := res.(type) {
	case *api.Battle:
		return v, nil
	case *api.TakeTurnConflict:
		return nil, errors.New(v.Message)
	case *api.TakeTurnNotFound:
		return nil, errors.New(v.Message)
	case *api.TakeTurnUnauthorized:
		return nil, fmt.Errorf("%w (%s)", ErrStaleIdentity, v.Message)
	default:
		return nil, fmt.Errorf("unexpected response %T", res)
	}
}

func (c *Client) Get(ctx context.Context, id string) (*api.Battle, error) {
	res, err := c.API.GetBattle(ctx, api.GetBattleParams{ID: id})
	if err != nil {
		return nil, err
	}
	switch v := res.(type) {
	case *api.Battle:
		return v, nil
	case *api.Error:
		return nil, errors.New(v.Message)
	default:
		return nil, fmt.Errorf("unexpected response %T", res)
	}
}

func (c *Client) Lobby(ctx context.Context) (*api.WaitingList, error) {
	return c.API.ListWaitingTrainers(ctx)
}

func (c *Client) Watch(ctx context.Context, id string, seen int) (*api.Battle, error) {
	ticker := time.NewTicker(PollInterval)
	defer ticker.Stop()
	for {
		b, err := c.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if b.Version > seen {
			return b, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (c *Client) MyTurn(b *api.Battle) bool {
	return b.Status == api.BattleStatusActive && b.Turn.Value == c.Name
}

func (c *Client) SideFor(b *api.Battle) (mine, theirs api.Side, ok bool) {
	mi, ti, ok := c.SideIndex(b)
	if !ok {
		return mine, theirs, false
	}
	return b.Sides[mi], b.Sides[ti], true
}

func (c *Client) SideIndex(b *api.Battle) (mine, theirs int, ok bool) {
	if len(b.Sides) < 2 {
		return 0, 0, false
	}
	switch c.Name {
	case b.Sides[0].Trainer:
		return 0, 1, true
	case b.Sides[1].Trainer:
		return 1, 0, true
	}
	return 0, 0, false
}

// MoveUsable checks usableMoves, falling back to DisabledMove for
// servers that omit the list.
func MoveUsable(p api.BattlePokemon, moveIdx int) bool {
	if u := p.UsableMoves; len(u) > 0 {
		return moveIdx >= 0 && moveIdx < len(u) && u[moveIdx]
	}
	i, ok := p.DisabledMove.Get()
	return !ok || i != moveIdx
}

// CanAct reads canAct and falls back to checking Fainted on older servers.
func CanAct(p api.BattlePokemon) bool {
	if v, ok := p.CanAct.Get(); ok {
		return v
	}
	return !p.Fainted
}

// CanBeTargeted reads canBeTargeted and checks Fainted if the field is absent.
func CanBeTargeted(p api.BattlePokemon) bool {
	if v, ok := p.CanBeTargeted.Get(); ok {
		return v
	}
	return !p.Fainted
}

var (
	ErrBattleOver  = errors.New("this battle is over")
	ErrNotActive   = errors.New("this battle has not started")
	ErrNotYourTurn = errors.New("not your turn")
	ErrNoSuchMon   = errors.New("no such pokemon")
	ErrNoSuchMove  = errors.New("no such move")
	ErrFainted     = errors.New("that pokemon has fainted")
	ErrTargetDown  = errors.New("that target has already fainted")
	ErrDisabled    = errors.New("that move is disabled this turn")
)

const TeamSize = 3

type Turn struct {
	Attacker int
	Move     int
	Target   int
}

// CheckTurn checks the proposed turn against the supplied battle state,
// including the server's canAct, canBeTargeted and usableMoves flags.
func (c *Client) CheckTurn(b *api.Battle, t Turn) error {
	switch b.Status {
	case api.BattleStatusFinished:
		return ErrBattleOver
	case api.BattleStatusActive:
	default:
		return ErrNotActive
	}
	mine, theirs, ok := c.SideFor(b)
	if !ok || !c.MyTurn(b) {
		return ErrNotYourTurn
	}

	if t.Attacker < 0 || t.Attacker >= len(mine.Team) {
		return fmt.Errorf("%w: you have no pokemon %d", ErrNoSuchMon, t.Attacker+1)
	}
	if t.Target < 0 || t.Target >= len(theirs.Team) {
		return fmt.Errorf("%w: they have no pokemon %d", ErrNoSuchMon, t.Target+1)
	}

	// Match takeTurn's check order so both report the same first error.
	attacker := mine.Team[t.Attacker]
	if !CanAct(attacker) {
		return fmt.Errorf("%w: %s", ErrFainted, attacker.Name)
	}
	if t.Move < 0 || t.Move >= len(attacker.Moves) {
		return fmt.Errorf("%w: %s has no move %d", ErrNoSuchMove, attacker.Name, t.Move+1)
	}

	if target := theirs.Team[t.Target]; !CanBeTargeted(target) {
		return fmt.Errorf("%w: %s", ErrTargetDown, target.Name)
	}
	if !MoveUsable(attacker, t.Move) {
		return fmt.Errorf("%w: %s", ErrDisabled, attacker.Moves[t.Move].Name)
	}
	return nil
}

func IdentityAdvice(err error) string {
	switch {
	case errors.Is(err, ErrNoIdentity):
		return "no trainer registered yet — register to start battling"
	case errors.Is(err, ErrStaleIdentity):
		return "the server does not recognise this trainer — register again"
	}
	return ""
}
