package catalog

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"mangahub/gen/catalogpb"
	"mangahub/internal/catalog/db"
	catalogdb "mangahub/internal/catalog/db"
)

type Server struct {
	catalogpb.UnimplementedCatalogServiceServer
	repo *catalogdb.Repo
}

func NewServer(repo *catalogdb.Repo) *Server {
	return &Server{repo: repo}
}

func (s *Server) SearchManga(ctx context.Context, req *catalogpb.SearchRequest) (*catalogpb.SearchResponse, error) {
	items, err := s.repo.Search(ctx, req.GetQuery(), req.GetLimit())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "search manga: %v", err)
	}

	resp := &catalogpb.SearchResponse{
		Items: make([]*catalogpb.Manga, 0, len(items)),
	}
	for _, m := range items {
		resp.Items = append(resp.Items, toProto(m))
	}
	return resp, nil
}

func (s *Server) GetManga(ctx context.Context, req *catalogpb.GetRequest) (*catalogpb.Manga, error) {
	if req.GetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "id is required")
	}

	m, err := s.repo.GetByID(ctx, req.GetId())
	if errors.Is(err, catalogdb.ErrNotFound) {
		return nil, status.Errorf(codes.NotFound, "manga %q not found", req.GetId())
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "get manga: %v", err)
	}
	return toProto(*m), nil
}

func (s *Server) UpdateChapters(ctx context.Context, req *catalogpb.UpdateRequest) (*catalogpb.Manga, error) {
	if req.GetId() == "" {
		return nil, status.Error(codes.InvalidArgument, "id is required")
	}
	if req.GetTotalChapters() < 0 {
		return nil, status.Error(codes.InvalidArgument, "total_chapters must be non-negative")
	}

	m, err := s.repo.UpdateChapters(ctx, req.GetId(), req.GetTotalChapters())
	if errors.Is(err, catalogdb.ErrNotFound) {
		return nil, status.Errorf(codes.NotFound, "manga %q not found", req.GetId())
	}
	if errors.Is(err, catalogdb.ErrLowerChapter) {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err != nil {
		return nil, status.Errorf(codes.Internal, "update chapters: %v", err)
	}
	return toProto(*m), nil
}

// internal/catalog/server.go
func (s *Server) CreateManga(ctx context.Context, req *catalogpb.CreateRequest) (*catalogpb.Manga, error) {
	if strings.TrimSpace(req.Id) == "" || strings.TrimSpace(req.Title) == "" {
		return nil, status.Error(codes.InvalidArgument, "id and title are required")
	}
	if req.TotalChapters < 0 {
		return nil, status.Error(codes.InvalidArgument, "total_chapters must be >= 0")
	}
	if len(req.Genres) == 0 {
		return nil, status.Error(codes.InvalidArgument, "at least one genre is required")
	}

	m := &catalogpb.Manga{
		Id: req.Id, Title: req.Title, Author: req.Author, Genres: req.Genres,
		Status: req.Status, TotalChapters: req.TotalChapters, Description: req.Description,
	}
	if err := s.repo.Create(m); err != nil {
		if errors.Is(err, db.ErrDuplicate) {
			return nil, status.Error(codes.AlreadyExists, "manga id already exists")
		}
		return nil, status.Error(codes.Internal, "failed to create manga")
	}
	return m, nil
}

func toProto(m catalogdb.MangaRecord) *catalogpb.Manga {
	return &catalogpb.Manga{
		Id:            m.ID,
		Title:         m.Title,
		Author:        m.Author,
		Genres:        m.Genres,
		Status:        m.Status,
		TotalChapters: m.TotalChapters,
		Description:   m.Description,
	}
}
