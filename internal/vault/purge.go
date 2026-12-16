// SPDX-License-Identifier: AGPL-3.0-only

package vault

import (
	"context"
	"log/slog"
	"time"

	"github.com/melaio/vault-server/internal/store"
)

// PurgeEvery is how often the purge job runs (AC8).
const PurgeEvery = time.Hour

// Purged is what one run of the purge deleted.
type Purged struct{ Entries, Teams, Shares int }

// PurgeExpired deletes for good the share links that expired or were used up
// (P126), the tombstones deleted more than TrashTTL before now, and the teams
// deleted (soft) more than TrashTTL before now with their vault: entries,
// wrapped keys, audit and the vault row (AC8).
func PurgeExpired(ctx context.Context, st *store.Store, now time.Time) (Purged, error) {
	var out Purged
	// Run every PurgeEvery (an hour), this deletes an expired link within the
	// hour (US-P126.1.2 AC7).
	res, err := st.DB.ExecContext(ctx, st.Rebind(`DELETE FROM vault_shares WHERE expires_at <= ? OR views >= max_views`), store.Stamp(now))
	if err != nil {
		return out, err
	}
	n, _ := res.RowsAffected()
	out.Shares = int(n)

	cutoff := store.Stamp(now.Add(-TrashTTL))
	res, err = st.DB.ExecContext(ctx, st.Rebind(`DELETE FROM vault_entry WHERE deleted_at IS NOT NULL AND deleted_at < ?`), cutoff)
	if err != nil {
		return out, err
	}
	n, _ = res.RowsAffected()
	out.Entries = int(n)

	rows, err := st.DB.QueryContext(ctx, st.Rebind(`SELECT CAST(id AS text) FROM team WHERE deleted_at IS NOT NULL AND deleted_at < ?`), cutoff)
	if err != nil {
		return out, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, id := range ids {
		if err := purgeTeam(ctx, st, id); err != nil {
			return out, err
		}
		out.Teams++
	}
	return out, nil
}

func purgeTeam(ctx context.Context, st *store.Store, id string) error {
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"vault_entry", "vault_member_key", "vault_device_key", "vault_audit", "vault"} {
		if _, err := tx.ExecContext(ctx, st.Rebind(`DELETE FROM `+table+` WHERE owner_kind = 'team' AND owner_id = ?`), id); err != nil {
			return err
		}
	}
	// Members, invites, the team's audit and events go with the team.
	if _, err := tx.ExecContext(ctx, st.Rebind(`DELETE FROM team WHERE id = ?`), id); err != nil {
		return err
	}
	return tx.Commit()
}

// RunPurge runs PurgeExpired now and then every `every` until ctx is done.
func RunPurge(ctx context.Context, st *store.Store, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		p, err := PurgeExpired(ctx, st, time.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("purge failed", "err", err)
		case p.Entries > 0 || p.Teams > 0 || p.Shares > 0:
			log.Info("purged", "entries", p.Entries, "teams", p.Teams, "shares", p.Shares)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
