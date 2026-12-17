package oauth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	commonModel "github.com/rendau/spine/internal/domain/common/model"
	"github.com/rendau/spine/internal/domain/oauth/model"
	sessionModel "github.com/rendau/spine/internal/domain/session/model"
	"github.com/rendau/spine/internal/errs"
)

const (
	Scope = "mcp"

	codeTTL         = 2 * time.Minute
	pendingGrantTTL = time.Hour
	touchInterval   = time.Minute
)

type Config struct {
	Enabled      bool
	Issuer       string
	AdminURL     string
	RedirectUris []string
	AccessTTL    time.Duration
	RefreshTTL   time.Duration
}

type Usecase struct {
	conf        Config
	svc         ServiceI
	clientCodec ClientCodecI
	usrSvc      UsrServiceI
	sessionSvc  SessionServiceI
	txm         TransactionManagerI

	touchMu   sync.Mutex
	lastTouch map[string]time.Time
}

func New(
	conf Config,
	svc ServiceI,
	clientCodec ClientCodecI,
	usrSvc UsrServiceI,
	sessionSvc SessionServiceI,
	txm TransactionManagerI,
) *Usecase {
	return &Usecase{
		conf:        conf,
		svc:         svc,
		clientCodec: clientCodec,
		usrSvc:      usrSvc,
		sessionSvc:  sessionSvc,
		txm:         txm,
		lastTouch:   map[string]time.Time{},
	}
}

func (u *Usecase) Config() Config {
	return u.conf
}

func (u *Usecase) ListGrants(ctx context.Context) ([]*model.Grant, error) {
	session, err := u.requireHumanAdmin(ctx)
	if err != nil {
		return nil, err
	}

	items, _, err := u.svc.ListGrants(ctx, &model.GrantListReq{
		ListParams: commonModel.ListParams{Sort: []string{"created_at"}},
		UsrId:      &session.Id,
		Connected:  new(true),
	})
	if err != nil {
		return nil, fmt.Errorf("svc.ListGrants: %w", err)
	}

	return items, nil
}

func (u *Usecase) DeleteGrant(ctx context.Context, id string) error {
	session, err := u.requireHumanAdmin(ctx)
	if err != nil {
		return err
	}
	if id == "" {
		return errs.IdRequired
	}

	item, _, err := u.svc.GetGrant(ctx, id, true)
	if err != nil {
		return fmt.Errorf("svc.GetGrant: %w", err)
	}
	if item.UsrId != session.Id {
		return errs.NoPermission
	}

	if err = u.svc.DeleteGrant(ctx, id); err != nil {
		return fmt.Errorf("svc.DeleteGrant: %w", err)
	}

	return nil
}

func (u *Usecase) SessionFromToken(ctx context.Context, token string) (*sessionModel.Session, error) {
	if !u.conf.Enabled {
		return nil, errs.NotAuthorized
	}

	item, found, err := u.svc.FindToken(ctx, token, model.TokenKindAccess)
	if err != nil {
		return nil, fmt.Errorf("svc.FindToken: %w", err)
	}
	if !found {
		u.logRejectedToken(ctx, token)
		return nil, errs.NotAuthorized
	}

	grant, found, err := u.svc.GetGrant(ctx, item.GrantId, false)
	if err != nil {
		return nil, fmt.Errorf("svc.GetGrant: %w", err)
	}
	if !found {
		slog.Warn("oauth: access token rejected", "reason", "connection removed", "grant_id", item.GrantId)
		return nil, errs.NotAuthorized
	}

	session, err := u.grantSession(ctx, grant)
	if err != nil {
		if errors.Is(err, errs.NotAuthorized) {
			slog.Warn("oauth: access token rejected", "reason", "user is not an active administrator",
				"grant_id", grant.Id, "usr_id", grant.UsrId)
		}
		return nil, err
	}

	u.touchLastUsed(ctx, grant.Id)

	return session, nil
}

func (u *Usecase) logRejectedToken(ctx context.Context, token string) {
	item, found, err := u.svc.FindAnyToken(ctx, token)
	switch {
	case err != nil:
		slog.Warn("oauth: access token rejected", "reason", "lookup failed", "error", err)
	case !found:
		slog.Warn("oauth: access token rejected", "reason", "unknown token")
	case item.Kind != model.TokenKindAccess:
		slog.Warn("oauth: access token rejected", "reason", "not an access token", "kind", item.Kind, "grant_id", item.GrantId)
	default:
		slog.Warn("oauth: access token rejected", "reason", "expired", "expires_at", item.ExpiresAt, "grant_id", item.GrantId)
	}
}

func (u *Usecase) RunCleanup(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		u.Cleanup(ctx)

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (u *Usecase) Cleanup(ctx context.Context) {
	tokens, grants, err := u.svc.Cleanup(ctx, time.Now().Add(-pendingGrantTTL))
	if err != nil {
		slog.Error("oauth: cleanup", "error", err)
		return
	}
	if grants > 0 {
		slog.Info("oauth: cleanup", "tokens", tokens, "grants", grants)
	}
}

func (u *Usecase) grantSession(ctx context.Context, grant *model.Grant) (*sessionModel.Session, error) {
	usr, found, err := u.usrSvc.Get(ctx, grant.UsrId, false)
	if err != nil {
		return nil, fmt.Errorf("usrSvc.Get: %w", err)
	}
	if !found || !usr.Active || !usr.IsAdmin {
		return nil, errs.NotAuthorized
	}

	return &sessionModel.Session{
		Id:         usr.Id,
		IsAdmin:    usr.IsAdmin,
		ApiKeyId:   grant.Id,
		ApiKeyName: grantDisplayName(grant),
	}, nil
}

func grantDisplayName(grant *model.Grant) string {
	name := grant.ClientName
	if name == "" {
		name = "OAuth client"
	}
	return name + " (OAuth)"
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

	if err := u.svc.TouchGrantLastUsed(ctx, id); err != nil {
		slog.Warn("oauth: touch last_used_at", "error", err, "id", id)
	}
}
