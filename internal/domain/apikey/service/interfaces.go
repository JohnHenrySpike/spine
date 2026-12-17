package service

import (
	"context"

	"github.com/rendau/spine/internal/domain/apikey/model"
)

type RepoDbI interface {
	List(ctx context.Context, pars *model.ListReq) ([]*model.Main, int64, error)
	Get(ctx context.Context, id string) (*model.Main, bool, error)
	Create(ctx context.Context, obj *model.Main) (string, error)
	Delete(ctx context.Context, id string) error
	TouchLastUsed(ctx context.Context, id string) error
}
