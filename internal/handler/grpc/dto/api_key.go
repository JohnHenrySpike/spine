package dto

import (
	"google.golang.org/protobuf/types/known/timestamppb"

	domainModel "github.com/rendau/spine/internal/domain/apikey/model"
	proto "github.com/rendau/spine/pkg/proto/spine_v1"
)

func EncodeApiKeyMain(v *domainModel.Main, _ int) *proto.ApiKeyMain {
	if v == nil {
		return nil
	}
	out := &proto.ApiKeyMain{
		Id:        v.Id,
		Name:      v.Name,
		KeyPrefix: v.KeyPrefix,
		CreatedAt: timestamppb.New(v.CreatedAt),
	}
	if v.LastUsedAt != nil {
		out.LastUsedAt = timestamppb.New(*v.LastUsedAt)
	}
	return out
}
