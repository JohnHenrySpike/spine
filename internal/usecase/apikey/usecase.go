package apikey

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/rendau/spine/internal/domain/apikey/model"
	apikeyService "github.com/rendau/spine/internal/domain/apikey/service"
	commonModel "github.com/rendau/spine/internal/domain/common/model"
	sessionModel "github.com/rendau/spine/internal/domain/session/model"
	"github.com/rendau/spine/internal/errs"
)

const touchInterval = time.Minute

type Usecase struct {
	svc        ServiceI
	usrSvc     UsrServiceI
	sessionSvc SessionServiceI

	touchMu   sync.Mutex
	lastTouch map[string]time.Time
}

func New(svc ServiceI, usrSvc UsrServiceI, sessionSvc SessionServiceI) *Usecase {
	return &Usecase{
		svc:        svc,
		usrSvc:     usrSvc,
		sessionSvc: sessionSvc,
		lastTouch:  map[string]time.Time{},
	}
}

func (u *Usecase) List(ctx context.Context) ([]*model.Main, error) {
	session, err := u.requireHumanAdmin(ctx)
	if err != nil {
		return nil, err
	}

	items, _, err := u.svc.List(ctx, &model.ListReq{
		ListParams: commonModel.ListParams{Sort: []string{"created_at"}},
		UsrId:      &session.Id,
	})
	if err != nil {
		return nil, fmt.Errorf("svc.List: %w", err)
	}

	return items, nil
}

func (u *Usecase) Create(ctx context.Context, name string) (string, string, error) {
	session, err := u.requireHumanAdmin(ctx)
	if err != nil {
		return "", "", err
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", errs.NameRequired
	}

	key, hash, prefix, err := apikeyService.GenerateKey()
	if err != nil {
		return "", "", fmt.Errorf("GenerateKey: %w", err)
	}

	newId, err := u.svc.Create(ctx, &model.Main{
		UsrId:     session.Id,
		Name:      name,
		KeyHash:   hash,
		KeyPrefix: prefix,
	})
	if err != nil {
		return "", "", fmt.Errorf("svc.Create: %w", err)
	}

	return newId, key, nil
}

func (u *Usecase) Delete(ctx context.Context, id string) error {
	session, err := u.requireHumanAdmin(ctx)
	if err != nil {
		return err
	}
	if id == "" {
		return errs.IdRequired
	}

	item, _, err := u.svc.Get(ctx, id, true)
	if err != nil {
		return fmt.Errorf("svc.Get: %w", err)
	}
	if item.UsrId != session.Id {
		return errs.NoPermission
	}

	if err = u.svc.Delete(ctx, id); err != nil {
		return fmt.Errorf("svc.Delete: %w", err)
	}

	return nil
}

func (u *Usecase) Authenticate(ctx context.Context, key string) (*sessionModel.Session, error) {
	item, found, err := u.svc.GetByKey(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("svc.GetByKey: %w", err)
	}
	if !found {
		return nil, errs.NotAuthorized
	}

	usr, found, err := u.usrSvc.Get(ctx, item.UsrId, false)
	if err != nil {
		return nil, fmt.Errorf("usrSvc.Get: %w", err)
	}
	if !found || !usr.Active || !usr.IsAdmin {
		return nil, errs.NotAuthorized
	}

	u.touchLastUsed(ctx, item.Id)

	return &sessionModel.Session{
		Id:         usr.Id,
		IsAdmin:    usr.IsAdmin,
		ApiKeyId:   item.Id,
		ApiKeyName: item.Name,
	}, nil
}

func (u *Usecase) requireHumanAdmin(ctx context.Context) (*sessionModel.Session, error) {
	session := u.sessionSvc.FromContext(ctx)
	if !session.IsAuthed() {
		return nil, errs.NotAuthorized
	}
	if !session.IsHuman() || !session.Admin() {
		return nil, errs.NoPermission
	}
	return session, nil
}

func (u *Usecase) touchLastUsed(ctx context.Context, id string) {
	u.touchMu.Lock()
	if last, ok := u.lastTouch[id]; ok && time.Since(last) < touchInterval {
		u.touchMu.Unlock()
		return
	}
	u.lastTouch[id] = time.Now()
	u.touchMu.Unlock()

	if err := u.svc.TouchLastUsed(ctx, id); err != nil {
		slog.Warn("apikey: touch last_used_at", "error", err, "id", id)
	}
}
