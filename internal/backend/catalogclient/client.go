package catalogclient

import (
	"context"
	"net/http"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"mangahub/gen/catalogpb"
	"mangahub/internal/backend/model"
)

const callTimeout = 2 * time.Second

type Client struct {
	conn *grpc.ClientConn
	rpc  catalogpb.CatalogServiceClient
}

func Dial(target string) (*Client, error) {
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Client{
		conn: conn,
		rpc:  catalogpb.NewCatalogServiceClient(conn),
	}, nil
}

func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *Client) SearchManga(ctx context.Context, query string, limit int32) ([]*model.Manga, error) {
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	resp, err := c.rpc.SearchManga(callCtx, &catalogpb.SearchRequest{
		Query: query,
		Limit: limit,
	})
	if err != nil {
		return nil, err
	}

	out := make([]*model.Manga, 0, len(resp.GetItems()))
	for _, item := range resp.GetItems() {
		out = append(out, fromProto(item))
	}
	return out, nil
}

func (c *Client) GetManga(ctx context.Context, id string) (*model.Manga, error) {
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	m, err := c.rpc.GetManga(callCtx, &catalogpb.GetRequest{Id: id})
	if err != nil {
		return nil, err
	}
	return fromProto(m), nil
}

func (c *Client) UpdateChapters(ctx context.Context, id string, totalChapters int32) (*model.Manga, error) {
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	m, err := c.rpc.UpdateChapters(callCtx, &catalogpb.UpdateRequest{
		Id:            id,
		TotalChapters: totalChapters,
	})
	if err != nil {
		return nil, err
	}
	return fromProto(m), nil
}

// MapError maps gRPC status errors to HTTP status codes and messages.
func MapError(err error) (int, string) {
	st, ok := status.FromError(err)
	if !ok {
		return http.StatusInternalServerError, "internal server error"
	}
	switch st.Code() {
	case codes.NotFound:
		return http.StatusNotFound, st.Message()
	case codes.InvalidArgument:
		return http.StatusBadRequest, st.Message()
	case codes.DeadlineExceeded, codes.Unavailable:
		return http.StatusServiceUnavailable, "catalog service unavailable"
	default:
		return http.StatusInternalServerError, "internal server error"
	}
}

// internal/backend/catalogclient/client.go
func (c *Client) CreateManga(ctx context.Context, req *catalogpb.CreateRequest) (*catalogpb.Manga, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return c.rpc.CreateManga(ctx, req)
}

func fromProto(m *catalogpb.Manga) *model.Manga {
	if m == nil {
		return nil
	}
	return &model.Manga{
		ID:            m.GetId(),
		Title:         m.GetTitle(),
		Author:        m.GetAuthor(),
		Genres:        m.GetGenres(),
		Status:        m.GetStatus(),
		TotalChapters: m.GetTotalChapters(),
		Description:   m.GetDescription(),
	}
}
