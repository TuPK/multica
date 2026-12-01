package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Redis-backed implementation of LocalDirectoryValidationStore. It follows the
// model list's Redis store: namespaced keys, a ZSET for the pending queue, and an
// atomic claim through claimPendingScript.
//
// Key layout:
//
//   mul:{runtime_pending}:local_directory_validation:req:<request_id>      → JSON record, TTL = retention
//   mul:{runtime_pending}:local_directory_validation:pending:<runtime_id>  → ZSET { member = request_id, score = created_at UnixNano }

const (
	localDirectoryValidationKeyPrefix     = "mul:" + runtimePendingRedisHashTag + ":local_directory_validation:req:"
	localDirectoryValidationPendingPrefix = "mul:" + runtimePendingRedisHashTag + ":local_directory_validation:pending:"
	localDirectoryValidationPopMaxRetries = 5
)

func localDirectoryValidationKey(id string) string {
	return localDirectoryValidationKeyPrefix + id
}

func localDirectoryValidationPendingKey(runtimeID string) string {
	return localDirectoryValidationPendingPrefix + runtimeID
}

// RedisLocalDirectoryValidationStore keeps folder checks in Redis so every API
// node sees the same state.
type RedisLocalDirectoryValidationStore struct {
	rdb redis.UniversalClient
}

func NewRedisLocalDirectoryValidationStore(rdb redis.UniversalClient) *RedisLocalDirectoryValidationStore {
	return &RedisLocalDirectoryValidationStore{rdb: rdb}
}

func (s *RedisLocalDirectoryValidationStore) Create(ctx context.Context, runtimeID, path string) (*LocalDirectoryValidationRequest, error) {
	now := time.Now()
	req := &LocalDirectoryValidationRequest{
		ID:        randomID(),
		RuntimeID: runtimeID,
		Path:      path,
		Status:    LocalDirectoryValidationPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal local directory validation: %w", err)
	}

	requestKey := localDirectoryValidationKey(req.ID)
	pendingKey := localDirectoryValidationPendingKey(runtimeID)
	pipe := s.rdb.Pipeline()
	pipe.Set(ctx, requestKey, data, localDirectoryValidationStoreRetention)
	pipe.ZAdd(ctx, pendingKey, redis.Z{Score: float64(now.UnixNano()), Member: req.ID})
	pipe.Expire(ctx, pendingKey, localDirectoryValidationStoreRetention*2)
	if _, err := pipe.Exec(ctx); err != nil {
		_ = s.rdb.Del(ctx, requestKey).Err()
		_ = s.rdb.ZRem(ctx, pendingKey, req.ID).Err()
		return nil, fmt.Errorf("persist local directory validation: %w", err)
	}
	return req, nil
}

func (s *RedisLocalDirectoryValidationStore) Get(ctx context.Context, id string) (*LocalDirectoryValidationRequest, error) {
	return s.loadRequest(ctx, id)
}

// loadRequest reads one record. When the record has aged past its threshold it
// persists the timeout, so every node reads the same terminal state.
func (s *RedisLocalDirectoryValidationStore) loadRequest(ctx context.Context, id string) (*LocalDirectoryValidationRequest, error) {
	raw, err := s.rdb.Get(ctx, localDirectoryValidationKey(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get local directory validation: %w", err)
	}
	var req LocalDirectoryValidationRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("decode local directory validation: %w", err)
	}
	if applyLocalDirectoryValidationTimeout(&req, time.Now()) {
		if err := s.persistRequest(ctx, &req); err != nil {
			return nil, err
		}
		s.rdb.ZRem(ctx, localDirectoryValidationPendingKey(req.RuntimeID), req.ID)
	}
	return &req, nil
}

func (s *RedisLocalDirectoryValidationStore) persistRequest(ctx context.Context, req *LocalDirectoryValidationRequest) error {
	data, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal local directory validation: %w", err)
	}
	if err := s.rdb.Set(ctx, localDirectoryValidationKey(req.ID), data, localDirectoryValidationStoreRetention).Err(); err != nil {
		return fmt.Errorf("persist local directory validation: %w", err)
	}
	return nil
}

// HasPending is a ZCARD probe for the heartbeat hot path.
func (s *RedisLocalDirectoryValidationStore) HasPending(ctx context.Context, runtimeID string) (bool, error) {
	cnt, err := s.rdb.ZCard(ctx, localDirectoryValidationPendingKey(runtimeID)).Result()
	if err != nil {
		return false, fmt.Errorf("zcard local directory validation pending: %w", err)
	}
	return cnt > 0, nil
}

func (s *RedisLocalDirectoryValidationStore) PopPending(ctx context.Context, runtimeID string) (*LocalDirectoryValidationRequest, error) {
	pendingKey := localDirectoryValidationPendingKey(runtimeID)

	for attempt := 0; attempt < localDirectoryValidationPopMaxRetries; attempt++ {
		ids, err := s.rdb.ZRange(ctx, pendingKey, 0, 0).Result()
		if err != nil {
			return nil, fmt.Errorf("zrange local directory validation pending: %w", err)
		}
		if len(ids) == 0 {
			return nil, nil
		}
		id := ids[0]

		req, err := s.loadRequest(ctx, id)
		if err != nil {
			return nil, err
		}
		if req == nil {
			s.rdb.ZRem(ctx, pendingKey, id)
			continue
		}
		if req.Status != LocalDirectoryValidationPending {
			s.rdb.ZRem(ctx, pendingKey, id)
			continue
		}

		now := time.Now()
		req.Status = LocalDirectoryValidationRunning
		req.RunStartedAt = &now
		req.UpdatedAt = now
		data, err := json.Marshal(req)
		if err != nil {
			return nil, fmt.Errorf("marshal local directory validation: %w", err)
		}

		result, err := claimPendingScript.Run(
			ctx, s.rdb,
			[]string{pendingKey, localDirectoryValidationKey(id)},
			id, data, int(localDirectoryValidationStoreRetention.Seconds()),
		).Int64()
		if err != nil {
			return nil, fmt.Errorf("claim local directory validation: %w", err)
		}
		if result == 0 {
			// Another node claimed it first. Try the next pending request.
			continue
		}
		return req, nil
	}
	return nil, nil
}

func (s *RedisLocalDirectoryValidationStore) Complete(ctx context.Context, id string, ok bool, reason string) error {
	req, err := s.loadRequest(ctx, id)
	if err != nil {
		return err
	}
	if req == nil {
		return nil
	}
	req.Status = LocalDirectoryValidationCompleted
	req.OK = ok
	req.Reason = reason
	req.UpdatedAt = time.Now()
	return s.persistRequest(ctx, req)
}

func (s *RedisLocalDirectoryValidationStore) Fail(ctx context.Context, id string, errMsg string) error {
	req, err := s.loadRequest(ctx, id)
	if err != nil {
		return err
	}
	if req == nil {
		return nil
	}
	req.Status = LocalDirectoryValidationFailed
	req.Error = errMsg
	req.UpdatedAt = time.Now()
	return s.persistRequest(ctx, req)
}
