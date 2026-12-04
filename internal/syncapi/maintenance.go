package syncapi

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Server) maintain(ctx context.Context, d device) error {
	_, err := readTx(ctx, s, d.tenant, pgx.TxOptions{}, func(tx pgx.Tx) (struct{}, error) {
		if err := checkDevice(ctx, tx, d); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, compact(ctx, tx, d.tenant)
	})
	return err
}

func compact(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	// Updating the state row acquires the same lock used by record mutations.
	tag, err := tx.Exec(ctx, `UPDATE edgesync.tenant_sync_state SET last_maintenance_at=clock_timestamp()
		WHERE tenant_id=$1 AND (last_maintenance_at IS NULL OR last_maintenance_at < clock_timestamp()-interval '1 hour')`, tenant)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	var floor int64
	err = tx.QueryRow(ctx, `UPDATE edgesync.tenant_sync_state SET retention_floor=GREATEST(retention_floor,
		COALESCE((SELECT min(sequence)-1 FROM edgesync.changes WHERE tenant_id=$1
			AND recorded_at>=clock_timestamp()-interval '30 days'),head))
		WHERE tenant_id=$1 RETURNING retention_floor`, tenant).Scan(&floor)
	if err != nil {
		return err
	}
	for _, query := range []string{
		"DELETE FROM edgesync.changes WHERE tenant_id=$1 AND sequence<=$2",
		"DELETE FROM edgesync.records WHERE tenant_id=$1 AND document IS NULL AND latest_sequence<=$2",
		"DELETE FROM edgesync.snapshot_sessions WHERE tenant_id=$1 AND (expires_at<=clock_timestamp() OR watermark<$2)",
	} {
		if _, err := tx.Exec(ctx, query, tenant, floor); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "DELETE FROM edgesync.notification_tickets WHERE tenant_id=$1 AND expires_at<=clock_timestamp()", tenant)
	return err
}
