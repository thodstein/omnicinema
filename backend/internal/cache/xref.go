package cache

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// XRef is the cross-reference identity of a media item
// (imdb_id ↔ tmdb_id ↔ kp_id). Zero/empty fields are unknown.
type XRef struct {
	TMDBID int
	KPID   int
	IMDBID string
}

// Empty reports whether the reference contains any identifier.
func (x XRef) Empty() bool {
	return x.TMDBID == 0 && x.KPID == 0 && strings.TrimSpace(x.IMDBID) == ""
}

func normalizeXRef(x XRef) XRef {
	return XRef{
		TMDBID: x.TMDBID,
		KPID:   x.KPID,
		IMDBID: strings.ToLower(strings.TrimSpace(x.IMDBID)),
	}
}

// UpsertXRef records identifiers and returns the merged canonical reference.
// Existing rows matching any supplied identifier are united (transitive
// closure), so imdb ↔ tmdb ↔ kp links learned from any provider are reused by
// all subsequent lookups and survive restarts.
func (s *Store) UpsertXRef(ctx context.Context, ref XRef) (XRef, error) {
	ref = normalizeXRef(ref)
	if ref.Empty() {
		return XRef{}, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return XRef{}, fmt.Errorf("xref: транзакция: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	merged, _, err := mergeXRefs(ctx, tx, ref)
	if err != nil {
		return XRef{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM xref_links
		 WHERE (tmdb_id > 0 AND tmdb_id = ?) OR (kp_id > 0 AND kp_id = ?) OR (imdb_id <> '' AND imdb_id = ?)
		    OR (tmdb_id > 0 AND tmdb_id = ?) OR (kp_id > 0 AND kp_id = ?) OR (imdb_id <> '' AND imdb_id = ?)`,
		ref.TMDBID, ref.KPID, ref.IMDBID,
		merged.TMDBID, merged.KPID, merged.IMDBID,
	); err != nil {
		return XRef{}, fmt.Errorf("xref: очистка прежних связей: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO xref_links (tmdb_id, kp_id, imdb_id, updated_at) VALUES (?, ?, ?, ?)`,
		merged.TMDBID, merged.KPID, merged.IMDBID, s.now().UnixMilli(),
	); err != nil {
		return XRef{}, fmt.Errorf("xref: сохранение: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return XRef{}, fmt.Errorf("xref: фиксация: %w", err)
	}
	return merged, nil
}

// LookupXRef returns the canonical merged identifiers known for any supplied id.
func (s *Store) LookupXRef(ctx context.Context, ref XRef) (XRef, error) {
	ref = normalizeXRef(ref)
	if ref.Empty() {
		return XRef{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT tmdb_id, kp_id, imdb_id FROM xref_links
		 WHERE (tmdb_id > 0 AND tmdb_id = ?) OR (kp_id > 0 AND kp_id = ?) OR (imdb_id <> '' AND imdb_id = ?)`,
		ref.TMDBID, ref.KPID, ref.IMDBID,
	)
	if err != nil {
		return XRef{}, fmt.Errorf("xref: чтение: %w", err)
	}
	defer rows.Close()
	out := ref
	for rows.Next() {
		var row XRef
		if err := rows.Scan(&row.TMDBID, &row.KPID, &row.IMDBID); err != nil {
			return XRef{}, fmt.Errorf("xref: скан: %w", err)
		}
		out = mergeInto(out, row)
	}
	if err := rows.Err(); err != nil {
		return XRef{}, fmt.Errorf("xref: чтение: %w", err)
	}
	return out, nil
}

func mergeXRefs(ctx context.Context, tx *sql.Tx, ref XRef) (XRef, bool, error) {
	merged := ref
	matched := false
	// Merge transitively (few iterations in practice) so older non-canonical
	// rows are folded into a single canonical row.
	for i := 0; i < 8; i++ {
		rows, err := tx.QueryContext(ctx,
			`SELECT tmdb_id, kp_id, imdb_id FROM xref_links
			 WHERE (tmdb_id > 0 AND tmdb_id = ?) OR (kp_id > 0 AND kp_id = ?) OR (imdb_id <> '' AND imdb_id = ?)`,
			merged.TMDBID, merged.KPID, merged.IMDBID,
		)
		if err != nil {
			return XRef{}, false, fmt.Errorf("xref: поиск связей: %w", err)
		}
		before := merged
		for rows.Next() {
			matched = true
			var row XRef
			if err := rows.Scan(&row.TMDBID, &row.KPID, &row.IMDBID); err != nil {
				_ = rows.Close()
				return XRef{}, false, fmt.Errorf("xref: скан связей: %w", err)
			}
			merged = mergeInto(merged, row)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return XRef{}, false, fmt.Errorf("xref: поиск связей: %w", err)
		}
		_ = rows.Close()
		if merged == before {
			break
		}
	}
	return merged, matched, nil
}

// mergeInto unites identifiers preferring non-zero/newest values for conflicts.
func mergeInto(base, other XRef) XRef {
	out := base
	if out.TMDBID == 0 && other.TMDBID != 0 {
		out.TMDBID = other.TMDBID
	}
	if out.KPID == 0 && other.KPID != 0 {
		out.KPID = other.KPID
	}
	if out.IMDBID == "" && other.IMDBID != "" {
		out.IMDBID = other.IMDBID
	}
	if out.IMDBID == "" && base.IMDBID != "" {
		out.IMDBID = base.IMDBID
	}
	return out
}

// CountXRefs returns the number of stored canonical rows (diagnostics/tests).
func (s *Store) CountXRefs(ctx context.Context) (int, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM xref_links`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

var _ = sql.ErrNoRows
