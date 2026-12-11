// Package postgresstore implements durable camera device credential storage.
// Credential material is limited to a digest; enrollment secrets never enter
// this package or the database.
package postgresstore

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	connectivity "isp_management_abstraction/internal/camera/connectivity"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) (*Store, error) {
	if pool == nil {
		return nil, errors.New("camera credential PostgreSQL pool is required")
	}
	return &Store{pool: pool}, nil
}

func (s *Store) List(ctx context.Context) ([]connectivity.CredentialRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT device_id, camera_id, credential_hash, credential_version, expires_at, revoked_at, allowed_commands FROM camera_device_credentials ORDER BY device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []connectivity.CredentialRecord
	for rows.Next() {
		record, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func (s *Store) Get(ctx context.Context, deviceID string) (connectivity.CredentialRecord, bool, error) {
	record, err := scanRecord(s.pool.QueryRow(ctx, `SELECT device_id, camera_id, credential_hash, credential_version, expires_at, revoked_at, allowed_commands FROM camera_device_credentials WHERE device_id=$1`, deviceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return connectivity.CredentialRecord{}, false, nil
	}
	return record, err == nil, err
}

func (s *Store) Create(ctx context.Context, record connectivity.CredentialRecord, event connectivity.CredentialAuditEvent) error {
	version, err := databaseVersion(record.Version)
	if err != nil {
		return err
	}
	commands, err := json.Marshal(record.AllowedCommands)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var expires any
	if !record.ExpiresAt.IsZero() {
		expires = record.ExpiresAt
	}
	_, err = tx.Exec(ctx, `INSERT INTO camera_device_credentials(device_id,camera_id,credential_hash,credential_version,expires_at,revoked_at,allowed_commands) VALUES($1,$2,$3,$4,$5,$6,$7)`, record.DeviceID, record.CameraID, record.CredentialHash[:], version, expires, record.RevokedAt, commands)
	if err != nil {
		return translateConstraintError(err)
	}
	event.DeviceID, event.CredentialVersion = record.DeviceID, record.Version
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	if err := insertEvent(ctx, tx, event); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) Rotate(ctx context.Context, deviceID string, expectedVersion uint64, hash [32]byte, expiresAt time.Time, event connectivity.CredentialAuditEvent) (connectivity.CredentialRecord, error) {
	expected, err := databaseVersion(expectedVersion)
	if err != nil || expected == math.MaxInt64 {
		return connectivity.CredentialRecord{}, connectivity.ErrCredentialConflict
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return connectivity.CredentialRecord{}, err
	}
	defer tx.Rollback(ctx)
	current, err := scanRecord(tx.QueryRow(ctx, `SELECT device_id,camera_id,credential_hash,credential_version,expires_at,revoked_at,allowed_commands FROM camera_device_credentials WHERE device_id=$1 FOR UPDATE`, deviceID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return connectivity.CredentialRecord{}, connectivity.ErrCredentialNotFound
		}
		return connectivity.CredentialRecord{}, err
	}
	if current.Version != expectedVersion {
		return connectivity.CredentialRecord{}, connectivity.ErrCredentialConflict
	}
	if current.RevokedAt != nil && event.Action != "REACTIVATED" {
		return connectivity.CredentialRecord{}, connectivity.ErrCredentialConflict
	}
	var expires any
	if !expiresAt.IsZero() {
		expires = expiresAt
	} else if !current.ExpiresAt.IsZero() {
		expires = current.ExpiresAt
		expiresAt = current.ExpiresAt
	}
	newVersion := current.Version + 1
	_, err = tx.Exec(ctx, `UPDATE camera_device_credentials SET credential_hash=$2,credential_version=$3,expires_at=$4,revoked_at=NULL,updated_at=now() WHERE device_id=$1`, deviceID, hash[:], int64(newVersion), expires)
	if err != nil {
		return connectivity.CredentialRecord{}, translateConstraintError(err)
	}
	event.DeviceID, event.CredentialVersion = deviceID, newVersion
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	if err := insertEvent(ctx, tx, event); err != nil {
		return connectivity.CredentialRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return connectivity.CredentialRecord{}, err
	}
	current.CredentialHash, current.Version, current.ExpiresAt, current.RevokedAt = hash, newVersion, expiresAt, nil
	return current, nil
}

func (s *Store) Revoke(ctx context.Context, deviceID string, expectedVersion uint64, event connectivity.CredentialAuditEvent) (connectivity.CredentialRecord, error) {
	expected, err := databaseVersion(expectedVersion)
	if err != nil || expected == math.MaxInt64 {
		return connectivity.CredentialRecord{}, connectivity.ErrCredentialConflict
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return connectivity.CredentialRecord{}, err
	}
	defer tx.Rollback(ctx)
	current, err := scanRecord(tx.QueryRow(ctx, `SELECT device_id,camera_id,credential_hash,credential_version,expires_at,revoked_at,allowed_commands FROM camera_device_credentials WHERE device_id=$1 FOR UPDATE`, deviceID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return connectivity.CredentialRecord{}, connectivity.ErrCredentialNotFound
		}
		return connectivity.CredentialRecord{}, err
	}
	if current.Version != expectedVersion || current.RevokedAt != nil {
		return connectivity.CredentialRecord{}, connectivity.ErrCredentialConflict
	}
	newVersion := current.Version + 1
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	_, err = tx.Exec(ctx, `UPDATE camera_device_credentials SET credential_version=$3,revoked_at=$2,updated_at=$2 WHERE device_id=$1`, deviceID, event.OccurredAt, int64(newVersion))
	if err != nil {
		return connectivity.CredentialRecord{}, err
	}
	event.DeviceID, event.CredentialVersion = deviceID, newVersion
	if err := insertEvent(ctx, tx, event); err != nil {
		return connectivity.CredentialRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return connectivity.CredentialRecord{}, err
	}
	current.Version = newVersion
	revokedAt := event.OccurredAt
	current.RevokedAt = &revokedAt
	return current, nil
}

type rowScanner interface{ Scan(...any) error }

func scanRecord(row rowScanner) (connectivity.CredentialRecord, error) {
	var record connectivity.CredentialRecord
	var hash []byte
	var version int64
	var expires, revoked *time.Time
	var commands []byte
	if err := row.Scan(&record.DeviceID, &record.CameraID, &hash, &version, &expires, &revoked, &commands); err != nil {
		return connectivity.CredentialRecord{}, err
	}
	if len(hash) != len(record.CredentialHash) || version <= 0 {
		return connectivity.CredentialRecord{}, errors.New("stored camera credential digest has an invalid length")
	}
	copy(record.CredentialHash[:], hash)
	record.Version = uint64(version)
	if expires != nil {
		record.ExpiresAt = *expires
	}
	if revoked != nil {
		value := *revoked
		record.RevokedAt = &value
	}
	if err := json.Unmarshal(commands, &record.AllowedCommands); err != nil {
		return connectivity.CredentialRecord{}, errors.New("stored camera command allowlist is invalid")
	}
	return record, nil
}

func insertEvent(ctx context.Context, tx pgx.Tx, event connectivity.CredentialAuditEvent) error {
	version, err := databaseVersion(event.CredentialVersion)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO camera_device_credential_events(actor_id,device_id,action,credential_version,reason_code,correlation_id,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, event.ActorID, event.DeviceID, event.Action, version, event.ReasonCode, event.CorrelationID, event.OccurredAt)
	return err
}

func databaseVersion(version uint64) (int64, error) {
	if version == 0 || version > math.MaxInt64 {
		return 0, errors.New("camera credential version is outside PostgreSQL bigint range")
	}
	return int64(version), nil
}

func translateConstraintError(err error) error {
	var postgresErr *pgconn.PgError
	if errors.As(err, &postgresErr) && postgresErr.Code == "23505" {
		return connectivity.ErrCredentialConflict
	}
	return err
}
