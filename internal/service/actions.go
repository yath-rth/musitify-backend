package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"

	"musitify/internal/model"
	"musitify/internal/store"
)

// validatePush checks the batch limits before anything is stored.
func validatePush(req model.PushActionsRequest) error {
	if len(req.Actions) > MaxActionsPerPush {
		return invalidf("too many actions (max %d)", MaxActionsPerPush)
	}
	for i, d := range req.Actions {
		if d.ActionUUID == "" {
			return invalidf("actions[%d]: actionUuid is required", i)
		}
		if msg := checkText(d.ActionUUID, MaxActionUUIDLen); msg != "" {
			return invalidf("actions[%d]: actionUuid %s", i, msg)
		}
		for _, f := range []struct {
			name string
			v    *string
			max  int
		}{
			{"songUuid", d.SongUUID, MaxIDLen},
			{"playlistUuid", d.PlaylistUUID, MaxIDLen},
			{"payload", d.Payload, MaxPayloadBytes},
		} {
			if f.v == nil {
				continue
			}
			if msg := checkText(*f.v, f.max); msg != "" {
				return invalidf("actions[%d]: %s %s", i, f.name, msg)
			}
		}
		switch {
		case d.Type == "":
			return invalidf("actions[%d]: type is required", i)
		case !d.Type.Valid():
			return invalidf("actions[%d]: unknown type", i)
		case d.CreatedAt <= 0:
			return invalidf("actions[%d]: createdAt must be positive", i)
		}
	}
	return nil
}

// PushActions implements Service.
func (s *svc) PushActions(ctx context.Context, userID string, req model.PushActionsRequest) error {
	if err := validatePush(req); err != nil {
		return err
	}
	if len(req.Actions) == 0 {
		return nil
	}
	in := make([]model.UserAction, len(req.Actions))
	for i, d := range req.Actions {
		in[i] = model.UserAction{
			UserID:       userID,
			DeviceID:     req.DeviceID,
			UUID:         d.ActionUUID,
			Type:         d.Type,
			SongUUID:     d.SongUUID,
			PlaylistUUID: d.PlaylistUUID,
			Payload:      d.Payload,
			CreatedAt:    d.CreatedAt,
		}
	}

	return s.repo.WithTx(ctx, func(r store.Repository) error {
		// Serializes pushes per user: ids are assigned and committed in
		// order (GET /actions cursor never skips) and the engine's
		// read-then-write steps don't race.
		if err := r.LockUser(ctx, userID); err != nil {
			return err
		}
		stored, err := r.InsertActions(ctx, in)
		if err != nil {
			return err
		}
		sort.SliceStable(stored, func(i, j int) bool {
			if stored[i].CreatedAt != stored[j].CreatedAt {
				return stored[i].CreatedAt < stored[j].CreatedAt
			}
			return stored[i].ID < stored[j].ID
		})
		for _, a := range stored {
			err := r.Savepoint(ctx, func(sp store.Repository) error {
				return applyAction(ctx, sp, userID, a)
			})
			switch {
			case err == nil:
			case errors.Is(err, errSkip):
				// Client/semantic problem: stays stored, never applied.
				log.Printf("apply action %s (%s): %v", a.UUID, a.Type, err)
			default:
				// Infrastructure error: roll back the whole push (nothing
				// stored) so the client's retry applies it later.
				return fmt.Errorf("apply action %s (%s): %w", a.UUID, a.Type, err)
			}
		}
		return nil
	})
}

// FetchActions implements Service.
func (s *svc) FetchActions(ctx context.Context, userID string, afterID int64, limit int) (model.ActionsResponse, error) {
	res := model.ActionsResponse{Actions: []model.UserActionDTO{}}
	var (
		actions []model.UserAction
		err     error
	)
	if limit > 0 {
		actions, err = s.repo.ListActionsPage(ctx, userID, afterID, limit+1)
	} else {
		actions, err = s.repo.ListActionsAfter(ctx, userID, afterID)
	}
	if err != nil {
		return res, err
	}
	if limit > 0 {
		more := len(actions) > limit
		if more {
			actions = actions[:limit]
		}
		res.HasMore = &more
	}
	for _, a := range actions {
		res.Actions = append(res.Actions, model.UserActionDTO{
			LocalID:      a.ID,
			ActionUUID:   a.UUID,
			Type:         a.Type,
			SongUUID:     a.SongUUID,
			PlaylistUUID: a.PlaylistUUID,
			Payload:      a.Payload,
			CreatedAt:    a.CreatedAt,
		})
	}
	return res, nil
}
