package db

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
)

// SeedIfEmpty imports manga_seed.json when the catalog table has no rows.
func SeedIfEmpty(ctx context.Context, repo *Repo, seedPath string) (int, error) {
	count, err := repo.Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count manga: %w", err)
	}
	if count > 0 {
		return 0, nil
	}

	raw, err := os.ReadFile(seedPath)
	if err != nil {
		return 0, fmt.Errorf("read seed file %q: %w", seedPath, err)
	}

	var items []MangaRecord
	if err := json.Unmarshal(raw, &items); err != nil {
		return 0, fmt.Errorf("parse seed file %q: %w", seedPath, err)
	}

	if err := repo.InsertMany(ctx, items); err != nil {
		return 0, fmt.Errorf("insert seed manga: %w", err)
	}
	return len(items), nil
}
