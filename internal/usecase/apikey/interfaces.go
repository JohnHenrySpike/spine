package apikey

import (
	"context"

	"github.com/rendau/spine/internal/domain/apikey/model"
	sessionModel "github.com/rendau/spine/internal/domain/session/model"
	usrModel "github.com/rendau/spine/internal/domain/usr/model"
)

type ServiceI interface {
	List(ctx context.Context, pars *model.ListReq) ([]*model.Main, int64, error)
	Get(ctx context.Context, id string, errNE bool) (*model.Main, bool, error)
	GetByKey(ctx context.Context, key string) (*model.Main, bool, error)
	Create(ctx context.Context, obj *model.Main) (string, error)
	Delete(ctx context.Context, id string) error
	TouchLastUsed(ctx context.Context, id string) error
}

type UsrServiceI interface {
	Get(ctx context.Context, id int64, errNE bool) (*usrModel.Main, bool, error)
}

type SessionServiceI interface {
	FromContext(ctx context.Context) *sessionModel.Session
}
