package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/rendau/spine/internal/domain/apikey/model"
	"github.com/rendau/spine/internal/errs"
)

const (
	KeyPrefix = "spk_"

	keyRandomBytes = 32
	keyPrefixLen   = 12
)

type Service struct {
	repoDb RepoDbI
}

func New(repoDb RepoDbI) *Service {
	return &Service{repoDb: repoDb}
}

func GenerateKey() (key, hash, prefix string, err error) {
	raw := make([]byte, keyRandomBytes)
	if _, err = rand.Read(raw); err != nil {
		return "", "", "", fmt.Errorf("rand.Read: %w", err)
	}

	key = KeyPrefix + hex.EncodeToString(raw)

	return key, HashKey(key), key[:keyPrefixLen], nil
}

func HashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (s *Service) List(ctx context.Context, pars *model.ListReq) ([]*model.Main, int64, error) {
	items, tCount, err := s.repoDb.List(ctx, pars)
	if err != nil {
		return nil, 0, fmt.Errorf("repoDb.List: %w", err)
	}
	return items, tCount, nil
}

func (s *Service) Get(ctx context.Context, id string, errNE bool) (*model.Main, bool, error) {
	result, found, err := s.repoDb.Get(ctx, id)
	if err != nil {
		return nil, false, fmt.Errorf("repoDb.Get: %w", err)
	}
	if !found {
		if errNE {
			return nil, false, errs.ObjectNotFound
		}
		return nil, false, nil
	}
	return result, true, nil
}

func (s *Service) GetByKey(ctx context.Context, key string) (*model.Main, bool, error) {
	if !strings.HasPrefix(key, KeyPrefix) {
		return nil, false, nil
	}

	items, _, err := s.repoDb.List(ctx, &model.ListReq{KeyHash: new(HashKey(key))})
	if err != nil {
		return nil, false, fmt.Errorf("repoDb.List: %w", err)
	}
	if len(items) == 0 {
		return nil, false, nil
	}
	return items[0], true, nil
}

func (s *Service) Create(ctx context.Context, obj *model.Main) (string, error) {
	newId, err := s.repoDb.Create(ctx, obj)
	if err != nil {
		return "", fmt.Errorf("repoDb.Create: %w", err)
	}
	return newId, nil
}

func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repoDb.Delete(ctx, id); err != nil {
		return fmt.Errorf("repoDb.Delete: %w", err)
	}
	return nil
}

func (s *Service) TouchLastUsed(ctx context.Context, id string) error {
	if err := s.repoDb.TouchLastUsed(ctx, id); err != nil {
		return fmt.Errorf("repoDb.TouchLastUsed: %w", err)
	}
	return nil
}
