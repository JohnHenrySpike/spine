package model

import (
	"time"

	commonModel "github.com/rendau/spine/internal/domain/common/model"
)

type Main struct {
	Id         string
	UsrId      int64
	Name       string
	KeyHash    string
	KeyPrefix  string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

type ListReq struct {
	commonModel.ListParams

	UsrId   *int64
	KeyHash *string
}
