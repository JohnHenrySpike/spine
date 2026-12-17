package model

import (
	"time"

	commonModel "github.com/rendau/spine/internal/domain/common/model"
)

const (
	TokenKindCode    = "code"
	TokenKindAccess  = "access"
	TokenKindRefresh = "refresh"
)

const (
	ClientAuthNone        = "none"
	ClientAuthSecretPost  = "client_secret_post"
	ClientAuthSecretBasic = "client_secret_basic"
)

type Client struct {
	Name         string
	RedirectUris []string
	AuthMethod   string
}

type Grant struct {
	Id            string
	UsrId         int64
	ClientId      string
	ClientName    string
	RedirectUri   string
	CodeChallenge string
	CreatedAt     time.Time
	ConnectedAt   *time.Time
	LastUsedAt    *time.Time
}

type GrantListReq struct {
	commonModel.ListParams

	UsrId      *int64
	ClientName *string
	Connected  *bool
}

type Token struct {
	Hash      string
	GrantId   string
	Kind      string
	ExpiresAt time.Time
}
