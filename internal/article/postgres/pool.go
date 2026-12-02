package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NewPool membuka pool koneksi untuk Store.
//
// plan_cache_mode=force_custom_plan: pgx memakai prepared statement, dan Postgres bisa beralih ke rencana
// "generik" setelah beberapa eksekusi. Rencana generik tidak melihat nilai parameter, padahal pilihan antara
// menelusuri indeks created_at atau indeks GIN sangat bergantung pada seberapa umum keyword-nya. Dengan rencana
// khusus, planner selalu melihat nilai tsquery dan author yang sebenarnya.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("membaca DSN: %w", err)
	}
	cfg.ConnConfig.RuntimeParams["plan_cache_mode"] = "force_custom_plan"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("membuka pool: %w", err)
	}
	return pool, nil
}
