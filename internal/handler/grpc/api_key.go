package grpc

import (
	"context"

	"github.com/samber/lo"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/rendau/spine/internal/handler/grpc/dto"
	usecase "github.com/rendau/spine/internal/usecase/apikey"
	proto "github.com/rendau/spine/pkg/proto/spine_v1"
)

type ApiKey struct {
	proto.UnsafeApiKeyServiceServer
	usecase *usecase.Usecase
}

func NewApiKey(uc *usecase.Usecase) *ApiKey {
	return &ApiKey{usecase: uc}
}

func (h *ApiKey) List(ctx context.Context, _ *emptypb.Empty) (*proto.ApiKeyListRep, error) {
	items, err := h.usecase.List(ctx)
	if err != nil {
		return nil, err
	}
	return &proto.ApiKeyListRep{
		Results: lo.Map(items, dto.EncodeApiKeyMain),
	}, nil
}

func (h *ApiKey) Create(ctx context.Context, req *proto.ApiKeyCreateReq) (*proto.ApiKeyCreateRep, error) {
	id, key, err := h.usecase.Create(ctx, req.GetName())
	if err != nil {
		return nil, err
	}
	return &proto.ApiKeyCreateRep{
		Id:  id,
		Key: key,
	}, nil
}

func (h *ApiKey) Delete(ctx context.Context, req *proto.ApiKeyGetReq) (*emptypb.Empty, error) {
	if err := h.usecase.Delete(ctx, req.GetId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
