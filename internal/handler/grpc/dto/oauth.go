package dto

import (
	"net/url"

	"google.golang.org/protobuf/types/known/timestamppb"

	domainModel "github.com/rendau/spine/internal/domain/oauth/model"
	usecase "github.com/rendau/spine/internal/usecase/oauth"
	proto "github.com/rendau/spine/pkg/proto/spine_v1"
)

func DecodeOAuthAuthorizeReq(v *proto.OAuthAuthorizeReq) *usecase.AuthorizeReq {
	return &usecase.AuthorizeReq{
		ResponseType:        v.GetResponseType(),
		ClientId:            v.GetClientId(),
		RedirectUri:         v.GetRedirectUri(),
		State:               v.GetState(),
		CodeChallenge:       v.GetCodeChallenge(),
		CodeChallengeMethod: v.GetCodeChallengeMethod(),
		Scope:               v.GetScope(),
		Resource:            v.GetResource(),
	}
}

func EncodeOAuthAuthorizeInfo(v *usecase.AuthorizeInfo) *proto.OAuthAuthorizeInfoRep {
	if v == nil {
		return nil
	}
	return &proto.OAuthAuthorizeInfoRep{
		ClientName:   v.ClientName,
		RedirectUri:  v.RedirectUri,
		RedirectHost: v.RedirectHost,
	}
}

func EncodeOAuthGrantMain(v *domainModel.Grant, _ int) *proto.OAuthGrantMain {
	if v == nil {
		return nil
	}
	redirectHost := ""
	if u, err := url.Parse(v.RedirectUri); err == nil {
		redirectHost = u.Host
	}
	out := &proto.OAuthGrantMain{
		Id:           v.Id,
		ClientName:   v.ClientName,
		RedirectHost: redirectHost,
		CreatedAt:    timestamppb.New(v.CreatedAt),
	}
	if v.ConnectedAt != nil {
		out.ConnectedAt = timestamppb.New(*v.ConnectedAt)
	}
	if v.LastUsedAt != nil {
		out.LastUsedAt = timestamppb.New(*v.LastUsedAt)
	}
	return out
}
