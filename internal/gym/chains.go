package gym

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/smarniw/metamorphosis/internal/db"
	"github.com/smarniw/metamorphosis/internal/domain"
)

// Chains are a list that moderators and admins keep. A gym's chain has to be one of them, so the same chain is not
// typed three ways, and renaming one renames it on every gym.

// maxChains is how many chain suggestions the gym forms are offered.
const maxChains = 500

// Chain is one entry of the list, with how many gyms use it.
type Chain struct {
	ID   uuid.UUID
	Name string
	Gyms int32
}

// Chains lists the chain names, most used first: what the gym forms offer.
func (s *Service) Chains(ctx context.Context) ([]string, error) {
	out, err := s.store.ListGymChains(ctx, maxChains)
	if out == nil {
		out = []string{}
	}
	return out, err
}

// ChainList is the whole list, A to Z, with usage, for the screen where it is kept.
func (s *Service) ChainList(ctx context.Context) ([]Chain, error) {
	rows, err := s.store.ListChainsWithCounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Chain, 0, len(rows))
	for _, r := range rows {
		out = append(out, Chain{ID: r.ID, Name: r.Name, Gyms: r.Gyms})
	}
	return out, nil
}

func requireStaff(ctx context.Context, st Store, user uuid.UUID, what string) error {
	who, err := role(ctx, st, user)
	if err != nil {
		return err
	}
	if !Staff(who) {
		return domain.Forbidden("forbidden", "only moderators can "+what)
	}
	return nil
}

func cleanChainName(name string) (string, error) {
	n := strings.Join(strings.Fields(name), " ")
	switch {
	case n == "":
		return "", domain.Invalid("name must not be empty")
	case len(n) > maxFieldLen:
		return "", domain.Invalid("name is too long")
	}
	return n, nil
}

func chainEntry(ctx context.Context, st Store, id uuid.UUID) (Chain, error) {
	rows, err := st.ListChainsWithCounts(ctx)
	if err != nil {
		return Chain{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return Chain{ID: r.ID, Name: r.Name, Gyms: r.Gyms}, nil
		}
	}
	return Chain{}, domain.NotFound()
}

// CreateChain adds a chain to the list. Moderators and admins only; a chain that exists already (in any
// capitalisation) is a conflict.
func (s *Service) CreateChain(ctx context.Context, user uuid.UUID, name string) (Chain, error) {
	var out Chain
	err := s.tx(ctx, func(st Store) error {
		if err := requireStaff(ctx, st, user, "add chains"); err != nil {
			return err
		}
		n, err := cleanChainName(name)
		if err != nil {
			return err
		}
		row, err := st.InsertChain(ctx, db.InsertChainParams{Name: n, CreatedBy: uuid.NullUUID{UUID: user, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Conflict("chain_exists", "that chain is already in the list")
		}
		if err != nil {
			return err
		}
		if err := st.DeleteChainRequestsNamed(ctx, row.Name); err != nil {
			return err
		}
		out = Chain{ID: row.ID, Name: row.Name}
		return nil
	})
	return out, err
}

// RenameChain renames a chain on the list and on every gym that has it. If the new name is another chain already
// on the list, the two are merged: this one's gyms move to the other and this one goes. Returns the chain that
// remains. Moderators and admins only.
func (s *Service) RenameChain(ctx context.Context, user, id uuid.UUID, name string) (Chain, error) {
	var out Chain
	err := s.tx(ctx, func(st Store) error {
		if err := requireStaff(ctx, st, user, "rename chains"); err != nil {
			return err
		}
		n, err := cleanChainName(name)
		if err != nil {
			return err
		}
		cur, err := st.LockChain(ctx, id)
		if err != nil {
			return notFound(err)
		}
		keep := cur.ID
		other, err := st.FindChain(ctx, n)
		switch {
		case err == nil && other.ID != cur.ID:
			from, to := cur.Name, other.Name
			if err := st.MoveChainGyms(ctx, db.MoveChainGymsParams{FromName: &from, ToName: &to}); err != nil {
				return err
			}
			if err := st.DeleteChain(ctx, cur.ID); err != nil {
				return err
			}
			keep = other.ID
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return err
		default:
			if n != cur.Name {
				if err := st.RenameChain(ctx, db.RenameChainParams{ID: cur.ID, Name: n}); err != nil {
					return err
				}
			}
		}
		out, err = chainEntry(ctx, st, keep)
		return err
	})
	return out, err
}

// DeleteChain removes a chain nobody uses. One that gyms still have is refused: rename or merge it instead.
func (s *Service) DeleteChain(ctx context.Context, user, id uuid.UUID) error {
	return s.tx(ctx, func(st Store) error {
		if err := requireStaff(ctx, st, user, "remove chains"); err != nil {
			return err
		}
		cur, err := st.LockChain(ctx, id)
		if err != nil {
			return notFound(err)
		}
		n, err := st.CountChainGyms(ctx, &cur.Name)
		if err != nil {
			return err
		}
		if n > 0 {
			return domain.Conflict("chain_in_use", "gyms still use this chain: rename it to another chain to merge them")
		}
		return st.DeleteChain(ctx, cur.ID)
	})
}

// resolveChain turns the chain a gym is being given into the listed spelling of it. Leaving the chain as it already
// is always passes (a gym may still carry something older). An unlisted chain is added when a moderator or admin
// sets it; anyone else is told to pick from the list.
func resolveChain(ctx context.Context, st Store, user uuid.UUID, who Role, current, want *string) (*string, error) {
	if want == nil {
		return nil, nil
	}
	if current != nil && *current == *want {
		return want, nil
	}
	n, err := cleanChainName(*want)
	if err != nil {
		return nil, domain.Invalid("chain must not be empty")
	}
	found, err := st.FindChain(ctx, n)
	if err == nil {
		return &found.Name, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if !Staff(who) {
		return nil, domain.Invalid("chain must be one from the list: ask a moderator to add %q", n)
	}
	row, err := st.InsertChain(ctx, db.InsertChainParams{Name: n, CreatedBy: uuid.NullUUID{UUID: user, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) { // added by someone else a moment ago
		if found, err = st.FindChain(ctx, n); err != nil {
			return nil, err
		}
		return &found.Name, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.Name, nil
}
