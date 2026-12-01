package gym

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/smarniw/metamorphosis/internal/db"
	"github.com/smarniw/metamorphosis/internal/domain"
)

// maxOpenChainRequests is how many requests one person may have waiting, so the moderators' list cannot be flooded.
const maxOpenChainRequests = 5

// ChainRequest is a chain somebody asked to have added.
type ChainRequest struct {
	ID          uuid.UUID
	Name        string
	CreatedAt   time.Time
	Username    string
	DisplayName string
}

// RequestChain asks for a chain to be added. A chain that is on the list already is a conflict; the same chain
// asked for twice is one request.
func (s *Service) RequestChain(ctx context.Context, user uuid.UUID, name string) (ChainRequest, error) {
	n, err := cleanChainName(name)
	if err != nil {
		return ChainRequest{}, err
	}
	var out ChainRequest
	err = s.tx(ctx, func(st Store) error {
		if _, err := st.FindChain(ctx, n); err == nil {
			return domain.Conflict("chain_exists", "that chain is already in the list")
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		open, err := st.CountUserChainRequests(ctx, user)
		if err != nil {
			return err
		}
		if open >= maxOpenChainRequests {
			return domain.Conflict("too_many_requests", "you have several requests waiting already: a moderator will get to them")
		}
		row, err := st.InsertChainRequest(ctx, db.InsertChainRequestParams{UserID: user, Name: n})
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Conflict("chain_requested", "someone has asked for that chain already")
		}
		if err != nil {
			return err
		}
		out = ChainRequest{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt}
		return nil
	})
	return out, err
}

// ChainRequests lists what is waiting, oldest first. Moderators and admins only.
func (s *Service) ChainRequests(ctx context.Context, user uuid.UUID) ([]ChainRequest, error) {
	if err := requireStaff(ctx, s.store, user, "see chain requests"); err != nil {
		return nil, err
	}
	rows, err := s.store.ListChainRequests(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ChainRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, ChainRequest{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt, Username: r.Username, DisplayName: r.DisplayName})
	}
	return out, nil
}

// ApproveChainRequest adds the requested chain to the list and settles the request. A chain that was added another
// way meanwhile is not an error: the request is settled and the existing chain is returned.
func (s *Service) ApproveChainRequest(ctx context.Context, user, id uuid.UUID) (Chain, error) {
	var out Chain
	err := s.tx(ctx, func(st Store) error {
		if err := requireStaff(ctx, st, user, "approve chain requests"); err != nil {
			return err
		}
		req, err := st.LockChainRequest(ctx, id)
		if err != nil {
			return notFound(err)
		}
		row, err := st.InsertChain(ctx, db.InsertChainParams{Name: req.Name, CreatedBy: uuid.NullUUID{UUID: user, Valid: true}})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			found, ferr := st.FindChain(ctx, req.Name)
			if ferr != nil {
				return ferr
			}
			out = Chain{ID: found.ID, Name: found.Name}
		case err != nil:
			return err
		default:
			out = Chain{ID: row.ID, Name: row.Name}
		}
		return st.DeleteChainRequest(ctx, id)
	})
	return out, err
}

// DeclineChainRequest removes a request without adding the chain. Moderators and admins only.
func (s *Service) DeclineChainRequest(ctx context.Context, user, id uuid.UUID) error {
	return s.tx(ctx, func(st Store) error {
		if err := requireStaff(ctx, st, user, "decline chain requests"); err != nil {
			return err
		}
		if _, err := st.LockChainRequest(ctx, id); err != nil {
			return notFound(err)
		}
		return st.DeleteChainRequest(ctx, id)
	})
}
